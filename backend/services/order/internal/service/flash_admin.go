package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

const (
	maxFlashItems   = 50
	maxFlashQuota   = 100_000
	maxFlashPerUser = 10
	minSalePrice    = 1000 // a typo guard (199 for 199,000); that it is below the regular price is catalog's check
	maxFlashPeriod  = 7 * 24 * time.Hour
)

// CreateFlashSale creates the sale (order's terms and quota) and has catalog show its prices. Sending the same name and
// items again finishes what an earlier try left undone: the period is not compared, an end moves it. A sale catalog
// refuses is deleted again, so only a transient failure leaves it behind, harmless until it has a price to apply.
func (a *PromotionAdmin) CreateFlashSale(ctx context.Context, actor uuid.UUID, s model.FlashSale) (model.FlashSale, error) {
	s.Name, s.StartsAt, s.EndsAt = strings.TrimSpace(s.Name), s.StartsAt.UTC().Truncate(time.Microsecond), s.EndsAt.UTC().Truncate(time.Microsecond)
	s.Items = slices.Clone(s.Items)
	slices.SortFunc(s.Items, func(x, y model.FlashItem) int { return strings.Compare(x.SkuID, y.SkuID) })
	if err := checkFlashSale(s); err != nil {
		return s, err
	}
	stored, err := a.store.FlashSale(ctx, s.ID)
	created := false
	if errors.Is(err, model.ErrNotFound) {
		if s.StartsAt.Before(a.now().Add(-startSlack)) { // only for a new sale: a retry may come after the start
			return s, invalid("start in the past")
		}
		if created, err = a.store.CreateFlashSale(ctx, actor, s); err == nil {
			stored, err = a.store.FlashSale(ctx, s.ID)
		}
	}
	if err != nil {
		return s, err
	}
	if !created && !sameSale(stored, s) { // a repeat, or another create of this id that won
		return s, model.ErrFlashSaleIDReused
	}
	if stored.Ended { // nothing to show: catalog follows the end event, and a tombstone would refuse the call
		return stored, nil
	}
	if err := a.skus.ScheduleFlashSale(ctx, stored.ID, stored.Items, stored.StartsAt, stored.EndsAt); err != nil {
		for _, r := range []*model.Reason{model.ErrRestrictedSku, model.ErrSalePriceNotLower, model.ErrSkuNotFound, model.ErrScheduleOverlap} {
			if errors.Is(err, r) { // catalog holds no schedule of this sale: nothing to undo there
				if derr := a.store.DiscardFlashSale(ctx, actor, stored.ID, r.Code); derr != nil {
					return stored, derr
				}
			}
		}
		return stored, err
	}
	return stored, nil
}

func checkFlashSale(s model.FlashSale) error {
	if !canonical(s.ID) || utf8.RuneCountInString(s.Name) < 1 || utf8.RuneCountInString(s.Name) > 200 {
		return invalid("flash sale id or name")
	}
	if len(s.Items) < 1 || len(s.Items) > maxFlashItems {
		return invalid("1-50 items")
	}
	for i, it := range s.Items {
		switch {
		case !canonical(it.SkuID), i > 0 && it.SkuID == s.Items[i-1].SkuID:
			return invalid("item SKU")
		case it.SalePrice < minSalePrice, it.Quota < 1 || it.Quota > maxFlashQuota, it.PerUserLimit < 1 || it.PerUserLimit > maxFlashPerUser:
			return invalid("item sale price, quota or per-user limit")
		}
	}
	if !s.EndsAt.After(s.StartsAt) || s.EndsAt.Sub(s.StartsAt) > maxFlashPeriod {
		return invalid("period")
	}
	return nil
}

// sameSale is true when stored has the name and items that were sent (Sold aside).
func sameSale(stored, sent model.FlashSale) bool {
	return stored.Name == sent.Name && slices.EqualFunc(stored.Items, sent.Items, func(a, b model.FlashItem) bool {
		return a.SkuID == b.SkuID && a.SalePrice == b.SalePrice && a.Quota == b.Quota && a.PerUserLimit == b.PerUserLimit
	})
}

// EndFlashSale ends the sale now; catalog follows through the outbox. Ending an ended one answers it as it is.
func (a *PromotionAdmin) EndFlashSale(ctx context.Context, actor uuid.UUID, id string) (model.FlashSale, error) {
	if !canonical(id) {
		return model.FlashSale{}, invalid("id")
	}
	if _, err := a.store.EndFlashSale(ctx, actor, id); err != nil { // 0 rows when it ended or is not there: FlashSale says which
		return model.FlashSale{}, err
	}
	return a.store.FlashSale(ctx, id)
}

// FlashSale returns one sale with its items and what has been sold.
func (a *PromotionAdmin) FlashSale(ctx context.Context, id string) (model.FlashSale, error) {
	if !canonical(id) {
		return model.FlashSale{}, invalid("id")
	}
	return a.store.FlashSale(ctx, id)
}

// FlashSales lists the latest 100 sales, without their items.
// shortcut: no paging, a shop runs few flash sales; add a keyset (as ListVouchers has) past 100.
func (a *PromotionAdmin) FlashSales(ctx context.Context) ([]model.FlashSale, error) {
	return a.store.FlashSales(ctx)
}
