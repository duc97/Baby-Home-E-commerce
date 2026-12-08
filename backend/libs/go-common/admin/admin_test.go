package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/admin"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/health"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func setup(t *testing.T) (http.Handler, *slog.LevelVar, *syncBuffer) {
	t.Helper()
	var level slog.LevelVar // INFO
	logs := &syncBuffer{}
	logger, err := logging.New(logs, logging.Config{Service: "catalog", Env: "prod", Level: &level, Format: logging.FormatJSON})
	if err != nil {
		t.Fatal(err)
	}
	h := health.New(logger, time.Second, health.Check{Name: "postgres", Fn: func(context.Context) error { return nil }})
	return admin.Handler(h, &level, logger), &level, logs
}

func do(t *testing.T, h http.Handler, method, path, body string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: body is not JSON: %q", method, path, rec.Body.String())
	}
	return rec.Code, out
}

func TestServesTheProbes(t *testing.T) {
	h, _, _ := setup(t)
	for _, path := range []string{"/livez", "/readyz"} {
		if code, body := do(t, h, http.MethodGet, path, ""); code != http.StatusOK {
			t.Errorf("%s = %d %v", path, code, body)
		}
	}
}

func TestRaisesTheLevelTemporarilyThenReverts(t *testing.T) {
	h, level, logs := setup(t)

	code, body := do(t, h, http.MethodPut, "/admin/log-level", `{"level":"debug","for":"100ms"}`)
	if code != http.StatusOK || body["level"] != "DEBUG" || body["until"] == "" {
		t.Fatalf("PUT = %d %v", code, body)
	}
	if level.Level() != slog.LevelDebug {
		t.Fatalf("level = %v, want DEBUG", level.Level())
	}
	if _, got := do(t, h, http.MethodGet, "/admin/log-level", ""); got["level"] != "DEBUG" || got["default"] != "INFO" {
		t.Errorf("GET = %v", got)
	}

	deadline := time.Now().Add(2 * time.Second)
	for level.Level() != slog.LevelInfo && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if level.Level() != slog.LevelInfo {
		t.Fatal("level did not revert to INFO after its duration")
	}
	out := logs.String()
	if !strings.Contains(out, `"msg":"log level changed"`) || !strings.Contains(out, `"msg":"log level reverted"`) {
		t.Errorf("changes are not logged:\n%s", out)
	}
	if !strings.Contains(out, `"component":"admin"`) {
		t.Errorf("admin logs lack component=admin:\n%s", out)
	}
}

func TestSettingTheDefaultCancelsThePendingRevert(t *testing.T) {
	h, level, _ := setup(t)
	do(t, h, http.MethodPut, "/admin/log-level", `{"level":"debug","for":"1h"}`)

	code, body := do(t, h, http.MethodPut, "/admin/log-level", `{"level":"info"}`)

	if code != http.StatusOK || level.Level() != slog.LevelInfo || body["until"] != "" {
		t.Errorf("back to default = %d %v (level %v)", code, body, level.Level())
	}
}

func TestANewChangeReplacesTheOldTimer(t *testing.T) {
	h, level, _ := setup(t)
	do(t, h, http.MethodPut, "/admin/log-level", `{"level":"debug","for":"50ms"}`)
	do(t, h, http.MethodPut, "/admin/log-level", `{"level":"warn","for":"1h"}`)

	time.Sleep(150 * time.Millisecond)

	if level.Level() != slog.LevelWarn {
		t.Errorf("level = %v; the first change's timer must not revert the second change", level.Level())
	}
}

func TestRejectsInvalidChanges(t *testing.T) {
	h, level, _ := setup(t)
	for _, body := range []string{
		`{"level":"debug"}`,                     // non-default level without a duration
		`{"level":"debug","for":"2h"}`,          // longer than the 1h cap
		`{"level":"debug","for":"-1s"}`,         // nonsense duration
		`{"level":"verbose","for":"1m"}`,        // unknown level
		`not json`,                              //
		`{"level":"debug","for":"1m","x":true}`, // unknown field
		`{"level":"debug","for":"1m","pad":"` + strings.Repeat("x", 4096) + `"}`, // oversized body
	} {
		code, out := do(t, h, http.MethodPut, "/admin/log-level", body)
		if code != http.StatusBadRequest || out["error"] == "" {
			t.Errorf("%.40s… = %d %v, want 400 with an error", body, code, out)
		}
	}
	if level.Level() != slog.LevelInfo {
		t.Errorf("a rejected request changed the level to %v", level.Level())
	}
}

func TestUnknownPathsAre404(t *testing.T) {
	h, _, _ := setup(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
	_, _ = io.Copy(io.Discard, rec.Body)
}
