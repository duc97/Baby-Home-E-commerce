// Package resilience holds what an operator may change at runtime about the gateway's calls to one upstream service (config
// scope svc-gateway, key "upstreams"): the per-call timeout and when the breaker trips. The bulkhead size, the open duration,
// the probe count and the addresses stay in the environment: gobreaker fixes the last two when the breaker is built, and a
// bulkhead is a semaphore of a fixed size.
package resilience

import (
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/sony/gobreaker/v2"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
)

// Upstream is one service's tunables.
type Upstream struct {
	Timeout        dynconfig.Duration `json:"timeout"`        // per call; the upstream is told the deadline too
	MinCalls       int                `json:"minCalls"`       // judged calls in the last 10 s before the breaker may open
	FailurePercent int                `json:"failurePercent"` // share of them that failed, at which it opens
}

// Default is today's breaker (10 calls, half failed) with the service's compiled or environment timeout.
func Default(timeout time.Duration) Upstream {
	return Upstream{Timeout: dynconfig.Duration(timeout), MinCalls: 10, FailurePercent: 50}
}

// Tunables are the shoppers' clients: the staff ones keep their own fixed timeouts and breakers.
type Tunables struct {
	Catalog Upstream `json:"catalog"`
	User    Upstream `json:"user"`
	Cart    Upstream `json:"cart"`
	Order   Upstream `json:"order"`
	Content Upstream `json:"content"`
}

const (
	minTimeout  = 100 * time.Millisecond // absolute floor; a quarter of the default if higher (below that a normal slow call trips the shared breaker)
	roomTimeout = 5 * time.Second        // a config may go this high, or to the default if that is higher
	maxTimeout  = 28 * time.Second       // a payload's ceiling per call (not per GraphQL request): Envoy cuts a route at 30 s (infra/envoy/envoy.yaml)
	minMinCalls = 5
	maxMinCalls = 100 // judged per 10 s: more could never be reached on a quiet site, which would switch the breaker off
	minFailPct  = 10
	maxFailPct  = 90 // 100 would need every call to fail: no breaker
)

// Validate is the bounds, against def (the defaults the gateway runs with).
func (t Tunables) Validate(def Tunables) error {
	var errs []error
	for _, u := range []struct {
		name   string
		v, def Upstream
	}{{"catalog", t.Catalog, def.Catalog}, {"user", t.User, def.User}, {"cart", t.Cart, def.Cart}, {"order", t.Order, def.Order}, {"content", t.Content, def.Content}} {
		def := time.Duration(u.def.Timeout)
		lo, hi := min(def, max(minTimeout, def/4)), min(maxTimeout, max(roomTimeout, def))
		// The pod's own default is never refused (the old gateway booted on it), so a large *_TIMEOUT still boots with the feature off.
		if d := time.Duration(u.v.Timeout); d != def && (d < lo || d > hi) {
			errs = append(errs, fmt.Errorf("%s.timeout must be %s to %s", u.name, lo, hi))
		}
		if u.v.MinCalls < minMinCalls || u.v.MinCalls > maxMinCalls {
			errs = append(errs, fmt.Errorf("%s.minCalls must be %d to %d", u.name, minMinCalls, maxMinCalls))
		}
		if u.v.FailurePercent < minFailPct || u.v.FailurePercent > maxFailPct {
			errs = append(errs, fmt.Errorf("%s.failurePercent must be %d to %d", u.name, minFailPct, maxFailPct))
		}
		if u.v.MinCalls*u.v.FailurePercent <= 100 { // a single failure could open it: one slow answer would shed the upstream
			errs = append(errs, fmt.Errorf("%s: minCalls x failurePercent must be over 100", u.name))
		}
	}
	return errors.Join(errs...)
}

// Live is what one client reads at every call and every breaker decision. Until Follow it answers Default(timeout).
type Live struct {
	get atomic.Pointer[func() Upstream]
	def Upstream
}

// NewLive is a Live on the fixed timeout and today's breaker.
func NewLive(timeout time.Duration) *Live { return &Live{def: Default(timeout)} }

// Follow makes l read get from now on (the config service's, through dynconfig).
func (l *Live) Follow(get func() Upstream) { l.get.Store(&get) }

func (l *Live) now() Upstream {
	if g := l.get.Load(); g != nil {
		return (*g)()
	}
	return l.def
}

// Timeout is the deadline of the next call.
func (l *Live) Timeout() time.Duration { return time.Duration(l.now().Timeout) }

// Trip is the breaker's ReadyToTrip. gobreaker asks it on every failure while closed, so a changed threshold is used at once and
// no state is rebuilt or reset: lowering it opens the breaker at the next failure only if the window already deserves that.
func (l *Live) Trip(c gobreaker.Counts) bool {
	u := l.now()
	judged := c.TotalSuccesses + c.TotalFailures
	return int64(judged) >= int64(u.MinCalls) && int64(c.TotalFailures)*100 >= int64(judged)*int64(u.FailurePercent)
}
