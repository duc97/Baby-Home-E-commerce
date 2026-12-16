package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
)

// decide locks the open request id for an ADMIN other than its requester (model.ErrOwnRequest) and calls apply; a request that
// is not there, is decided or has expired is model.ErrNotFound. It closes the request as status when apply succeeds.
func decide(ctx context.Context, tx pgx.Tx, q *sqlcdb.Queries, actor uuid.UUID, id, status string, apply func(sqlcdb.LockPendingPriceRow) error) error {
	pc, err := q.LockPendingPrice(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !pc.Live {
		return model.ErrNotFound
	}
	if err != nil {
		return err
	}
	if pc.RequestedBy == actor.String() {
		return model.ErrOwnRequest
	}
	if err := apply(pc); err != nil {
		return err
	}
	by := actor.String()
	if err := q.DecidePendingPrice(ctx, sqlcdb.DecidePendingPriceParams{ID: id, Status: status, DecidedBy: &by}); err != nil {
		return err
	}
	return record(ctx, tx, actor, "price."+map[string]string{"EXECUTED": "approve", "REJECTED": "reject"}[status], "pending_price_change", id, nil, map[string]any{"status": status})
}

// ApprovePrice applies request id as an ADMIN other than the requester, in the same transaction that closes it. A product that
// changed since the request (its version) refuses with VERSION_CONFLICT and leaves the request open.
func (r *Admin) ApprovePrice(ctx context.Context, actor uuid.UUID, id string) (model.AdminProduct, error) {
	pid, err := r.q.PeekPendingPrice(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.AdminProduct{}, model.ErrNotFound
	} else if err != nil {
		return model.AdminProduct{}, err
	}
	return r.write(ctx, actor, pid, false, false, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		return decide(ctx, tx, q, actor, id, "EXECUTED", func(pc sqlcdb.LockPendingPriceRow) error {
			// The default guard on purpose, not the tunable: a request is filed for a drop of more than half under the week's high, so
			// it can sit above today's price (old 40, high 100, request 45) and a stricter rise guard would block a decision two ADMINs made.
			return setPrice(ctx, tx, q, actor, pc.ProductID, pc.SkuID, pc.Version, model.PriceChange{Price: pc.Price, CompareAt: pc.CompareAt, Approved: true, MaxRisePct: int64(model.DefaultTunables().MaxPriceRisePct)})
		})
	})
}

// RejectPrice closes request id without applying it, as an ADMIN other than the requester.
func (r *Admin) RejectPrice(ctx context.Context, actor uuid.UUID, id string) error {
	if actor == uuid.Nil {
		return model.ErrUnauthenticated
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		return decide(ctx, tx, r.q.WithTx(tx), actor, id, "REJECTED", func(sqlcdb.LockPendingPriceRow) error { return nil })
	})
}

// PendingPrices lists the requests still open.
func (r *Admin) PendingPrices(ctx context.Context) ([]model.PendingPrice, error) {
	rows, err := r.q.ListPendingPrices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.PendingPrice, len(rows))
	for i, p := range rows {
		out[i] = model.PendingPrice{ID: p.ID, ProductID: p.ProductID, SkuID: p.SkuID, RequestedBy: p.RequestedBy, Price: p.Price, CompareAt: p.CompareAt, RequestedAt: p.RequestedAt, ExpiresAt: p.ExpiresAt}
	}
	return out, nil
}

// VoidPendingBy voids the open price requests that userID filed up to upTo: userID is no longer an ADMIN (user.role_revoked).
func (r *Admin) VoidPendingBy(ctx context.Context, tx pgx.Tx, userID string, upTo time.Time) error {
	n, err := r.q.WithTx(tx).VoidPendingPricesBy(ctx, sqlcdb.VoidPendingPricesByParams{RequestedBy: userID, UpTo: upTo})
	if err != nil || n == 0 {
		return err
	}
	return record(ctx, tx, uuid.MustParse(userID), "price.void", "user", userID, nil, map[string]any{"voided": n})
}
