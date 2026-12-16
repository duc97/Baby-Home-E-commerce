package main

import (
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig/dynconfigtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

const pool = 8

func validate(t model.Tunables) error { return t.Validate(pool) }

// What an operator writes to scope svc-catalog meets the real payload type and its bounds.
func TestThePayloadOfScopeSvcCatalog(t *testing.T) {
	def := model.DefaultTunables()
	src, err := dynconfig.New(dynconfig.Options[model.Tunables]{Service: serviceName, Defaults: def, Validate: validate})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := src.Parse([]byte(`{}`)); err != nil || got != def {
		t.Fatalf("{} must be the defaults: %v %+v", err, got)
	}
	want := def
	want.SearchLimit = 12
	if got, err := src.Parse([]byte(`{"searchLimit":12}`)); err != nil || got != want {
		t.Fatalf("an override changes its own key only: %v %+v", err, got)
	}
	for name, payload := range map[string]string{
		"an unknown key": `{"searchLimits":12}`, "out of bounds": `{"searchTimeoutMs":10}`, "the whole pool": `{"searchMaxConcurrent":8}`,
		"a product page cached for a day": `{"productTtlSeconds":86400}`, "a looser rise guard": `{"maxPriceRisePct":80}`,
	} {
		if _, err := src.Parse([]byte(payload)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A running catalog follows its scope over the real client.
func TestCatalogFollowsItsScope(t *testing.T) {
	sc := dynconfigtest.New(t)
	src := dynconfigtest.Source(t, sc, model.DefaultTunables(), validate)
	sc.Put(`{"searchLimit":12}`)
	dynconfigtest.Eventually(t, "applied", func() bool { return src.Get().SearchLimit == 12 })
	if got := src.Get(); got.SearchMaxConcurrent != 3 {
		t.Fatalf("a key left out keeps its default: %+v", got)
	}
}
