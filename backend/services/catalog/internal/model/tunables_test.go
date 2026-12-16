package model

import (
	"testing"
	"time"
)

// These are the values catalog ran with before they became tunable: changing one is a decision, not a refactor.
func TestDefaultTunablesAreTodaysValues(t *testing.T) {
	d := DefaultTunables()
	if d.ProductTTL() != 5*time.Minute || d.SlugTTL() != time.Hour || d.SearchTimeout() != 300*time.Millisecond || d.SearchMaxConcurrent != 3 || d.SearchLimit != 24 || d.MaxPriceRisePct != 50 {
		t.Errorf("%+v", d)
	}
	for _, pool := range []int{2, 8, 20} { // a small pool must still accept the defaults
		if err := d.Validate(pool); err != nil {
			t.Errorf("pool %d: %v", pool, err)
		}
	}
}

func TestTunablesBounds(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*Tunables)
		pool   int
		ok     bool
	}{
		"as is":                                {func(*Tunables) {}, 8, true},
		"shortest ttl":                         {func(t *Tunables) { t.ProductTTLSeconds = 1 }, 8, true},
		"ttl 0":                                {func(t *Tunables) { t.ProductTTLSeconds = 0 }, 8, false},
		"ttl over a day":                       {func(t *Tunables) { t.SlugTTLSeconds = 86401 }, 8, false},
		"search timeout 49 ms":                 {func(t *Tunables) { t.SearchTimeoutMs = 49 }, 8, false},
		"search timeout 2 s":                   {func(t *Tunables) { t.SearchTimeoutMs = 2000 }, 8, true},
		"search timeout over 2 s":              {func(t *Tunables) { t.SearchTimeoutMs = 2001 }, 8, false},
		"all but three connections":            {func(t *Tunables) { t.SearchMaxConcurrent = 5 }, 8, true},
		"all but two connections":              {func(t *Tunables) { t.SearchMaxConcurrent = 6 }, 8, false},
		"the whole pool":                       {func(t *Tunables) { t.SearchMaxConcurrent = 8 }, 8, false},
		"more than the default in a pool of 2": {func(t *Tunables) { t.SearchMaxConcurrent = 4 }, 2, false},
		"a product page cached for a day":      {func(t *Tunables) { t.ProductTTLSeconds = 3601 }, 8, false},
		"a product page cached for an hour":    {func(t *Tunables) { t.ProductTTLSeconds = 3600 }, 8, true},
		"a slug cached for a day":              {func(t *Tunables) { t.SlugTTLSeconds = 86400 }, 8, true},
		"no search at all":                     {func(t *Tunables) { t.SearchMaxConcurrent = 0 }, 8, false},
		"search limit 0":                       {func(t *Tunables) { t.SearchLimit = 0 }, 8, false},
		"search limit over 100":                {func(t *Tunables) { t.SearchLimit = 101 }, 8, false},
		"a stricter rise guard":                {func(t *Tunables) { t.MaxPriceRisePct = 10 }, 8, true},
		"a rise guard under its floor":         {func(t *Tunables) { t.MaxPriceRisePct = 9 }, 8, false},
		"a looser rise guard":                  {func(t *Tunables) { t.MaxPriceRisePct = 51 }, 8, false},
	} {
		v := DefaultTunables()
		tc.change(&v)
		if err := v.Validate(tc.pool); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
