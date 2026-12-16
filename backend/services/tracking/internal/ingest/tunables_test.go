package ingest_test

import (
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/tracking/internal/ingest"
)

// These are the values the intake ran with before they became tunable: changing one is a decision, not a refactor.
func TestDefaultTunablesAreTodaysValues(t *testing.T) {
	d := ingest.DefaultTunables(500)
	if d.SampleOneIn != 10 || d.HighWaterPercent != 50 || d.RatePerWindow != 500 || d.Validate() != nil {
		t.Errorf("%+v", d)
	}
}

func TestTunablesBounds(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*ingest.Tunables)
		ok     bool
	}{
		"as is":          {func(*ingest.Tunables) {}, true},
		"no thinning":    {func(t *ingest.Tunables) { t.SampleOneIn = 1 }, true},
		"sample 0":       {func(t *ingest.Tunables) { t.SampleOneIn = 0 }, false}, // a modulo by zero
		"sample 1001":    {func(t *ingest.Tunables) { t.SampleOneIn = 1001 }, false},
		"high water 0":   {func(t *ingest.Tunables) { t.HighWaterPercent = 0 }, false},
		"high water 101": {func(t *ingest.Tunables) { t.HighWaterPercent = 101 }, false},
		"high water 91: shedding may not be switched off": {func(t *ingest.Tunables) { t.HighWaterPercent = 91 }, false},
		"high water 90":    {func(t *ingest.Tunables) { t.HighWaterPercent = 90 }, true},
		"no thinning (1)":  {func(t *ingest.Tunables) { t.SampleOneIn = 1 }, true}, // one in 1 keeps every event: on purpose
		"rate 0":           {func(t *ingest.Tunables) { t.RatePerWindow = 0 }, false},
		"rate over 100000": {func(t *ingest.Tunables) { t.RatePerWindow = 100_001 }, false},
	} {
		v := ingest.DefaultTunables(500)
		tc.change(&v)
		if err := v.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A changed config takes effect on the next event and the next batch, with no restart.
func TestThinningAndRateFollowTheTunables(t *testing.T) {
	cur := ingest.DefaultTunables(500)
	cur.SampleOneIn = 2
	s := downSink(t, 10).WithTunables(func() ingest.Tunables { return cur })
	for range 6 {
		s.Write(event("add_to_cart")) // past the mark of 5
	}
	before := counter(t, "tracking_behavior_sampled_out_total", "")
	for range 20 {
		s.Write(event("product_impression"))
	}
	if got := counter(t, "tracking_behavior_sampled_out_total", "") - before; got != 10 {
		t.Errorf("thinned %d of 20 impressions, want 10 (one in 2 kept)", got)
	}

	r := newRig(1000)
	r.h.WithTunables(func() ingest.Tunables { return cur })
	cur.RatePerWindow = 1
	if code := r.post(batchOf(true, click()), ua); code != 202 {
		t.Fatalf("first event: %d", code)
	}
	if code := r.post(batchOf(true, click()), ua); code != 429 {
		t.Errorf("over the new rate of 1: status %d, want 429", code)
	}
	cur.RatePerWindow = 10
	if code := r.post(batchOf(true, click()), ua); code != 202 {
		t.Errorf("after raising it: status %d, want 202", code)
	}
}
