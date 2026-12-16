// Package ingest is POST /api/v1/events: the browser's and the app's behavior events, checked and handed to Kafka without ever
// waiting for it (docs/backend-plan.html §5.8). The route is open to anyone, so nothing here is trusted: the consent flag, the
// anonymous_id and the displayed price are what the client says, and are written as such.
package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	analyticsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/analytics/v1"
)

const (
	// maxBody (bytes) and maxEvents are the limits of one batch (B8.5); a bigger one is refused whole.
	maxBody   = 64 << 10
	maxEvents = 50
	// Topic is the topic the events go to (database-design §9).
	Topic = "user-behavior.v1"
)

var (
	meter       = otel.Meter("tracking")
	accepted    = must(meter.Int64Counter("tracking_behavior_accepted_total", metric.WithDescription("behavior events handed to the writer")))
	rejected    = must(meter.Int64Counter("tracking_behavior_rejected_total", metric.WithDescription("behavior events left out before the writer, by reason")))
	limiterFull = must(meter.Int64Counter("tracking_behavior_limiter_full_total", metric.WithDescription("batches let through uncounted because the rate-limit table was full of live ids")))
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func count(c metric.Int64Counter, n int, reason string) {
	c.Add(context.Background(), int64(n), metric.WithAttributes(attribute.String("reason", reason))) // reason is always one of our own constants
}

// botMarks are what an obvious automated client calls itself. A User-Agent is free to change: this keeps out the honest ones only.
var botMarks = []string{"bot", "crawl", "spider", "slurp", "headless", "curl/", "wget", "python-", "go-http-client", "java/", "libwww"}

// Handler serves the intake. Write takes one checked event and must never block or fail the request.
type Handler struct {
	Write func(*analyticsv1.BehaviorEvent)
	Now   func() time.Time
	rate  *limiter
}

// New is a Handler that lets one anonymous_id send at most perWindow events in 10 seconds.
func New(write func(*analyticsv1.BehaviorEvent), perWindow int) *Handler {
	return &Handler{Write: write, Now: time.Now, rate: newLimiter(perWindow)}
}

// WithTunables makes the per-visitor rate come from get at every batch, instead of perWindow.
func (h *Handler) WithTunables(get func() Tunables) *Handler {
	h.rate.limit = func() int { return get().RatePerWindow }
	return h
}

// ServeHTTP answers 202 once a batch is valid, whether or not its events are kept (a client cannot tell consent or a bot filter from
// success), 400 for a broken batch, 413 for a big one, 429 over the rate limit. It never reports a reason in the body.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if ua := strings.ToLower(r.UserAgent()); ua == "" || containsAny(ua, botMarks) {
		count(rejected, 1, "bot")
		w.WriteHeader(http.StatusAccepted)
		return
	}
	// sendBeacon posts text/plain, so the content type is not checked.
	var b batch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&b); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			count(rejected, 1, "body_too_large")
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		count(rejected, 1, "bad_json")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	n := len(b.Events)
	if n == 0 || n > maxEvents {
		count(rejected, max(n, 1), "batch_size")
		if n == 0 {
			w.WriteHeader(http.StatusBadRequest)
		} else {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		}
		return
	}
	if reason := checkEnvelope(&b); reason != "" {
		count(rejected, n, reason)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if !b.Consent { // what the client says: a forged true is not caught, a withdrawal only counts from the next batch
		count(rejected, n, "no_consent")
		w.WriteHeader(http.StatusAccepted)
		return
	}
	now := h.Now()
	ok, full := h.rate.allow(b.AnonymousID, n, now)
	if full {
		limiterFull.Add(context.Background(), 1)
	}
	if !ok {
		count(rejected, n, "rate_limited")
		w.Header().Set("Retry-After", "10")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	for _, raw := range b.Events {
		var we wireEvent
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&we); err != nil {
			count(rejected, 1, "bad_event")
			continue
		}
		ev, reason := convert(&we, &b, now)
		if reason != "" {
			count(rejected, 1, reason)
			continue
		}
		count(accepted, 1, "ok")
		h.Write(ev)
	}
	w.WriteHeader(http.StatusAccepted)
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
