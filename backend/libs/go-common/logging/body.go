package logging

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/url"
	"strings"
)

// maxBodyLog caps how much of each body is kept for logging. Docker's log driver splits
// any line over 16 KB into pieces, which breaks the JSON line downstream; request plus
// response body must fit well under that. Bodies larger than this are not logged at all:
// a cut-off JSON document cannot be parsed, so it cannot be redacted.
const maxBodyLog = 8 << 10

// capture keeps the first maxBodyLog+1 bytes that pass through and counts all of them.
type capture struct {
	buf   bytes.Buffer
	total int64
}

func (c *capture) record(p []byte) {
	c.total += int64(len(p))
	if room := maxBodyLog + 1 - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
}

func (c *capture) truncated() bool { return c.buf.Len() > maxBodyLog }

// bodyReader passes the request body through to the handler untouched while capturing it.
type bodyReader struct {
	io.ReadCloser
	c *capture
}

func (b *bodyReader) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.c.record(p[:n])
	return n, err
}

// bodyAttrs returns <name> (redacted JSON or form content), or <name>_truncated when the
// body was too large to log. Bodies of other types are not logged (their size still is).
func bodyAttrs(name string, c *capture, contentType string) []slog.Attr {
	if c.total == 0 {
		return nil
	}
	if c.truncated() {
		return []slog.Attr{slog.Bool(name+"_truncated", true)}
	}
	if v, ok := parseBody(contentType, c.buf.Bytes()); ok {
		return []slog.Attr{slog.Any(name, v)}
	}
	return nil
}

func parseBody(contentType string, b []byte) (any, bool) {
	mt, _, _ := mime.ParseMediaType(contentType)
	switch {
	case mt == "application/json" || strings.HasSuffix(mt, "+json"):
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			return nil, false
		}
		return redactValue(v), true
	case mt == "application/x-www-form-urlencoded":
		form, err := url.ParseQuery(string(b))
		if err != nil {
			return nil, false
		}
		out := make(map[string]any, len(form))
		for k, vs := range form {
			switch {
			case isSensitive(k):
				out[k] = redacted
			case len(vs) == 1:
				out[k] = vs[0]
			default:
				out[k] = vs
			}
		}
		return out, true
	}
	return nil, false
}

// redactValue returns a copy of a decoded JSON value with every sensitive key's value
// replaced, at any depth.
func redactValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			if isSensitive(k) {
				out[k] = redacted
			} else {
				out[k] = redactValue(x)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = redactValue(x)
		}
		return out
	}
	return v
}
