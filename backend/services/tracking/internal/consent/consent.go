// Package consent is tracking's view of who agreed to what: the compacted topic user-consent.v1 read into memory (tracking has no
// database). The topic is the only writer of the table, so what tracking acts on is what the AI side can read.
package consent

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/protobuf/proto"

	analyticsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/analytics/v1"
)

type answer struct {
	granted bool
	at      time.Time
}

// Table holds the latest answer to each (user, purpose); an older record never replaces a newer one.
type Table struct {
	mu sync.RWMutex
	m  map[string]answer
}

// NewTable returns an empty table, which Load fills.
func NewTable() *Table { return &Table{m: map[string]answer{}} }

// Key is the key of a record in user-consent.v1: the compaction keeps the latest answer of each purpose.
func Key(userID, purpose string) string { return userID + ":" + purpose }

func (t *Table) apply(key string, granted bool, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if cur, ok := t.m[key]; !ok || !at.Before(cur.at) {
		t.m[key] = answer{granted, at}
	}
}

// Allows says whether the user's latest answer is a grant that was already given at eventTime. Both halves matter: a
// withdrawal after the event still stops it (the person no longer agrees), and an event from before the grant is not covered by it.
func (t *Table) Allows(userID, purpose string, eventTime time.Time) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	a, ok := t.m[Key(userID, purpose)]
	return ok && a.granted && !a.at.After(eventTime)
}

// Known reports whether the table holds any answer to the purpose, a refusal included: a user with none may just not have reached it yet.
func (t *Table) Known(userID, purpose string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	_, ok := t.m[Key(userID, purpose)]
	return ok
}

// Newer reports whether the table already holds an answer to the purpose that is newer than at: a late, older one must not be
// written to the topic, where the last write wins whatever its time.
func (t *Table) Newer(userID, purpose string, at time.Time) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	a, ok := t.m[Key(userID, purpose)]
	return ok && a.at.After(at)
}

// settle is how long Load waits for a record before it takes the topic as read to its end: compaction leaves gaps in the offsets, so the end offset alone
// cannot say it.
const settle = 3 * time.Second

// Load reads topic from its start into t and keeps reading until ctx ends. ready is called once, when the table holds what the
// topic held when Load began. cl must be a client without a group that consumes topic from the start (kgo.ConsumeResetOffset).
func (t *Table) Load(ctx context.Context, cl *kgo.Client, topic string, ready func()) error {
	ends, err := kadm.NewClient(cl).ListEndOffsets(ctx, topic)
	if err != nil {
		return fmt.Errorf("end offsets of %s: %w", topic, err)
	}
	pending := map[int32]int64{}
	ends.Each(func(o kadm.ListedOffset) {
		if o.Err == nil && o.Offset > 0 {
			pending[o.Partition] = o.Offset
		}
	})
	done, seen := false, false
	signal := func() {
		if !done && len(pending) == 0 {
			done = true
			ready()
		}
	}
	signal()
	for {
		pctx, cancel := context.WithTimeout(ctx, settle)
		fetches := cl.PollFetches(pctx)
		idle := pctx.Err() != nil && ctx.Err() == nil
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if fetches.IsClientClosed() {
			return kgo.ErrClientClosed
		}
		for _, e := range fetches.Errors() {
			if !errors.Is(e.Err, context.DeadlineExceeded) {
				return fmt.Errorf("fetch %s/%d: %w", e.Topic, e.Partition, e.Err)
			}
		}
		fetches.EachRecord(func(r *kgo.Record) {
			seen = true
			var rec analyticsv1.ConsentRecord
			if proto.Unmarshal(r.Value, &rec) == nil && rec.GetOccurredAt() != nil {
				t.apply(string(r.Key), rec.GetGranted(), rec.GetOccurredAt().AsTime())
			}
			if end, ok := pending[r.Partition]; ok && r.Offset+1 >= end {
				delete(pending, r.Partition)
			}
		})
		if idle && seen { // silence after the topic answered at all: the offsets left are compacted away
			clear(pending)
		}
		signal()
	}
}
