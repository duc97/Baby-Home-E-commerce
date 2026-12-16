// Package repository is notification's Postgres access; only it may import the sqlc-generated package.
package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/repository/sqlcdb"
)

// Notifications is the queue of messages (docs/database-design.html §6.3).
type Notifications struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// NewNotifications uses the pool.
func NewNotifications(pool *pgxpool.Pool) *Notifications {
	return &Notifications{pool: pool, q: sqlcdb.New(pool)}
}

// Enqueue queues the message in the consumer's transaction. A repeat of the event is a no-op.
func (r *Notifications) Enqueue(ctx context.Context, tx pgx.Tx, n model.New) error {
	params, err := json.Marshal(n.Params)
	if err != nil {
		return err
	}
	p := sqlcdb.EnqueueNotificationParams{ID: uuid.Must(uuid.NewV7()).String(), EventID: n.EventID, OrderID: n.OrderID,
		TemplateKey: n.Template, Params: params, Status: model.Queued}
	if n.Skip != "" {
		p.Status, p.Code = model.Skipped, &n.Skip
	}
	return r.q.WithTx(tx).EnqueueNotification(ctx, p)
}

// Claim takes the most overdue message for lease; ok is false when none is due.
func (r *Notifications) Claim(ctx context.Context, lease time.Duration) (d model.Due, ok bool, err error) {
	row, err := r.q.ClaimNotification(ctx, int32(lease.Seconds())) // #nosec G115 -- a lease is minutes
	if errors.Is(err, pgx.ErrNoRows) {
		return d, false, nil
	}
	if err != nil {
		return d, false, fmt.Errorf("claim notification: %w", err)
	}
	d = model.Due{ID: row.ID, OrderID: row.OrderID, Template: row.TemplateKey, Attempts: int32(row.Attempts), Claims: row.Claims, CreatedAt: row.CreatedAt}
	return d, true, json.Unmarshal(row.Params, &d.Params)
}

// Finish records what became of d. It is false when another sender took the row after d's lease ended: that one's result stands.
func (r *Notifications) Finish(ctx context.Context, d model.Due, o model.Outcome) (bool, error) {
	p := sqlcdb.FinishNotificationParams{ID: d.ID, Claims: d.Claims, Status: o.Status, DelaySecs: int32(o.Delay.Seconds())} // #nosec G115 -- a delay is at most an hour
	if o.Code != "" {
		p.Code = &o.Code
	}
	if o.ProviderID != "" {
		p.ProviderID = &o.ProviderID
	}
	if o.CountAttempt {
		p.CountAttempt = 1
	}
	n, err := r.q.FinishNotification(ctx, p)
	return n == 1, err
}
