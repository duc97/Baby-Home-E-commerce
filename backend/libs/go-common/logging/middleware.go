package logging

import (
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

// RequestIDHeader carries the request id between Envoy, gateway and services.
const RequestIDHeader = "X-Request-Id"

// Envoy overwrites client-supplied ids at the edge; this still guards against log
// injection and oversized values if a request reaches a service another way.
var safeRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// ValidRequestID says whether id is safe to log and to pass on (what Middleware accepts from a caller).
func ValidRequestID(id string) bool { return safeRequestID.MatchString(id) }

// Middleware gives each request an id (incoming X-Request-Id if safe, else a new UUID),
// echoes it in the response, recovers panics, and writes one access line per request
// (component=http) with the route, sizes, query parameter names and the request/response
// bodies (JSON or form, redacted, up to 8 KB each; not a response sent as an attachment). connect-go handlers are plain
// http.Handlers, so this covers gRPC servers too.
func Middleware(logger *slog.Logger) func(http.Handler) http.Handler {
	httpLog := Component(logger, "http")
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			id := r.Header.Get(RequestIDHeader)
			if !safeRequestID.MatchString(id) {
				id = newRequestID()
			}
			ctx := WithRequestID(r.Context(), id)
			w.Header().Set(RequestIDHeader, id)

			var reqBody, respBody capture
			req := r.WithContext(ctx)
			if r.Body != nil && r.Body != http.NoBody {
				req.Body = &bodyReader{ReadCloser: r.Body, c: &reqBody}
			}
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK, body: &respBody}

			serveRecovering(httpLog, rec, req, next)
			r.Pattern = req.Pattern // the mux set it on our copy; an otelhttp wrapped around us names its span and metric by it

			level := slog.LevelInfo
			if rec.status >= http.StatusInternalServerError {
				level = slog.LevelError
			}
			attrs := []slog.Attr{
				slog.String("method", r.Method),
				slog.String("route", req.Pattern), // set by ServeMux on the request it served
				slog.String("path", r.URL.Path),   // path only: query values can carry tokens/PII
				slog.Any("query_keys", queryKeys(r)),
				slog.Int("status", rec.status),
				slog.Int64("duration_ms", time.Since(start).Milliseconds()),
				slog.Int64("bytes_in", reqBody.total),
				slog.Int64("bytes_out", respBody.total),
				slog.String("user_agent", r.UserAgent()),
			}
			attrs = append(attrs, bodyAttrs("request_body", &reqBody, r.Header.Get("Content-Type"))...)
			// A download is the data of one person (the account export): its body is never logged.
			if !strings.HasPrefix(strings.ToLower(rec.Header().Get("Content-Disposition")), "attachment") {
				attrs = append(attrs, bodyAttrs("response_body", &respBody, rec.Header().Get("Content-Type"))...)
			}
			httpLog.LogAttrs(ctx, level, "http request", attrs...)
		})
	}
}

// serveRecovering runs the handler; a panic is logged with its stack (one JSON line) and
// answered with 500 instead of net/http's multi-line stderr dump.
func serveRecovering(log *slog.Logger, rec *statusRecorder, req *http.Request, next http.Handler) {
	defer func() {
		p := recover()
		if p == nil {
			return
		}
		if p == http.ErrAbortHandler {
			panic(p) // net/http's documented way to abort the response silently
		}
		log.LogAttrs(req.Context(), slog.LevelError, "panic",
			slog.Any("panic", p),
			slog.String("stack", string(debug.Stack())),
		)
		if !rec.wroteHeader {
			http.Error(rec, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}
	}()
	next.ServeHTTP(rec, req)
}

func queryKeys(r *http.Request) []string {
	q := r.URL.Query()
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// newRequestID returns a random UUIDv4.
func newRequestID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never returns an error
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	body        *capture
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wroteHeader {
		r.status = code
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wroteHeader = true
	n, err := r.ResponseWriter.Write(b)
	r.body.record(b[:n])
	return n, err
}

// Unwrap lets http.ResponseController reach Flush/Hijack on the real writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
