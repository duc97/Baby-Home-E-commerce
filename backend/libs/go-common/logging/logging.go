// Package logging is the only way services create loggers, so every service writes the
// same JSON fields (docs/backend-plan.md §8.1): timestamp, level, service, env, msg,
// request_id, trace_id, span_id — the last three taken from the context, always present.
// Field names that usually carry personal data or credentials are redacted (§6.3).
package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"slices"
	"strings"
)

const redacted = "[REDACTED]"

var validEnvs = []string{"dev", "staging", "prod"}

// A key is redacted if, lowercased with '-' as '_', it equals one of these or ends in
// "_"+one of these (user_phone, shipping_address). A safety net, not a license to log PII.
var sensitiveKeys = []string{
	"phone", "phone_number", "email", "address", "date_of_birth", "birth_date", "birthday",
	"baby_name", "child_name", "national_id", "card_number", "cvv",
	"password", "passcode", "otp", "secret", "api_key", "token", "access_token",
	"refresh_token", "id_token", "authorization", "cookie", "set_cookie",
}

// Config selects the service identity stamped on every line.
type Config struct {
	Service string
	Env     string       // dev | staging | prod
	Level   slog.Leveler // nil means INFO; DEBUG stays off in production unless set
}

// New returns the JSON logger for a service, writing to w (os.Stdout in main).
func New(w io.Writer, cfg Config) (*slog.Logger, error) {
	if cfg.Service == "" {
		return nil, errors.New("logging: Service is required")
	}
	if !slices.Contains(validEnvs, cfg.Env) {
		return nil, fmt.Errorf("logging: Env %q must be one of %v", cfg.Env, validEnvs)
	}
	level := cfg.Level
	if level == nil {
		level = slog.LevelInfo
	}
	json := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level, AddSource: true, ReplaceAttr: replaceAttr})
	return slog.New(contextHandler{json}).With("service", cfg.Service, "env", cfg.Env), nil
}

// moduleRoot is how the compiler recorded this module's root: an absolute directory with
// `go build`, the module path with -trimpath (Bazel). Derived from this file's own path.
var moduleRoot = func() string {
	_, file, _, _ := runtime.Caller(0)
	return strings.TrimSuffix(file, "libs/go-common/logging/logging.go")
}()

func replaceAttr(groups []string, a slog.Attr) slog.Attr {
	if len(groups) == 0 {
		switch a.Key {
		case slog.TimeKey:
			return slog.Time("timestamp", a.Value.Time().UTC())
		case slog.SourceKey:
			// One clickable "path:line", relative to the module root, same for every build.
			if src, ok := a.Value.Any().(*slog.Source); ok {
				return slog.String("source", fmt.Sprintf("%s:%d", strings.TrimPrefix(src.File, moduleRoot), src.Line))
			}
		}
	}
	if isSensitive(a.Key) {
		return slog.String(a.Key, redacted)
	}
	return a
}

func isSensitive(key string) bool {
	k := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
	for _, s := range sensitiveKeys {
		if k == s || strings.HasSuffix(k, "_"+s) {
			return true
		}
	}
	return false
}

// contextHandler adds the request/trace ids from the context to every record.
// Note: after logger.WithGroup the ids land inside that group — avoid WithGroup on
// request loggers; slog.Group attributes are fine.
type contextHandler struct {
	slog.Handler
}

func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	ids := idsFrom(ctx)
	r.AddAttrs(
		slog.String("request_id", ids.requestID),
		slog.String("trace_id", ids.traceID),
		slog.String("span_id", ids.spanID),
	)
	return h.Handler.Handle(ctx, r)
}

func (h contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(attrs)}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(name)}
}
