package promotion

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

var now = time.Now()

func voucher(kind string, value int64) model.Voucher {
	return model.Voucher{Kind: kind, Value: value, MaxDiscount: 1 << 40, StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour), PerUserLimit: 1, Public: true}
}

func line(price int64, qty int32, restricted bool) model.OrderLine {
	return model.OrderLine{Price: price, Qty: qty, Restricted: restricted}
}

func TestDiscount(t *testing.T) {
	toy, milk := line(100, 1, false), line(500, 1, true)
	tests := []struct {
		name  string
		v     func(*model.Voucher)
		lines []model.OrderLine
		want  model.Refusal
		total int64
	}{
		{"fixed over a toy and milk takes off the toy only", func(*model.Voucher) {}, []model.OrderLine{toy, milk}, 0, 100},
		{"fixed over milk only", func(*model.Voucher) {}, []model.OrderLine{milk}, model.RefusalVoucherNotApplicable, 0},
		{"percent is capped", func(v *model.Voucher) { v.Kind, v.Value, v.MaxDiscount = "PERCENT", 5000, 30 }, []model.OrderLine{toy}, 0, 30},
		{"free shipping has nothing to take off yet", func(v *model.Voucher) { v.Kind = "FREE_SHIPPING" }, []model.OrderLine{toy}, model.RefusalVoucherNotApplicable, 0},
		{"minimum does not count milk", func(v *model.Voucher) { v.MinOrder = 200 }, []model.OrderLine{toy, milk}, model.RefusalVoucherMinOrder, 0},
		{"expired", func(v *model.Voucher) { v.EndsAt = now.Add(-time.Minute) }, []model.OrderLine{toy}, model.RefusalVoucherExpired, 0},
		{"private and not given is not found, even when expired", func(v *model.Voucher) { v.Public, v.EndsAt = false, now.Add(-time.Minute) }, []model.OrderLine{toy}, model.RefusalVoucherNotFound, 0},
		{"used up in total", func(v *model.Voucher) { v.UsageLimit, v.UsedCount = 3, 3 }, []model.OrderLine{toy}, model.RefusalVoucherLimitReached, 0},
		{"used up by this shopper", func(v *model.Voucher) { v.UserUsed = 1 }, []model.OrderLine{toy}, model.RefusalVoucherLimitReached, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := voucher("FIXED", 1000)
			tc.v(&v)
			per, total, ref := Discount(v, tc.lines, now)
			if ref != tc.want || total != tc.total {
				t.Fatalf("got refusal %v total %d, want %v %d", ref, total, tc.want, tc.total)
			}
			for i, l := range tc.lines {
				if l.Restricted && per != nil && per[i] != 0 {
					t.Errorf("restricted line %d got %d", i, per[i])
				}
			}
		})
	}
}

// Every share is within its cap and the shares add up, also when d is all of the base: the case where giving the
// remainder to the largest line (instead of the largest remainders) takes a line below zero.
func TestAllocate(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2)) // #nosec G404 -- reproducible test data, not a secret
	for range 2000 {
		caps := make([]int64, 1+r.IntN(8))
		var base int64
		for i := range caps {
			caps[i] = r.Int64N(1_000_000_000)
			base += caps[i]
		}
		if base == 0 {
			continue
		}
		d := 1 + r.Int64N(base)
		if r.IntN(3) == 0 {
			d = base - r.Int64N(min(base, 3))
		}
		var sum int64
		for i, p := range Allocate(d, caps) {
			if p < 0 || p > caps[i] {
				t.Fatalf("d=%d caps=%v: share %d at %d", d, caps, p, i)
			}
			sum += p
		}
		if sum != d {
			t.Fatalf("d=%d caps=%v: shares add up to %d", d, caps, sum)
		}
	}
}

func TestGifts(t *testing.T) {
	rules := []model.GiftRule{{TriggerSku: "a", GiftSku: "g", Qty: 2}, {MinOrder: 100, GiftSku: "g", Qty: 98}, {MinOrder: 1_000_000, GiftSku: "h", Qty: 1}}
	bought := model.OrderLine{SkuID: "a", Price: 100, Qty: 1}
	got := Gifts(rules, []model.OrderLine{bought})
	if len(got) != 1 || got[0].SkuID != "g" || got[0].Qty != model.MaxQty {
		t.Fatalf("both rules give g, capped: %+v", got)
	}
	if got := Gifts(rules, []model.OrderLine{bought, line(1, 1, true)}); got != nil {
		t.Fatalf("a restricted line gets no gift: %+v", got)
	}
}
