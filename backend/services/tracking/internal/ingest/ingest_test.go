package ingest_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	analyticsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/analytics/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/tracking/internal/ingest"
)

const (
	anon = "anon-0123456789abcdef"
	ua   = "Mozilla/5.0 (X11; Linux x86_64) Chrome/130"
)

var (
	reader = sdkmetric.NewManualReader()
	_      = func() bool {
		otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
		return true
	}()
	now = time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
)

// counter is the sum of a metric's points whose reason (or topic-less) attribute is reason ("" = all).
func counter(t *testing.T, name, reason string) int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	var sum int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if d, ok := m.Data.(metricdata.Sum[int64]); ok && m.Name == name {
				for _, p := range d.DataPoints {
					if v, _ := p.Attributes.Value("reason"); reason == "" || v.AsString() == reason {
						sum += p.Value
					}
				}
			}
		}
	}
	return sum
}

type rig struct {
	h   *ingest.Handler
	mu  sync.Mutex
	got []*analyticsv1.BehaviorEvent
}

func newRig(perWindow int) *rig {
	r := &rig{}
	r.h = ingest.New(func(ev *analyticsv1.BehaviorEvent) { r.mu.Lock(); r.got = append(r.got, ev); r.mu.Unlock() }, perWindow)
	r.h.Now = func() time.Time { return now }
	return r
}

// post sends a body and returns the status; the rig's events are in r.got.
func (r *rig) post(body any, agent string) int {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/events", strings.NewReader(string(raw)))
	req.Header.Set("User-Agent", agent)
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec.Code
}

type m = map[string]any

func ev(typ string, extra m) m {
	e := m{"event_id": fmt.Sprintf("0192a000-0000-7000-8000-%012d", time.Now().UnixNano()%1e12), "event_type": typ, "occurred_at": now.Add(-time.Second).Format(time.RFC3339)}
	for k, v := range extra {
		e[k] = v
	}
	return e
}

func click() m {
	return ev("product_click", m{"product_id": "p1", "list_type": "catalog", "list_id": "cat-1", "position": 3, "displayed_price_vnd": 250000, "is_flash_sale": false, "sort": "price_asc", "filters": m{"brand": "x"}})
}

func batchOf(consent bool, events ...m) m {
	return m{"anonymous_id": anon, "session_id": "sess-1", "locale": "vi", "platform": "web", "app_version": "1.0.0", "personalization_consent": consent, "events": events}
}

func TestValidBatchIsWrittenWithEnvelope(t *testing.T) {
	r := newRig(500)
	before := counter(t, "tracking_behavior_accepted_total", "")
	if code := r.post(batchOf(true, click(), ev("search", m{"search_id": "s1", "query": "sữa", "result_count": 0})), ua); code != 202 {
		t.Fatalf("status %d", code)
	}
	if len(r.got) != 2 {
		t.Fatalf("written %d, want 2", len(r.got))
	}
	e := r.got[0]
	if e.AnonymousId != anon || e.Locale != "vi" || e.Platform != "web" || e.Position != 3 || e.DisplayedPriceVnd != 250000 || e.Filters["brand"] != "x" || !e.ReceivedAt.AsTime().Equal(now) || e.SchemaVersion != 1 {
		t.Fatalf("event %+v", e)
	}
	if got := counter(t, "tracking_behavior_accepted_total", "") - before; got != 2 {
		t.Fatalf("accepted counter +%d, want 2", got)
	}
}

// One bad event in a batch costs only itself, and is counted.
func TestOneBadEventAmongFifty(t *testing.T) {
	r := newRig(500)
	events := make([]m, 50)
	for i := range events {
		events[i] = click()
	}
	events[7] = ev("product_click", m{"product_id": "p1"}) // no context
	before := counter(t, "tracking_behavior_rejected_total", "bad_value")
	if code := r.post(batchOf(true, events...), ua); code != 202 || len(r.got) != 49 {
		t.Fatalf("status %d written %d, want 202 and 49", code, len(r.got))
	}
	if got := counter(t, "tracking_behavior_rejected_total", "bad_value") - before; got != 1 {
		t.Fatalf("rejected +%d, want 1", got)
	}
}

func TestBatchRefusedWhole(t *testing.T) {
	r := newRig(500)
	big := make([]m, 51)
	for i := range big {
		big[i] = click()
	}
	cases := map[string]struct {
		body any
		want int
	}{
		"too many events": {batchOf(true, big...), 413},
		"no events":       {batchOf(true), 400},
		"bad locale":      {m{"anonymous_id": anon, "locale": "fr", "platform": "web", "personalization_consent": true, "events": []m{click()}}, 400},
		"short anon id":   {m{"anonymous_id": "abc", "locale": "vi", "platform": "web", "personalization_consent": true, "events": []m{click()}}, 400},
		"over 64 KB":      {batchOf(true, ev("search", m{"search_id": "s", "query": strings.Repeat("a", 70000), "result_count": 1})), 413},
		"not json":        {"nope", 400},
	}
	for name, c := range cases {
		if got := r.post(c.body, ua); got != c.want {
			t.Errorf("%s: status %d, want %d", name, got, c.want)
		}
	}
	if len(r.got) != 0 {
		t.Fatalf("%d events written from refused batches", len(r.got))
	}
}

func TestDroppedBeforeTheWriter(t *testing.T) {
	r := newRig(500)
	for name, c := range map[string]struct {
		body          m
		agent, reason string
	}{
		"no consent":    {batchOf(false, click()), ua, "no_consent"},
		"bot":           {batchOf(true, click()), "Mozilla/5.0 (compatible; Googlebot/2.1)", "bot"},
		"no user agent": {batchOf(true, click()), "", "bot"},
	} {
		before := counter(t, "tracking_behavior_rejected_total", c.reason)
		if code := r.post(c.body, c.agent); code != 202 {
			t.Errorf("%s: status %d, want 202 (the client must not learn why)", name, code)
		}
		if counter(t, "tracking_behavior_rejected_total", c.reason) != before+1 {
			t.Errorf("%s: not counted as %s", name, c.reason)
		}
	}
	if len(r.got) != 0 {
		t.Fatalf("%d events written", len(r.got))
	}
}

func TestRateLimitPerAnonymousID(t *testing.T) {
	r := newRig(3)
	if code := r.post(batchOf(true, click(), click(), click()), ua); code != 202 {
		t.Fatalf("first batch %d", code)
	}
	if code := r.post(batchOf(true, click()), ua); code != 429 {
		t.Fatalf("over the limit: status %d, want 429", code)
	}
	r.h.Now = func() time.Time { return now.Add(11 * time.Second) } // the next window
	if code := r.post(batchOf(true, click()), ua); code != 202 {
		t.Fatalf("next window: status %d", code)
	}
	if len(r.got) != 4 {
		t.Fatalf("written %d, want 4", len(r.got))
	}
}

// Each type needs its own fields; 0 is an answer for result_count and position.
func TestEventRules(t *testing.T) {
	ok := map[string]m{
		"page_view":              ev("page_view", m{"path": "/catalog", "utm_source": "fb"}),
		"zero results":           ev("search", m{"search_id": "s1", "query": "abc", "result_count": 0}),
		"position 0":             ev("product_impression", m{"product_id": "p", "list_type": "home", "list_id": "h", "position": 0, "displayed_price_vnd": 0, "is_flash_sale": true}),
		"add to cart":            ev("add_to_cart", m{"product_id": "p", "sku_id": "k", "quantity": 2, "list_type": "search", "search_id": "s1", "displayed_price_vnd": 10, "is_flash_sale": false}),
		"remove":                 ev("remove_from_cart", m{"product_id": "p", "quantity": 1}),
		"begin checkout":         ev("begin_checkout", nil),
		"search result click":    ev("search_result_click", m{"search_id": "s1", "product_id": "p", "position": 1}),
		"recommendation clicked": ev("recommendation_clicked", m{"recommendation_id": "r1", "product_id": "p"}),
	}
	bad := map[string]m{
		"unknown type":          ev("hover", nil),
		"page view no path":     ev("page_view", nil),
		"search no count":       ev("search", m{"search_id": "s1", "query": "abc"}),
		"click no position":     ev("product_click", m{"product_id": "p", "list_type": "home", "list_id": "h", "displayed_price_vnd": 1, "is_flash_sale": false}),
		"no price shown":        ev("product_view", m{"product_id": "p", "list_type": "home", "list_id": "h", "is_flash_sale": false}),
		"unknown list type":     ev("product_view", m{"product_id": "p", "list_type": "x", "list_id": "h", "displayed_price_vnd": 1, "is_flash_sale": false}),
		"add no quantity":       ev("add_to_cart", m{"product_id": "p", "list_type": "home", "list_id": "h", "displayed_price_vnd": 1, "is_flash_sale": false}),
		"html in query":         ev("search", m{"search_id": "s1", "query": "<script>", "result_count": 1}),
		"control char":          ev("search", m{"search_id": "s1", "query": "a\nb", "result_count": 1}),
		"unknown field":         ev("begin_checkout", m{"user_id": "u1"}),
		"event id not a uuid":   {"event_id": "x", "event_type": "begin_checkout", "occurred_at": now.Format(time.RFC3339)},
		"too old":               {"event_id": "0192a000-0000-7000-8000-000000000001", "event_type": "begin_checkout", "occurred_at": now.Add(-25 * time.Hour).Format(time.RFC3339)},
		"in the future":         {"event_id": "0192a000-0000-7000-8000-000000000002", "event_type": "begin_checkout", "occurred_at": now.Add(time.Hour).Format(time.RFC3339)},
		"bad id characters":     ev("remove_from_cart", m{"product_id": "p;drop", "quantity": 1}),
		"position out of range": ev("search_result_click", m{"search_id": "s1", "product_id": "p", "position": -1}),
	}
	for name, e := range ok {
		r := newRig(500)
		if r.post(batchOf(true, e), ua); len(r.got) != 1 {
			t.Errorf("%s: dropped, want kept", name)
		}
	}
	for name, e := range bad {
		r := newRig(500)
		if code := r.post(batchOf(true, e), ua); code != 202 || len(r.got) != 0 {
			t.Errorf("%s: status %d written %d, want 202 and dropped", name, code, len(r.got))
		}
	}
}

func TestWrongMethodAndPathAreNotThisHandlers(t *testing.T) {
	// main mounts the handler on "POST /api/v1/events" only; the mux answers 405/404 for the rest.
	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/events", newRig(1).h)
	for _, c := range []struct {
		method, path string
		want         int
	}{{"GET", "/api/v1/events", 405}, {"POST", "/api/v1/other", 404}} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.path, rec.Code, c.want)
		}
	}
}

// The CPU the intake takes per event (a batch of 25, checked and handed to a writer that does nothing).
func BenchmarkBatchOf25(b *testing.B) {
	h := ingest.New(func(*analyticsv1.BehaviorEvent) {}, 1<<30)
	h.Now = func() time.Time { return now }
	events := make([]m, 25)
	for i := range events {
		events[i] = click()
	}
	raw, _ := json.Marshal(batchOf(true, events...))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/events", strings.NewReader(string(raw)))
		req.Header.Set("User-Agent", ua)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/25, "ns/event")
}

// Many visitors at once (run with -race): the limiter and the writer see concurrent requests.
func TestConcurrentBatches(t *testing.T) {
	r := newRig(1 << 20)
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			for range 20 {
				b := batchOf(true, click(), click())
				b["anonymous_id"] = fmt.Sprintf("anon-%016d", i%8) // eight ids shared by 32 senders
				if code := r.post(b, ua); code != 202 {
					t.Errorf("status %d", code)
				}
			}
		})
	}
	wg.Wait()
	if len(r.got) != 32*20*2 {
		t.Fatalf("written %d, want %d", len(r.got), 32*20*2)
	}
}
