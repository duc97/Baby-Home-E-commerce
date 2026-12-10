package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
)

// Advisory lock keys (pg_try_advisory_xact_lock, per database): one per job, held for the
// job's transaction, so N instances run each job once a tick. Nothing else in catalog's
// database takes advisory locks except the migrator's session lock (goose), which uses its
// own key — keep these distinct from it and from each other.
const (
	lockListingPrices int64 = 2026102001
	lockProductStats  int64 = 2026102002
)

// Listing implements service.ListingRepository.
type Listing struct {
	pool       *pgxpool.Pool
	q          *sqlcdb.Queries
	invalidate func(ctx context.Context, productIDs []string) // CachedProducts.Invalidate
}

// NewListing uses the pool; invalidate is called with the products whose price changed, after commit.
func NewListing(pool *pgxpool.Pool, invalidate func(context.Context, []string)) *Listing {
	return &Listing{pool: pool, q: sqlcdb.New(pool), invalidate: invalidate}
}

// locked runs fn in a transaction that holds the advisory lock; without it, nothing runs.
func (r *Listing) locked(ctx context.Context, key int64, fn func(q *sqlcdb.Queries) (model.JobRun, error)) (model.JobRun, error) {
	run := model.JobRun{Skipped: true}
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		got, err := q.TryAdvisoryXactLock(ctx, key)
		if err != nil || !got {
			return err
		}
		run, err = fn(q)
		return err
	})
	if err != nil {
		return model.JobRun{}, err
	}
	return run, nil
}

// RefreshListingPrices implements service.ListingRepository.
func (r *Listing) RefreshListingPrices(ctx context.Context, at time.Time) (model.JobRun, error) {
	var changed []string
	run, err := r.locked(ctx, lockListingPrices, func(q *sqlcdb.Queries) (model.JobRun, error) {
		var err error
		if changed, err = q.RefreshListingPrices(ctx, sqlcdb.RefreshListingPricesParams{At: at}); err != nil {
			return model.JobRun{}, fmt.Errorf("refresh listing prices: %w", err)
		}
		n, err := q.CountUnpricedActiveProducts(ctx)
		if err != nil {
			return model.JobRun{}, fmt.Errorf("count unpriced products: %w", err)
		}
		return model.JobRun{Rows: len(changed), Unpriced: int(n)}, nil
	})
	if err == nil { // committed: a page cached from here on reads the new price
		r.invalidate(ctx, changed)
		err = r.publish(ctx, changed) // a failure here is caught up by the daily pass
	}
	return run, err
}

// RefreshProductStats implements service.ListingRepository.
func (r *Listing) RefreshProductStats(ctx context.Context, at time.Time) (model.JobRun, error) {
	return r.locked(ctx, lockProductStats, func(q *sqlcdb.Queries) (model.JobRun, error) {
		n, err := q.RefreshProductStats(ctx, at)
		if err != nil {
			return model.JobRun{}, fmt.Errorf("refresh product stats: %w", err)
		}
		return model.JobRun{Rows: int(n)}, nil
	})
}
