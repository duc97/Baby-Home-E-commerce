package ingest

import (
	"sync"
	"time"
)

const (
	window     = 10 * time.Second
	maxTracked = 100_000 // about 6 MB
)

// limiter counts events per anonymous_id in a fixed window. shortcut: in memory and per replica, and an id costs nothing to invent,
// so this stops a runaway client, not an attacker; the per-address limit at the edge (infra/envoy/envoy.yaml) is the backstop. When
// the table is full of live ids it stops counting (fail open, counted by the caller) rather than refuse real visitors.
type limiter struct {
	mu        sync.Mutex
	limit     func() int // events per window, read at every call
	seen      map[string]entry
	lastSweep time.Time
}

type entry struct {
	start time.Time
	n     int
}

func newLimiter(limit int) *limiter {
	return &limiter{limit: func() int { return limit }, seen: make(map[string]entry)}
}

// allow adds n events to id's window; ok is false when that goes over the limit, full when the table had no room to count.
func (l *limiter) allow(id string, n int, now time.Time) (ok, full bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, found := l.seen[id]
	if !found && len(l.seen) >= maxTracked {
		if now.Sub(l.lastSweep) >= window { // a scan of the whole table at most once a window, or a flood of new ids would hold the lock for every request
			l.lastSweep = now
			for k, v := range l.seen {
				if now.Sub(v.start) >= window {
					delete(l.seen, k)
				}
			}
		}
		if len(l.seen) >= maxTracked {
			return true, true
		}
	}
	if now.Sub(e.start) >= window {
		e = entry{start: now}
	}
	if e.n+n > l.limit() {
		return false, false
	}
	e.n += n
	l.seen[id] = e
	return true, false
}
