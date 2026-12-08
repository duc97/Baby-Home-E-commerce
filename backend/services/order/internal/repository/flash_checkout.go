package repository

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository/sqlcdb"
)

// FlashTerms returns what the flash sales running now offer this shopper, for the keys that are in one. It takes no lock:
// it lets the checkout refuse early, and Place decides.
func (r *Order) FlashTerms(ctx context.Context, userID string, keys []model.FlashKey) (map[model.FlashKey]model.FlashTerms, error) {
	p := sqlcdb.FlashTermsParams{UserID: userID}
	for _, k := range keys {
		p.SaleIds, p.SkuIds = append(p.SaleIds, k.SaleID), append(p.SkuIds, k.SkuID)
	}
	rows, err := r.q.FlashTerms(ctx, p)
	out := make(map[model.FlashKey]model.FlashTerms, len(rows))
	for _, t := range rows {
		out[model.FlashKey{SaleID: t.FlashSaleID, SkuID: t.SkuID}] = model.FlashTerms{SalePrice: t.SalePrice, Remaining: int64(t.Remaining), PerUserLimit: int64(t.PerUserLimit), Bought: int64(t.Bought)}
	}
	return out, wrap("flash terms", err)
}

// flashLines returns the lines at a flash-sale price in the order every transaction locks them: by sale, then SKU.
func flashLines(lines []model.OrderLine) []model.OrderLine {
	out := slices.DeleteFunc(slices.Clone(lines), func(l model.OrderLine) bool { return l.FlashSaleID == "" })
	slices.SortFunc(out, func(a, b model.OrderLine) int {
		return cmp.Or(strings.Compare(a.FlashSaleID, b.FlashSaleID), strings.Compare(a.SkuID, b.SkuID))
	})
	return out
}

// takeFlash takes the quota and the shopper's allowance for each flash line, inside the placing transaction: one that
// finds none left refuses the whole order, and nothing stays taken. The line that takes the last of the quota ends the
// SKU's sale at catalog.
func takeFlash(ctx context.Context, tx pgx.Tx, q *sqlcdb.Queries, userID string, lines []model.OrderLine) error {
	for _, l := range flashLines(lines) {
		t, err := q.TakeFlashQuota(ctx, sqlcdb.TakeFlashQuotaParams{FlashSaleID: l.FlashSaleID, SkuID: l.SkuID, Price: l.Price, Qty: l.Qty})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.RefusedError{Refusal: model.RefusalPriceChanged, SkuID: l.SkuID}
		} else if err != nil {
			return fmt.Errorf("take flash quota: %w", err)
		}
		n, err := q.TakeFlashPurchase(ctx, sqlcdb.TakeFlashPurchaseParams{FlashSaleID: l.FlashSaleID, SkuID: l.SkuID, UserID: userID, Qty: l.Qty, PerUserLimit: t.PerUserLimit})
		if err != nil {
			return fmt.Errorf("take flash purchase: %w", err)
		}
		if n == 0 {
			return model.RefusedError{Refusal: model.RefusalPurchaseLimit, SkuID: l.SkuID}
		}
		if t.Last {
			if err := flashEnded(ctx, tx, l.FlashSaleID, l.SkuID); err != nil {
				return err
			}
		}
	}
	return nil
}

// reverseFlash gives back the quota and the allowance a cancelled order took. Settle calls it once, under the order's lock
// (an order leaves PENDING_PAYMENT once). The sale price is not reopened if catalog has ended it for lack of quota.
func reverseFlash(ctx context.Context, q *sqlcdb.Queries, o *model.Order) error {
	for _, l := range flashLines(o.Lines) {
		if err := q.ReleaseFlashQuota(ctx, sqlcdb.ReleaseFlashQuotaParams{FlashSaleID: l.FlashSaleID, SkuID: l.SkuID, Qty: l.Qty}); err != nil {
			return fmt.Errorf("release flash quota: %w", err)
		}
		if err := q.ReleaseFlashPurchase(ctx, sqlcdb.ReleaseFlashPurchaseParams{FlashSaleID: l.FlashSaleID, SkuID: l.SkuID, OrderID: o.ID, Qty: l.Qty}); err != nil {
			return fmt.Errorf("release flash purchase: %w", err)
		}
	}
	return nil
}
