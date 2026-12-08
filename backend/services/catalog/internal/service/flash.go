package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

const maxFlashItems = 50

// FlashRepository is what Catalog needs to show a flash sale's prices. Both calls are idempotent;
// ScheduleFlashSale is all or nothing (model.ErrFlashSaleIDReused, ErrPromotionRestricted,
// ErrSalePriceNotLower, ErrSkuNotFound and ErrScheduleOverlap are its refusals).
type FlashRepository interface {
	ScheduleFlashSale(ctx context.Context, id string, items []model.FlashPrice, start, end time.Time) error
	EndFlashSale(ctx context.Context, id, skuID string) error
}

// ScheduleFlashSale gives each SKU its sale price over [start, end); items are sorted by SKU id for the repository.
func (c *Catalog) ScheduleFlashSale(ctx context.Context, id string, items []model.FlashPrice, start, end time.Time) error {
	if err := checkID("flash sale", id); err != nil {
		return err
	}
	if len(items) == 0 || len(items) > maxFlashItems || !end.After(start) {
		return fmt.Errorf("%w: 1-%d items and a period that ends after it starts", model.ErrInvalidArgument, maxFlashItems)
	}
	items = slices.Clone(items)
	for i := range items {
		if err := checkID("SKU", items[i].SkuID); err != nil {
			return err
		}
		if items[i].Price <= 0 {
			return fmt.Errorf("%w: sale price %d", model.ErrInvalidArgument, items[i].Price)
		}
		items[i].SkuID = strings.ToLower(items[i].SkuID)
	}
	slices.SortFunc(items, func(a, b model.FlashPrice) int { return strings.Compare(a.SkuID, b.SkuID) })
	for i := 1; i < len(items); i++ {
		if items[i].SkuID == items[i-1].SkuID {
			return fmt.Errorf("%w: SKU %s twice", model.ErrInvalidArgument, items[i].SkuID)
		}
	}
	return c.repos.Flash.ScheduleFlashSale(ctx, strings.ToLower(id), items, start, end)
}

// EndFlashSale ends the sale's price now on one SKU, or on all when skuID is empty.
func (c *Catalog) EndFlashSale(ctx context.Context, id, skuID string) error {
	if err := checkID("flash sale", id); err != nil {
		return err
	}
	if skuID != "" {
		if err := checkID("SKU", skuID); err != nil {
			return err
		}
	}
	return c.repos.Flash.EndFlashSale(ctx, strings.ToLower(id), strings.ToLower(skuID))
}
