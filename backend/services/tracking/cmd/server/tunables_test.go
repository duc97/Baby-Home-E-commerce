package main

import (
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig/dynconfigtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/tracking/internal/ingest"
)

// What an operator writes to scope svc-tracking meets the real payload type and its bounds.
func TestThePayloadOfScopeSvcTracking(t *testing.T) {
	def := ingest.DefaultTunables(500)
	src, err := dynconfig.New(dynconfig.Options[ingest.Tunables]{Service: serviceName, Defaults: def, Validate: ingest.Tunables.Validate})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := src.Parse([]byte(`{}`)); err != nil || got != def {
		t.Fatalf("{} must be the defaults: %v %+v", err, got)
	}
	want := def
	want.RatePerWindow = 900
	if got, err := src.Parse([]byte(`{"ratePerWindow":900}`)); err != nil || got != want {
		t.Fatalf("an override changes its own key only: %v %+v", err, got)
	}
	for name, payload := range map[string]string{
		"an unknown key": `{"rate":900}`, "out of bounds": `{"ratePerWindow":0}`, "shedding switched off": `{"highWaterPercent":100}`,
	} {
		if _, err := src.Parse([]byte(payload)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A running intake follows its scope over the real client.
func TestTrackingFollowsItsScope(t *testing.T) {
	sc := dynconfigtest.New(t)
	src := dynconfigtest.Source(t, sc, ingest.DefaultTunables(500), ingest.Tunables.Validate)
	sc.Put(`{"ratePerWindow":900}`)
	dynconfigtest.Eventually(t, "applied", func() bool { return src.Get().RatePerWindow == 900 })
	if got := src.Get(); got.SampleOneIn != 10 {
		t.Fatalf("a key left out keeps its default: %+v", got)
	}
}
