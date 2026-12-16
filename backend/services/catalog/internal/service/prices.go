package service

import (
	"context"
	"fmt"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// PriceRepository is what Catalog needs to price SKUs.
type PriceRepository interface {
	// GetSkuPricing returns the pricing inputs of the existing SKUs among skuIDs at instant at.
	GetSkuPricing(ctx context.Context, skuIDs []string, at time.Time) ([]model.SkuPricing, error)
}

// GetPrices returns the price to charge now for each existing SKU — the one place prices
// are computed (docs/backend-plan.html §5.5, database-design.html §2.3): the price schedule in
// effect if there is one, otherwise the SKU's regular price. cart calls it at add-to-cart,
// order at checkout; both compare it with what the client saw (PRICE_CHANGED).
// Two checks stay with the caller: a FLASH_SALE price holds only while order's quota for
// SourceRef lasts (B6.7: sold out → regular price), and Active must be true to sell.
func (c *Catalog) GetPrices(ctx context.Context, skuIDs []string) ([]model.SkuPrice, error) {
	ids, err := checkBatch("SKU", skuIDs)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	at := c.now()
	inputs, err := c.repos.Prices.GetSkuPricing(ctx, ids, at)
	if err != nil {
		return nil, fmt.Errorf("price %d SKUs: %w", len(ids), err)
	}
	prices := make([]model.SkuPrice, len(inputs))
	for i, in := range inputs {
		prices[i] = price(in)
	}
	return prices, nil
}

func price(in model.SkuPricing) model.SkuPrice {
	p := model.SkuPrice{
		SkuID:               in.SkuID,
		ProductID:           in.ProductID,
		Price:               in.RegularPrice,
		RegularPrice:        in.RegularPrice,
		CompareAtPrice:      in.CompareAtPrice,
		Source:              model.PriceRegular,
		Active:              in.Active && in.ProductActive,
		PromotionRestricted: in.PromotionRestricted,
	}
	// Restricted products (formula under 24 months, backend-plan.html §13) are never discounted.
	// The admin API refuses such schedules (B4.7); this is the backstop if one exists anyway.
	if in.PromotionRestricted {
		return p
	}
	switch {
	case in.Current != nil:
		p.Price, p.Source, p.SourceRef, p.ValidUntil = in.Current.Price, in.Current.Source, in.Current.SourceRef, in.Current.EndsAt
	case in.NextStart != nil:
		p.ValidUntil = *in.NextStart
	}
	return p
}
