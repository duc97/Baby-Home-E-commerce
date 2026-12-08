package health_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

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

func newHealth(t *testing.T, timeout time.Duration, checks ...health.Check) (*health.Health, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	logger, err := logging.New(logs, logging.Config{Service: "catalog", Env: "dev", Format: logging.FormatJSON})
	if err != nil {
		t.Fatal(err)
	}
	return health.New(logger, timeout, checks...), logs
}

func probe(t *testing.T, h http.HandlerFunc) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %q", rec.Body.String())
	}
	return rec.Code, body
}

func ok(context.Context) error { return nil }

func failing(err error) func(context.Context) error {
	return func(context.Context) error { return err }
}

func TestLivezIgnoresDependencies(t *testing.T) {
	h, _ := newHealth(t, time.Second, health.Check{Name: "postgres", Fn: failing(errors.New("down"))})

	code, body := probe(t, h.Livez)

	if code != http.StatusOK || body["status"] != "ok" {
		t.Errorf("livez = %d %v, want 200 ok even with postgres down", code, body)
	}
}

func TestReadyzIsOKWhenEveryCheckPasses(t *testing.T) {
	h, _ := newHealth(t, time.Second, health.Check{Name: "postgres", Fn: ok}, health.Check{Name: "cache", Fn: ok})

	code, body := probe(t, h.Readyz)

	checks, _ := body["checks"].(map[string]any)
	if code != http.StatusOK || body["status"] != "ok" || checks["postgres"] != "ok" || checks["cache"] != "ok" {
		t.Errorf("readyz = %d %v", code, body)
	}
}

func TestReadyzFailsWithoutLeakingTheError(t *testing.T) {
	h, _ := newHealth(t, time.Second,
		health.Check{Name: "postgres", Fn: failing(errors.New("dial tcp 10.0.3.7:5432: connection refused"))},
		health.Check{Name: "cache", Fn: ok},
	)

	rec := httptest.NewRecorder()
	h.Readyz(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"postgres":"fail"`) || !strings.Contains(rec.Body.String(), `"cache":"ok"`) {
		t.Errorf("body = %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), "10.0.3.7") {
		t.Errorf("internal error detail leaked into the probe response: %s", rec.Body)
	}
}

func TestReadyzEnforcesTheTimeout(t *testing.T) {
	slow := func(ctx context.Context) error {
		select {
		case <-time.After(5 * time.Second):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	h, _ := newHealth(t, 100*time.Millisecond, health.Check{Name: "postgres", Fn: slow})

	start := time.Now()
	code, _ := probe(t, h.Readyz)

	if code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 for a check slower than the timeout", code)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("readyz took %s with a 100ms timeout", took)
	}
}

func TestChecksRunConcurrently(t *testing.T) {
	sleep := func(context.Context) error { time.Sleep(80 * time.Millisecond); return nil }
	h, _ := newHealth(t, 150*time.Millisecond,
		health.Check{Name: "a", Fn: sleep}, health.Check{Name: "b", Fn: sleep}, health.Check{Name: "c", Fn: sleep})

	if code, body := probe(t, h.Readyz); code != http.StatusOK {
		t.Errorf("three 80ms checks under a 150ms timeout = %d %v; they must run in parallel", code, body)
	}
}

func TestDrainingFailsReadinessWithoutRunningChecks(t *testing.T) {
	called := false
	h, _ := newHealth(t, time.Second, health.Check{Name: "postgres", Fn: func(context.Context) error {
		called = true
		return nil
	}})

	h.SetDraining()
	code, body := probe(t, h.Readyz)

	if code != http.StatusServiceUnavailable || body["status"] != "draining" {
		t.Errorf("readyz while draining = %d %v", code, body)
	}
	if called {
		t.Error("checks ran while draining")
	}
	if code, _ := probe(t, h.Livez); code != http.StatusOK {
		t.Errorf("livez while draining = %d, want 200 (the process is fine, just leaving)", code)
	}
}

func TestOnlyStateChangesAreLogged(t *testing.T) {
	var healthy = true
	var mu sync.Mutex
	check := func(context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		if healthy {
			return nil
		}
		return errors.New("connection refused")
	}
	set := func(v bool) { mu.Lock(); healthy = v; mu.Unlock() }
	h, logs := newHealth(t, time.Second, health.Check{Name: "postgres", Fn: check})

	for range 3 {
		probe(t, h.Readyz)
	}
	set(false)
	for range 5 {
		probe(t, h.Readyz)
	}
	set(true)
	for range 3 {
		probe(t, h.Readyz)
	}

	out := logs.String()
	if n := strings.Count(out, `"msg":"dependency check failing"`); n != 1 {
		t.Errorf("failure logged %d times, want once per transition:\n%s", n, out)
	}
	if n := strings.Count(out, `"msg":"dependency check recovered"`); n != 1 {
		t.Errorf("recovery logged %d times, want once:\n%s", n, out)
	}
	if !strings.Contains(out, `"error":"connection refused"`) || !strings.Contains(out, `"component":"health"`) {
		t.Errorf("failure log lacks the error detail or component:\n%s", out)
	}
}
