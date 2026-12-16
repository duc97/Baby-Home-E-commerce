package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
)

const (
	opTimeout = 10 * time.Second // one statement or publish: a half-open connection must not hang the relay
	keepSent  = "7 days"
	batch     = 100
)

// Relay publishes the unsent outbox rows to JetStream (docs/backend-plan.html §5.4). Only one relay
// per database publishes: the one holding an advisory lock on a connection of its own, out of the
// pool. It sends rows one at a time, in id order (not commit order: a row that commits late goes out late), and marks a row only after JetStream acknowledged
// it, so a failure leaves that row and everything after it for the next try, in order. Delivery is
// at least once: a crash between the ack and the mark sends the row again, which the stream drops
// by its Nats-Msg-Id (within its dedup window) and a consumer by processed_events.
type Relay struct {
	Pool    *pgxpool.Pool
	JS      jetstream.JetStream
	Streams []string // the streams of this service's events, ensured before publishing
	Logger  *slog.Logger
	// Interval is the wait when nothing is unsent (500 ms when zero), Retry the wait before taking up
	// the leader role again after a failure or when another relay holds it (5 s when zero).
	Interval, Retry time.Duration

	afterPublish func(id string) error // tests only: fails the relay between the ack and the mark
}

// Run relays until ctx ends, taking the leader role whenever it is free. Every failure is logged
// and retried; a row nobody can publish (no stream takes its subject) blocks the rows after it on
// purpose, and shows as an error every few seconds.
func (r *Relay) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if err := r.lead(ctx); err != nil && ctx.Err() == nil {
			r.Logger.Error("outbox relay stopped", "error", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(orDefault(r.Retry, 5*time.Second)):
		}
	}
}

// lead returns nil when another relay is the leader.
func (r *Relay) lead(ctx context.Context) error {
	for _, s := range r.Streams {
		if err := natsjs.EnsureStream(ctx, r.JS, s); err != nil {
			return err
		}
	}
	c, err := r.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	db := c.Hijack() // not the pool's any more: the lock lives and dies with this connection
	defer func() { _ = db.Close(context.WithoutCancel(ctx)) }()

	var leader bool
	if err := r.exec(ctx, func(ctx context.Context) error {
		return db.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext('outbox-relay'))`).Scan(&leader)
	}); err != nil || !leader {
		return err
	}
	r.Logger.Info("outbox relay is the leader")
	var cleaned time.Time
	for {
		n, err := r.sendBatch(ctx, db)
		if err != nil {
			return err
		}
		if time.Since(cleaned) > time.Hour {
			if err := r.exec(ctx, func(ctx context.Context) error {
				_, err := db.Exec(ctx, `DELETE FROM outbox WHERE sent_at < now() - interval '`+keepSent+`'`)
				return err
			}); err != nil { // housekeeping: publishing goes on, and the next try is an hour away
				r.Logger.Warn("outbox cleanup failed", "error", err)
			}
			cleaned = time.Now()
		}
		if n < batch {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(orDefault(r.Interval, 500*time.Millisecond)):
			}
		}
	}
}

func orDefault(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

func (r *Relay) exec(ctx context.Context, f func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	return f(ctx)
}

// sendBatch publishes up to batch unsent rows and returns how many it sent.
func (r *Relay) sendBatch(ctx context.Context, db *pgx.Conn) (int, error) {
	type row struct {
		id, eventType string
		payload, hdr  []byte
	}
	var rows []row
	err := r.exec(ctx, func(ctx context.Context) error {
		rs, err := db.Query(ctx, `SELECT id::text, event_type, payload, headers FROM outbox WHERE sent_at IS NULL ORDER BY id LIMIT $1`, batch)
		if err != nil {
			return err
		}
		rows, err = pgx.CollectRows(rs, func(r pgx.CollectableRow) (x row, err error) {
			err = r.Scan(&x.id, &x.eventType, &x.payload, &x.hdr)
			return
		})
		return err
	})
	if err != nil {
		return 0, err
	}
	for i, x := range rows {
		var h map[string]string
		if err := json.Unmarshal(x.hdr, &h); err != nil {
			return i, fmt.Errorf("outbox row %s has bad headers: %w", x.id, err)
		}
		msg := &nats.Msg{Subject: x.eventType, Data: x.payload, Header: nats.Header{nats.MsgIdHdr: {x.id}}}
		for k, v := range h {
			msg.Header.Set(k, v)
		}
		if err := r.exec(ctx, func(ctx context.Context) error { _, err := r.JS.PublishMsg(ctx, msg); return err }); err != nil {
			return i, fmt.Errorf("publish %s %s: %w", x.eventType, x.id, err)
		}
		if r.afterPublish != nil {
			if err := r.afterPublish(x.id); err != nil {
				return i, err
			}
		}
		if err := r.exec(ctx, func(ctx context.Context) error {
			_, err := db.Exec(ctx, `UPDATE outbox SET sent_at = now() WHERE id = $1::uuid`, x.id)
			return err
		}); err != nil {
			return i, fmt.Errorf("mark %s sent: %w", x.id, err)
		}
	}
	return len(rows), nil
}
