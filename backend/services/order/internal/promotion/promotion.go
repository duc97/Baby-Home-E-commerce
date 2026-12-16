// Package promotion decides what a voucher and the gift rules do to a cart: pure, no I/O, so the checkout and
// its tests agree (docs/database-design.html §5.1, §5.3). Only lines that are not promotion_restricted, gifts or flash-sale lines take a discount.
package promotion

import (
	"cmp"
	"math/bits"
	"slices"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

// Discount returns what the voucher takes off each line (lines that may not be discounted get 0) and the sum, or
// the refusal. The order of the checks: a private voucher is "not found" before its dates can say it exists.
// FREE_SHIPPING takes nothing off the lines and the shipping fee is 0 until shipping exists, so it is not applicable.
func Discount(v model.Voucher, lines []model.OrderLine, now time.Time) ([]int64, int64, model.Refusal) {
	caps := make([]int64, len(lines))
	var base int64
	for i, l := range lines {
		if !l.Restricted && !l.Gift && l.FlashSaleID == "" {
			caps[i] = l.Price * int64(l.Qty)
			base += caps[i]
		}
	}
	var d int64
	switch {
	case !v.Public && !v.Assigned:
		return nil, 0, model.RefusalVoucherNotFound
	case now.Before(v.StartsAt) || !now.Before(v.EndsAt):
		return nil, 0, model.RefusalVoucherExpired
	case base < v.MinOrder: // the minimum counts only what may be discounted: formula or a flash sale cannot unlock a voucher
		return nil, 0, model.RefusalVoucherMinOrder
	case v.Kind == "FIXED":
		d = min(v.Value, base)
	case v.Kind == "PERCENT":
		d = min(base*v.Value/10000, v.MaxDiscount)
	}
	switch {
	case d == 0:
		return nil, 0, model.RefusalVoucherNotApplicable
	case v.UsageLimit > 0 && v.UsedCount >= v.UsageLimit, v.UserUsed >= v.PerUserLimit:
		return nil, 0, model.RefusalVoucherLimitReached
	}
	return Allocate(d, caps), d, model.RefusalNone
}

// Allocate splits d over the lines in proportion to caps (largest remainder): every share is within its cap and the
// shares add up to d, which must not exceed the sum of caps.
func Allocate(d int64, caps []int64) []int64 {
	var base int64
	for _, c := range caps {
		base += c
	}
	out, rest := make([]int64, len(caps)), make([]uint64, len(caps))
	left := d
	for i, c := range caps {
		hi, lo := bits.Mul64(uint64(d), uint64(c)) // #nosec G115 -- non-negative amounts
		q, r := bits.Div64(hi, lo, uint64(base))   // #nosec G115 -- hi < base because d <= base
		out[i], rest[i] = int64(q), r              // #nosec G115 -- q <= c
		left -= out[i]
	}
	idx := make([]int, len(caps))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int { return cmp.Compare(rest[b], rest[a]) })
	for _, i := range idx[:left] {
		out[i]++
	}
	return out
}

// Gifts returns the gifts the rules give for these bought lines, each SKU once. A cart with any restricted line gets
// none (infant formula may not be promoted, Decree 100/2014).
func Gifts(rules []model.GiftRule, lines []model.OrderLine) []model.Line {
	var worth int64
	for _, l := range lines {
		if l.Restricted {
			return nil
		}
		worth += l.Price * int64(l.Qty)
	}
	var out []model.Line
	for _, r := range rules {
		hit := r.MinOrder > 0 && worth >= r.MinOrder || r.TriggerSku != "" && slices.ContainsFunc(lines, func(l model.OrderLine) bool { return l.SkuID == r.TriggerSku })
		if !hit {
			continue
		}
		if i := slices.IndexFunc(out, func(l model.Line) bool { return l.SkuID == r.GiftSku }); i >= 0 {
			out[i].Qty = min(out[i].Qty+r.Qty, model.MaxQty)
		} else {
			out = append(out, model.Line{SkuID: r.GiftSku, Qty: min(r.Qty, model.MaxQty)})
		}
	}
	return out
}
