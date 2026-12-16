package resilience_test

import (
	"testing"
	"time"

	"github.com/sony/gobreaker/v2"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/resilience"
)

func defaults() resilience.Tunables {
	return resilience.Tunables{
		Catalog: resilience.Default(800 * time.Millisecond), User: resilience.Default(5 * time.Second), Cart: resilience.Default(3 * time.Second),
		Order: resilience.Default(25 * time.Second), Content: resilience.Default(800 * time.Millisecond),
	}
}

// The defaults are the numbers that were hard-coded in every client: 10 judged calls, half failed.
func TestDefaultsAreTheOldLiterals(t *testing.T) {
	if got := resilience.Default(time.Second); got != (resilience.Upstream{Timeout: dynconfig.Duration(time.Second), MinCalls: 10, FailurePercent: 50}) {
		t.Fatalf("%+v", got)
	}
	if err := defaults().Validate(defaults()); err != nil {
		t.Fatal(err)
	}
	l := resilience.NewLive(time.Second)
	for _, c := range []struct {
		ok, fail uint32
		want     bool
	}{{5, 4, false}, {5, 5, true}, {0, 10, true}, {9, 0, false}, {1, 9, true}, {6, 4, false}} {
		if got := l.Trip(gobreaker.Counts{TotalSuccesses: c.ok, TotalFailures: c.fail}); got != c.want {
			t.Errorf("%d ok %d failed: tripped %v", c.ok, c.fail, got)
		}
	}
}

func TestBounds(t *testing.T) {
	ms := func(n int) dynconfig.Duration { return dynconfig.Duration(time.Duration(n) * time.Millisecond) }
	for name, mut := range map[string]func(*resilience.Tunables){
		"catalog under a quarter of its default": func(x *resilience.Tunables) { x.Catalog.Timeout = ms(199) },
		"order under a quarter of its default":   func(x *resilience.Tunables) { x.Order.Timeout = ms(6249) },
		"timeout over the ceiling":               func(x *resilience.Tunables) { x.Catalog.Timeout = ms(5001) },
		"order over its default":                 func(x *resilience.Tunables) { x.Order.Timeout = ms(25001) },
		"minCalls too low":                       func(x *resilience.Tunables) { x.Catalog.MinCalls = 4 },
		"minCalls too high":                      func(x *resilience.Tunables) { x.Catalog.MinCalls = 101 },
		"failurePercent too low":                 func(x *resilience.Tunables) { x.Catalog.FailurePercent = 9 },
		"failurePercent switches off":            func(x *resilience.Tunables) { x.Catalog.FailurePercent = 91 },
		"one failure would open it":              func(x *resilience.Tunables) { x.Catalog.MinCalls, x.Catalog.FailurePercent = 5, 20 },
	} {
		tun := defaults()
		mut(&tun)
		if tun.Validate(defaults()) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	tun := defaults()
	tun.Order.Timeout = ms(6250)
	tun.Catalog = resilience.Upstream{Timeout: ms(200), MinCalls: 5, FailurePercent: 21}
	tun.User.Timeout = ms(5000)
	if err := tun.Validate(defaults()); err != nil {
		t.Errorf("the bounds themselves are allowed: %v", err)
	}
}

// An environment the old gateway accepted must still boot with the feature off: a timeout equal to the pod's own default is
// never refused, whatever its size; a payload that moves it is bounded (never over 28 s).
func TestADefaultOutsideTheCeilingStillBoots(t *testing.T) {
	def := defaults()
	def.Order = resilience.Default(30 * time.Second)
	if err := def.Validate(def); err != nil {
		t.Fatalf("the defaults are always inside: %v", err)
	}
	moved := def
	moved.Order.Timeout = dynconfig.Duration(29 * time.Second)
	if moved.Validate(def) == nil {
		t.Error("a payload may not move order past 28 s")
	}
}
