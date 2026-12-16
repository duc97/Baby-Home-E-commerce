// Package repository is cart's Postgres access; only it may import the sqlc-generated package.
package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/repository/sqlcdb"
)

// Cart keeps the carts of signed-in shoppers (database-design.html §4).
type Cart struct {
	pool *pgxpool.Pool // not a DBTX: transactions are begun here
	q    *sqlcdb.Queries
}

// NewCart uses the pool.
func NewCart(pool *pgxpool.Pool) *Cart { return &Cart{pool: pool, q: sqlcdb.New(pool)} }

// Lines returns the user's lines, oldest first.
func (r *Cart) Lines(ctx context.Context, userID string) ([]model.Line, error) {
	return lines(r.q.ListLines(ctx, userID))
}

func lines(rows []sqlcdb.ListLinesRow, err error) ([]model.Line, error) {
	if err != nil {
		return nil, fmt.Errorf("list lines: %w", err)
	}
	out := make([]model.Line, len(rows))
	for i, r := range rows {
		out[i] = model.Line{SkuID: r.SkuID, Qty: r.Qty, UnitPriceSeen: r.UnitPriceSeen}
	}
	return out, nil
}

// Apply changes one line in one transaction that holds the cart's row lock, so two changes to the
// same cart never interleave. decide sees the lines as they are under that lock and returns the
// line's new quantity (0 removes it); an error from decide rolls everything back and is returned as is.
func (r *Cart) Apply(ctx context.Context, userID, skuID string, price int64, decide func(lines []model.Line) (int32, error)) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := q.LockCart(ctx, userID); err != nil {
			return fmt.Errorf("lock cart: %w", err)
		}
		current, err := lines(q.ListLines(ctx, userID))
		if err != nil {
			return err
		}
		qty, err := decide(current)
		if err != nil {
			return err
		}
		if qty == 0 {
			if err := q.DeleteLine(ctx, sqlcdb.DeleteLineParams{UserID: userID, SkuID: skuID}); err != nil {
				return fmt.Errorf("delete line: %w", err)
			}
			return nil
		}
		if err := q.UpsertLine(ctx, sqlcdb.UpsertLineParams{UserID: userID, SkuID: skuID, Qty: qty, UnitPriceSeen: price}); err != nil {
			return fmt.Errorf("upsert line: %w", err)
		}
		return nil
	})
}

// Merge adds a guest cart in one transaction that holds the cart's row lock. The guest cart id is
// recorded first: when it was merged before (by anyone) decide is not called and merged is false.
// Otherwise decide sees the lines as they are and returns the lines to write (a SKU already in the
// cart is replaced by the line returned for it).
func (r *Cart) Merge(ctx context.Context, userID, guestCartID string, decide func(lines []model.Line) []model.Line) (merged bool, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := q.LockCart(ctx, userID); err != nil {
			return fmt.Errorf("lock cart: %w", err)
		}
		n, err := q.MarkMerged(ctx, sqlcdb.MarkMergedParams{GuestCartID: guestCartID, UserID: userID})
		if err != nil {
			return fmt.Errorf("mark merged: %w", err)
		}
		if merged = n == 1; !merged {
			return nil
		}
		current, err := lines(q.ListLines(ctx, userID))
		if err != nil {
			return err
		}
		for _, l := range decide(current) {
			if err := q.UpsertLine(ctx, sqlcdb.UpsertLineParams{UserID: userID, SkuID: l.SkuID, Qty: l.Qty, UnitPriceSeen: l.UnitPriceSeen}); err != nil {
				return fmt.Errorf("upsert line: %w", err)
			}
		}
		return nil
	})
	return merged && err == nil, err
}
