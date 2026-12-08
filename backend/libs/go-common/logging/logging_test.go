package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

func newLogger(t *testing.T, cfg logging.Config) (*slog.Logger, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	logger, err := logging.New(&buf, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return logger, &buf
}

// lines decodes every JSON log line written to buf.
func lines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.Lines(buf.String()) {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not a JSON line: %q (%v)", line, err)
		}
		out = append(out, m)
	}
	return out
}

func only(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	all := lines(t, buf)
	if len(all) != 1 {
		t.Fatalf("got %d log lines, want 1:\n%s", len(all), buf)
	}
	return all[0]
}

func TestAnUnsampledTraceLeavesTheTraceFieldsEmpty(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev"})
	tid, _ := trace.TraceIDFromHex("0af7651916cd43dd8448eb211c80319c")
	sid, _ := trace.SpanIDFromHex("b7ad6b7169203331")
	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid}))
	logger.InfoContext(ctx, "x")
	got := only(t, buf)
	if got["trace_id"] != "" || got["span_id"] != "" {
		t.Errorf("an id of a trace nobody kept must not be logged: %v %v", got["trace_id"], got["span_id"])
	}
}

func TestLogLineFollowsTheSchema(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev"})
	ctx := logging.WithRequestID(context.Background(), "req-1")
	tid, _ := trace.TraceIDFromHex("0af7651916cd43dd8448eb211c80319c")
	sid, _ := trace.SpanIDFromHex("b7ad6b7169203331")
	ctx = trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid, TraceFlags: trace.FlagsSampled}))

	logger.InfoContext(ctx, "reserve stock failed", "order_id", "o-9")

	got := only(t, buf)
	want := map[string]any{
		"level": "INFO", "service": "catalog", "env": "dev", "msg": "reserve stock failed",
		"request_id": "req-1", "trace_id": tid.String(), "span_id": sid.String(), "order_id": "o-9",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	ts, _ := got["timestamp"].(string)
	if !strings.HasSuffix(ts, "Z") {
		t.Errorf("timestamp %q is not UTC", ts)
	}
	if _, ok := got["time"]; ok {
		t.Error(`slog's default "time" key must be renamed to "timestamp"`)
	}
}

func TestLogLineNamesTheCallingFileAndLine(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev"})

	logger.Info("here")
	_, _, line, _ := runtime.Caller(0)

	want := fmt.Sprintf("libs/go-common/logging/logging_test.go:%d", line-1)
	if got := only(t, buf)["source"]; got != want {
		t.Errorf("source = %v, want %q (module-relative, not an absolute build path)", got, want)
	}
}

func TestIDFieldsArePresentEvenWithoutContext(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev"})

	logger.Info("started")

	got := only(t, buf)
	for _, k := range []string{"request_id", "trace_id", "span_id"} {
		if v, ok := got[k]; !ok || v != "" {
			t.Errorf("%s = %v (present=%v), want an empty string", k, v, ok)
		}
	}
}

func TestEveryServiceUsesTheSameFieldNames(t *testing.T) {
	catalog, catalogBuf := newLogger(t, logging.Config{Service: "catalog", Env: "prod"})
	order, orderBuf := newLogger(t, logging.Config{Service: "order", Env: "prod"})

	catalog.Info("ping")
	order.Info("ping")

	keys := func(m map[string]any) []string { return slices.Sorted(maps.Keys(m)) }
	a, b := only(t, catalogBuf), only(t, orderBuf)
	if !slices.Equal(keys(a), keys(b)) {
		t.Errorf("field names differ:\ncatalog %v\norder   %v", keys(a), keys(b))
	}
	if a["service"] == b["service"] {
		t.Error("service should differ")
	}
}

func TestSensitiveFieldsAreRedacted(t *testing.T) {
	const value = "0901234567"
	for _, key := range []string{
		"phone", "Phone", "user_phone", "phone_number", "email", "password", "otp",
		"token", "access-token", "refresh_token", "authorization", "cookie", "shipping_address",
		"date_of_birth", "baby_name",
		// camelCase: Connect-JSON (protojson) and GraphQL variables use it
		"phoneNumber", "refreshToken", "accessToken", "idToken", "userEmail", "APIKey", "shippingAddress",
		// names and free-form address/notes (Decree 13 personal data)
		"full_name", "fullName", "recipient", "recipientName", "receiver_name", "street", "line1", "addressLine2",
		"note", "deliveryNote",
	} {
		t.Run(key, func(t *testing.T) {
			logger, buf := newLogger(t, logging.Config{Service: "user", Env: "dev"})
			logger.Info("signup", key, value)
			if strings.Contains(buf.String(), value) {
				t.Errorf("%s leaked: %s", key, buf)
			}
			if !strings.Contains(buf.String(), "[REDACTED]") {
				t.Errorf("%s: expected [REDACTED]: %s", key, buf)
			}
		})
	}
}

// Ordinary camelCase keys must survive: the redaction is by word, not by substring.
func TestCamelCaseKeysThatAreNotSensitiveAreKept(t *testing.T) {
	for _, key := range []string{"productId", "listingPrice", "tokenizer", "notebook", "userID"} {
		logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev"})
		logger.Info("x", key, "visible")
		if !strings.Contains(buf.String(), "visible") {
			t.Errorf("%s was redacted: %s", key, buf)
		}
	}
}

func TestSensitiveFieldsInsideGroupsAreRedacted(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "user", Env: "dev"})

	logger.Info("signup", slog.Group("customer", "phone", "0901234567", "user_id", "u-1"))

	out := buf.String()
	if strings.Contains(out, "0901234567") {
		t.Errorf("phone leaked: %s", out)
	}
	if !strings.Contains(out, `"user_id":"u-1"`) {
		t.Errorf("non-sensitive field was dropped: %s", out)
	}
}

func TestConfigSecretIsRedactedUnderAnyKey(t *testing.T) {
	var s config.Secret
	if err := s.UnmarshalText([]byte("hunter2")); err != nil {
		t.Fatal(err)
	}
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev"})

	logger.Info("connected", "db", s)

	if strings.Contains(buf.String(), "hunter2") {
		t.Errorf("config.Secret leaked: %s", buf)
	}
}

func TestOrdinaryFieldsAreKept(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "order", Env: "dev"})

	logger.Info("done", "order_id", "o-1", "phone_count", 2, "token_bucket", "gateway")

	got := only(t, buf)
	if got["order_id"] != "o-1" || got["phone_count"] != float64(2) || got["token_bucket"] != "gateway" {
		t.Errorf("ordinary fields altered: %v", got)
	}
}

func TestMultiLineMessageStaysOneLogLine(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "order", Env: "dev"})

	logger.Error("boom\nsecond line", "error", "a\nb")

	only(t, buf)
}

func TestDebugIsOffByDefault(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "order", Env: "prod"})
	logger.Debug("noisy")
	if buf.Len() != 0 {
		t.Errorf("debug logged by default: %s", buf)
	}

	logger, buf = newLogger(t, logging.Config{Service: "order", Env: "prod", Level: slog.LevelDebug})
	logger.Debug("noisy")
	if buf.Len() == 0 {
		t.Error("debug not logged with Level=Debug")
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	for _, cfg := range []logging.Config{
		{Service: "", Env: "dev"},
		{Service: "catalog", Env: ""},
		{Service: "catalog", Env: "production"},
	} {
		if _, err := logging.New(&bytes.Buffer{}, cfg); err == nil {
			t.Errorf("%+v: expected an error", cfg)
		}
	}
}
