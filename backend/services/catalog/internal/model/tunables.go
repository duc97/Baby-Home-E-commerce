package model

import (
	"errors"
	"fmt"
	"time"
)

// Tunables is what an operator may change at runtime through the config service (scope svc-catalog): the product cache's
// lifetimes and the search limits. Plain numbers (the unit is in the name) so this package depends on the standard library only.
type Tunables struct {
	// How long a cached product page and a slug lookup may be stale; a write invalidates them anyway. A shorter time during
	// a sale or a price correction; the price charged is always re-checked by cart and order. The time is fixed when an entry
	// is written: entries already cached keep the old one, so a shorter time is fully in force only after the old time.
	ProductTTLSeconds int `json:"productTtlSeconds"`
	SlugTTLSeconds    int `json:"slugTtlSeconds"`
	// A generic query can take 200-400 ms on 50k products when the planner seq-scans, so search has its own short deadline, and
	// at most SearchMaxConcurrent run at once, so the slow ones cannot take the whole DB pool from the product pages.
	SearchTimeoutMs     int `json:"searchTimeoutMs"`
	SearchMaxConcurrent int `json:"searchMaxConcurrent"`
	SearchLimit         int `json:"searchLimit"` // products returned
	// A regular price raised by more than this many percent needs confirm_large_change (a typo guard, checked once when
	// the price is written; nothing is stored). Only lower than 50: a stricter guard, never a looser one.
	MaxPriceRisePct int `json:"maxPriceRisePct"`
}

// DefaultTunables are today's values.
func DefaultTunables() Tunables {
	return Tunables{ProductTTLSeconds: 300, SlugTTLSeconds: 3600, SearchTimeoutMs: 300, SearchMaxConcurrent: 3, SearchLimit: 24, MaxPriceRisePct: 50}
}

// ProductTTL is the cached product page's lifetime.
func (t Tunables) ProductTTL() time.Duration { return time.Duration(t.ProductTTLSeconds) * time.Second }

// SlugTTL is the cached slug lookup's lifetime.
func (t Tunables) SlugTTL() time.Duration { return time.Duration(t.SlugTTLSeconds) * time.Second }

// SearchTimeout is the deadline of one search.
func (t Tunables) SearchTimeout() time.Duration {
	return time.Duration(t.SearchTimeoutMs) * time.Millisecond
}

// Validate is the bounds. Concurrent searches leave at least three connections of the pool to the product pages and the writes;
// the default is always allowed. A product page is never cached longer than an hour (the slug may be, a day).
func (t Tunables) Validate(dbPool int) error {
	in := func(name string, v, lo, hi int) error {
		if v < lo || v > hi {
			return fmt.Errorf("%s must be %d to %d", name, lo, hi)
		}
		return nil
	}
	return errors.Join(
		in("productTtlSeconds", t.ProductTTLSeconds, 1, 3600),
		in("slugTtlSeconds", t.SlugTTLSeconds, 1, 86400),
		in("searchTimeoutMs", t.SearchTimeoutMs, 50, 2000),
		in("searchMaxConcurrent", t.SearchMaxConcurrent, 1, max(dbPool-3, DefaultTunables().SearchMaxConcurrent)),
		in("searchLimit", t.SearchLimit, 1, 100),
		in("maxPriceRisePct", t.MaxPriceRisePct, 10, DefaultTunables().MaxPriceRisePct),
	)
}
