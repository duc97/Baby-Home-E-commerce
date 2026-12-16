// Package health serves the liveness and readiness probes (docs/backend-steps.html B1.4).
//
// Livez answers "is the process alive?" and never looks at dependencies: if it did, a slow
// database would make an orchestrator restart every instance at once and turn a small
// incident into an outage. Readyz answers "should traffic be sent here?": it runs the
// dependency checks, and fails as soon as the service starts shutting down so the load
// balancer stops routing to it before its listener closes.
package health

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

// Check is one dependency readiness depends on. Fn should honour ctx, but a check that
// does not is still cut off at the timeout.
type Check struct {
	Name string
	Fn   func(ctx context.Context) error
}

// Health holds the checks and the draining flag.
type Health struct {
	log      *slog.Logger
	timeout  time.Duration
	checks   []Check
	draining atomic.Bool

	mu      sync.Mutex
	failing map[string]bool // last known state per check, to log transitions only
}

// New returns probes running every check concurrently, each bounded by timeout.
func New(logger *slog.Logger, timeout time.Duration, checks ...Check) *Health {
	return &Health{
		log:     logging.Component(logger, "health"),
		timeout: timeout,
		checks:  checks,
		failing: make(map[string]bool, len(checks)),
	}
}

// SetDraining makes Readyz fail from now on. server.Run calls it when shutdown starts.
func (h *Health) SetDraining() { h.draining.Store(true) }

// Livez reports 200 while the process can serve HTTP at all.
func (h *Health) Livez(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

// Readyz reports 200 when every check passes, 503 otherwise or while draining. The body
// names the failing checks but never their errors: those go to the log, not to whoever
// can reach the probe.
func (h *Health) Readyz(w http.ResponseWriter, r *http.Request) {
	if h.draining.Load() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "draining"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	errs := make([]error, len(h.checks))
	var wg sync.WaitGroup
	for i, c := range h.checks {
		wg.Go(func() { errs[i] = run(ctx, c) })
	}
	wg.Wait()

	status, code := "ok", http.StatusOK
	results := make(map[string]string, len(h.checks))
	for i, c := range h.checks {
		results[c.Name] = "ok"
		if errs[i] != nil {
			results[c.Name] = "fail"
			status, code = "fail", http.StatusServiceUnavailable
		}
		h.record(ctx, c.Name, errs[i])
	}
	writeJSON(w, code, map[string]any{"status": status, "checks": results})
}

// run returns the check's result, or ctx's error if the check outlives the timeout.
func run(ctx context.Context, c Check) error {
	done := make(chan error, 1) // buffered: a late check finishes without blocking forever
	go func() { done <- c.Fn(ctx) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// record logs only when a check changes state; probes run every few seconds and would
// otherwise flood the log with identical lines.
func (h *Health) record(ctx context.Context, name string, err error) {
	h.mu.Lock()
	wasFailing := h.failing[name]
	h.failing[name] = err != nil
	h.mu.Unlock()

	switch {
	case err != nil && !wasFailing:
		h.log.ErrorContext(ctx, "dependency check failing", "check", name, "error", err)
	case err == nil && wasFailing:
		h.log.InfoContext(ctx, "dependency check recovered", "check", name)
	}
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}
