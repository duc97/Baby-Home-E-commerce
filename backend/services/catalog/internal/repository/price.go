package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
)

// Prices implements service.PriceRepository.
type Prices struct {
	q *sqlcdb.Queries
}

// NewPrices uses db (a pool or a transaction).
func NewPrices(db sqlcdb.DBTX) *Prices {
	return &Prices{q: sqlcdb.New(db)}
}

// GetSkuPricing returns the pricing inputs of the existing SKUs among skuIDs at instant at.
func (r *Prices) GetSkuPricing(ctx context.Context, skuIDs []string, at time.Time) ([]model.SkuPricing, error) {
	rows, err := r.q.GetSkuPricing(ctx, sqlcdb.GetSkuPricingParams{SkuIds: skuIDs, At: at})
	if err != nil {
		return nil, fmt.Errorf("query SKU pricing: %w", err)
	}
	out := make([]model.SkuPricing, len(rows))
	for i, row := range rows {
		p := model.SkuPricing{
			SkuID: row.ID, ProductID: row.ProductID, RegularPrice: row.Price, Active: row.IsActive,
			ProductActive: row.ProductActive, PromotionRestricted: row.PromotionRestricted,
		}
		if row.CompareAtPrice != nil {
			p.CompareAtPrice = *row.CompareAtPrice
		}
		if row.HasSchedule {
			p.Current = &model.ScheduledPrice{
				Price: row.SchedulePrice, Source: model.PriceSource(row.ScheduleSource), SourceRef: row.ScheduleSourceRef,
				EndsAt: row.ScheduleEndsAt.UTC(),
			}
		}
		if row.HasNextSchedule {
			next := row.NextScheduleStartsAt.UTC()
			p.NextStart = &next
		}
		out[i] = p
	}
	return out, nil
}
