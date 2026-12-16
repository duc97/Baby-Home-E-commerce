// Package logging is the only way services create loggers, so every service writes the
// same fields (docs/backend-plan.html §8.1): timestamp, level, source, msg, service, env,
// version, component, request_id, trace_id, span_id — the last four on every line, even
// when empty (trace_id/span_id are set only inside a sampled trace). Field names that usually carry personal data or credentials are redacted
// (§6.3), including inside logged request/response bodies.
package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
)

const redacted = "[REDACTED]"

// Output formats. FormatAuto is text for Env "dev" on a terminal, JSON everywhere else.
const (
	FormatAuto = ""
	FormatJSON = "json"
	FormatText = "text"
)

const defaultComponent = "app"

var validEnvs = []string{"dev", "staging", "prod"}

// A key is redacted if, in snake_case ('-' as '_', camelCase split: refreshToken →
// refresh_token), it equals one of these or ends in "_"+one of these (user_phone,
// shippingAddress, addressLine1). A safety net, not a license to log PII.
var sensitiveKeys = []string{
	"phone", "phone_number", "phone_e164", "email", "address", "date_of_birth", "birth_date", "birthday",
	"baby_name", "child_name", "full_name", "recipient", "recipient_name", "receiver_name",
	"street", "street_line", "line1", "line2", "note",
	// B4.5: the child profile and the address book. "label" also hides keys like variantLabel: accepted.
	"nickname", "birth_month", "gender", "label", "ward_code", "province_code", "national_id", "card_number", "cvv",
	"password", "passcode", "otp", "secret", "api_key", "token", "access_token",
	"refresh_token", "id_token", "authorization", "cookie", "set_cookie",
	// B4.6b2: the staff passkey enrollment code (a bearer secret while it lives), a live WebAuthn
	// ceremony id and the browser's WebAuthn credential (an assertion or attestation).
	"enroll_code", "ceremony", "credential",
}

// stampedVersion is set at link time by Bazel (x_defs, `--config=release`), whose builds
// carry no VCS build info. An unresolved "{STABLE_GIT_COMMIT}" means stamping was off.
var stampedVersion string

// Version is the revision this binary was built from (the `version` field of every log line).
func Version() string { return version }

// version is the VCS revision the binary was built from ("-dirty" if uncommitted changes),
// or "dev" when the build carries no VCS info (go test, go run of a single package).
var version = func() string {
	if stampedVersion != "" && !strings.HasPrefix(stampedVersion, "{") {
		return stampedVersion
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	rev, dirty := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "dev"
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	if dirty {
		rev += "-dirty"
	}
	return rev
}()

// Config selects the service identity stamped on every line.
type Config struct {
	Service string
	Env     string       // dev | staging | prod
	Level   slog.Leveler // nil means INFO; pass a *slog.LevelVar to change it while running
	Format  string       // FormatAuto (default), FormatJSON or FormatText
}

// New returns the logger for a service, writing to w (os.Stdout in main).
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
	opts := &slog.HandlerOptions{Level: level, AddSource: true, ReplaceAttr: replaceAttr}
	var h slog.Handler
	switch cfg.Format {
	case FormatJSON:
		h = slog.NewJSONHandler(w, opts)
	case FormatText:
		h = slog.NewTextHandler(w, opts)
	case FormatAuto:
		if cfg.Env == "dev" && isTerminal(w) {
			h = slog.NewTextHandler(w, opts)
		} else {
			h = slog.NewJSONHandler(w, opts)
		}
	default:
		return nil, fmt.Errorf("logging: Format %q must be %q, %q or empty (auto)", cfg.Format, FormatJSON, FormatText)
	}
	h = h.WithAttrs([]slog.Attr{
		slog.String("service", cfg.Service),
		slog.String("env", cfg.Env),
		slog.String("version", version),
	})
	return slog.New(contextHandler{Handler: h, component: defaultComponent}), nil
}

// Component returns a logger whose lines carry component=name (http, db, cache, outbox…),
// so one subsystem can be filtered out of a service's logs. The innermost name wins.
func Component(l *slog.Logger, name string) *slog.Logger {
	if h, ok := l.Handler().(contextHandler); ok {
		return slog.New(contextHandler{Handler: h.Handler, component: name})
	}
	return l.With("component", name)
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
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

// isSensitive matches case-, '_'- and '-'-insensitively and by suffix, because encoding/json
// accepts any case for a field name: captchatoken, pHone and oTp must not slip past. The cost is
// that a harmless key ending in a listed word (e.g. "headline1") is redacted too.
func isSensitive(key string) bool {
	k := strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(key))
	for _, s := range sensitiveKeys {
		if strings.HasSuffix(k, strings.ReplaceAll(s, "_", "")) {
			return true
		}
	}
	return false
}

// contextHandler adds the component and the request/trace ids to every record.
// Note: after logger.WithGroup they land inside that group — avoid WithGroup on request
// loggers; slog.Group attributes are fine.
type contextHandler struct {
	slog.Handler
	component string
}

func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	ids := idsFrom(ctx)
	r.AddAttrs(
		slog.String("component", h.component),
		slog.String("request_id", ids.requestID),
		slog.String("trace_id", ids.traceID),
		slog.String("span_id", ids.spanID),
	)
	return h.Handler.Handle(ctx, r)
}

func (h contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return contextHandler{Handler: h.Handler.WithAttrs(attrs), component: h.component}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{Handler: h.Handler.WithGroup(name), component: h.component}
}
