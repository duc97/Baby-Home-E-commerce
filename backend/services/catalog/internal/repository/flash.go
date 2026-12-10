package repository

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
)

// Flash implements service.FlashRepository. It never touches products.version, so a sale ending does
// not make an admin who is editing the product meet VERSION_CONFLICT, and it writes no audit row (order has the actor).
type Flash struct {
	pool  *pgxpool.Pool
	q     *sqlcdb.Queries
	cache slugCache
}

// NewFlash uses the pool; after each commit cache is told which products changed.
func NewFlash(pool *pgxpool.Pool, cache slugCache) *Flash {
	return &Flash{pool: pool, q: sqlcdb.New(pool), cache: cache}
}

// sameEnd says the stored end is the one sent, or an earlier one that has passed: EndFlashSale ended that SKU (its quota
// is gone), and the same request sent again is still the same sale.
func sameEnd(stored, sent time.Time) bool {
	return stored.Equal(sent) || stored.Before(sent) && !stored.After(time.Now())
}

// ScheduleFlashSale is serialised per sale id, so two creates of the same sale never leave a second set of schedules.
func (r *Flash) ScheduleFlashSale(ctx context.Context, id string, items []model.FlashPrice, start, end time.Time) error {
	skuIDs := make([]string, len(items))
	for i, it := range items {
		skuIDs[i] = it.SkuID
	}
	var pids []string
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.LockFlashSale(ctx, id); err != nil {
			return err
		}
		if ended, err := q.HasFlashTombstone(ctx, id); err != nil || ended { // ended before it was scheduled: this id shows no price, ever
			if err == nil {
				err = model.ErrFlashSaleIDReused
			}
			return err
		}
		have, err := q.FlashSchedules(ctx, &id)
		if err != nil {
			return err
		}
		if len(have) > 0 { // a repeat, unless the terms differ
			if len(have) != len(items) {
				return model.ErrFlashSaleIDReused
			}
			for i, h := range have { // both sorted by SKU id
				if h.SkuID != items[i].SkuID || h.Price != items[i].Price || !h.StartsAt.Equal(start.Truncate(time.Microsecond)) || !sameEnd(h.EndsAt, end.Truncate(time.Microsecond)) {
					return model.ErrFlashSaleIDReused
				}
			}
			return errNoChange
		}
		if pids, err = q.LockProductsOfSkus(ctx, skuIDs); err != nil {
			return err
		}
		skus, err := q.FlashSkus(ctx, skuIDs)
		if err != nil {
			return err
		}
		if len(skus) != len(items) {
			return model.ErrSkuNotFound
		}
		for i, s := range skus {
			switch {
			case s.Restricted:
				return model.ErrPromotionRestricted
			case items[i].Price >= s.Price:
				return model.ErrSalePriceNotLower
			}
		}
		ids, prices := make([]string, len(items)), make([]int64, len(items))
		for i, it := range items {
			ids[i], prices[i] = newID(), it.Price
		}
		if err := q.InsertFlashSchedules(ctx, sqlcdb.InsertFlashSchedulesParams{Ids: ids, SkuIds: skuIDs, Prices: prices, StartsAt: start, EndsAt: end, Ref: &id}); err != nil {
			return err
		}
		if err := refreshListings(ctx, q, pids); err != nil {
			return err
		}
		return publishItems(ctx, q, tx, pids)
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	if err != nil {
		return writeError(err)
	}
	r.cache.Invalidate(ctx, pids)
	return nil
}

// EndFlashSale is idempotent: what has ended stays as it is. Ending the whole sale leaves a tombstone, so a
// ScheduleFlashSale that arrives later (or was in flight) creates nothing.
func (r *Flash) EndFlashSale(ctx context.Context, id, skuID string) error {
	var pids []string
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.LockFlashSale(ctx, id); err != nil {
			return err
		}
		if skuID == "" { // the whole sale: remembered even when nothing was scheduled yet
			if err := q.InsertFlashTombstone(ctx, id); err != nil {
				return err
			}
		}
		have, err := q.FlashSchedules(ctx, &id)
		if err != nil {
			return err
		}
		var skuIDs []string
		for _, h := range have {
			if skuID == "" || h.SkuID == skuID {
				skuIDs = append(skuIDs, h.SkuID)
			}
		}
		if len(skuIDs) == 0 {
			return nil
		}
		if pids, err = q.LockProductsOfSkus(ctx, skuIDs); err != nil {
			return err
		}
		var sku *string
		if skuID != "" {
			sku = &skuID
		}
		now := time.Now()
		if err := q.DeleteFlashSchedulesNotStarted(ctx, sqlcdb.DeleteFlashSchedulesNotStartedParams{Ref: &id, At: now, SkuID: sku}); err != nil {
			return err
		}
		if err := q.EndFlashSchedulesRunning(ctx, sqlcdb.EndFlashSchedulesRunningParams{At: now, Ref: &id, SkuID: sku}); err != nil {
			return err
		}
		if err := refreshListings(ctx, q, pids); err != nil {
			return err
		}
		return publishItems(ctx, q, tx, pids)
	})
	if err != nil {
		return writeError(err)
	}
	if len(pids) > 0 {
		r.cache.Invalidate(ctx, pids)
	}
	return nil
}
