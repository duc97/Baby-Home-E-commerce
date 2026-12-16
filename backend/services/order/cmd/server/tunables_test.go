package main

import (
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig/dynconfigtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

// What an operator writes to scope svc-order meets the real payload type and its bounds.
func TestThePayloadOfScopeSvcOrder(t *testing.T) {
	def := model.DefaultTunables()
	src, err := dynconfig.New(dynconfig.Options[model.Tunables]{Service: serviceName, Defaults: def, Validate: model.Tunables.Validate})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := src.Parse([]byte(`{}`)); err != nil || got != def {
		t.Fatalf("{} must be the defaults: %v %+v", err, got)
	}
	if got, err := src.Parse([]byte(`{"expireAfterMinutes":13}`)); err != nil || got.ExpireAfterMinutes != 13 {
		t.Fatalf("%v %+v", err, got)
	}
	for name, payload := range map[string]string{
		"an unknown key": `{"expireAfter":13}`, "longer": `{"expireAfterMinutes":16}`, "under the payment window": `{"expireAfterMinutes":10}`,
		"a loyalty value": `{"pointValue":20}`,
	} {
		if _, err := src.Parse([]byte(payload)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A running order follows its scope over the real client.
func TestOrderFollowsItsScope(t *testing.T) {
	sc := dynconfigtest.New(t)
	src := dynconfigtest.Source(t, sc, model.DefaultTunables(), model.Tunables.Validate)
	sc.Put(`{"expireAfterMinutes":13}`)
	dynconfigtest.Eventually(t, "applied", func() bool { return src.Get().ExpireAfterMinutes == 13 })
	sc.Put(`{"expireAfterMinutes":9}`) // rejected: the last good one stays
	dynconfigtest.Eventually(t, "rejected", func() bool { return sc.Hits() > 4 })
	if src.Get().ExpireAfterMinutes != 13 {
		t.Fatalf("%+v", src.Get())
	}
}
