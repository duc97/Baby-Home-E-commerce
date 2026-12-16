package service

import (
	"context"
	"fmt"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
)

// Merge adds a guest cart to the user's cart, once per guestCartID (docs/backend-plan.html §5.7):
// the store records the id in the same transaction as the lines, so sending it again (a retry
// after a network error) changes nothing. A line is merged as far as stock allows and the cart has
// room; what could not be is in the notes, and one bad line never fails the merge.
func (c *Cart) Merge(ctx context.Context, userID, guestCartID string, in []model.Line) (model.Merge, error) {
	guestCartID, err := canonical("guest cart id", guestCartID)
	if err != nil {
		return model.Merge{}, err
	}
	guest, bad, err := coalesce(in)
	if err != nil {
		return model.Merge{}, err
	}
	ids := make([]string, len(guest))
	for i, g := range guest {
		ids[i] = g.SkuID
	}
	quotes, err := c.catalog.Quote(ctx, ids)
	if err != nil {
		return model.Merge{}, err
	}

	notes := bad // a stale browser line is a note, not a reason to refuse the whole cart
	merged, err := c.store.Merge(ctx, userID, guestCartID, func(lines []model.Line) []model.Line {
		have := make(map[string]model.Line, len(lines))
		for _, l := range lines {
			have[l.SkuID] = l
		}
		var write []model.Line
		for _, g := range guest {
			q, known := quotes[g.SkuID]
			cur := have[g.SkuID]
			h := cur.Qty
			asked := min(h+g.Qty, model.MaxQty)
			want := min(asked, q.Available)
			switch {
			case !known || !q.Buyable:
				notes = append(notes, model.MergeNote{SkuID: g.SkuID, Outcome: model.MergeUnavailable})
				continue
			case h == 0 && len(have) >= model.MaxLines:
				notes = append(notes, model.MergeNote{SkuID: g.SkuID, Outcome: model.MergeLimitReached})
				continue
			case want <= h && h == 0:
				notes = append(notes, model.MergeNote{SkuID: g.SkuID, Outcome: model.MergeOutOfStock})
				continue
			case want <= h: // stock fell below what the cart already has: keep that, add nothing
				notes = append(notes, model.MergeNote{SkuID: g.SkuID, Outcome: model.MergeCapped})
				continue
			case want < asked:
				notes = append(notes, model.MergeNote{SkuID: g.SkuID, Outcome: model.MergeCapped})
			}
			// The price moved for the browser, or for the units already in the cart: either way the shopper must hear it.
			if g.UnitPriceSeen != q.Price || h > 0 && cur.UnitPriceSeen != q.Price {
				notes = append(notes, model.MergeNote{SkuID: g.SkuID, Outcome: model.MergePriceChanged})
			}
			have[g.SkuID] = model.Line{SkuID: g.SkuID, Qty: want, UnitPriceSeen: q.Price} // counts a new line against the limit, and a repeat of the SKU cannot slip past it
			write = append(write, model.Line{SkuID: g.SkuID, Qty: want, UnitPriceSeen: q.Price})
		}
		return write
	})
	if err != nil {
		return model.Merge{}, err
	}
	if !merged {
		notes = nil // nothing was merged now, so nothing to explain
	}
	ch, err := c.after(ctx, userID, model.Change{})
	return model.Merge{Lines: ch.Lines, AlreadyMerged: !merged, Notes: notes}, err
}

// coalesce checks a guest cart and folds a SKU that appears twice into one line (quantities add up
// to at most 99, the first price seen stays), keeping the order. A line with a bad id, quantity or
// price is left out and reported as unavailable: the browser may hold stale data, and one such line
// must not keep the rest from ever merging. Only a guest cart that is too long is refused.
func coalesce(in []model.Line) (lines []model.Line, bad []model.MergeNote, err error) {
	if len(in) > model.MaxMergeLines {
		return nil, nil, fmt.Errorf("%w: %d lines (max %d)", model.ErrInvalidArgument, len(in), model.MaxMergeLines)
	}
	at := make(map[string]int, len(in))
	for _, l := range in {
		sku, err := canonical("sku id", l.SkuID)
		if err != nil || l.Qty < 1 || l.Qty > model.MaxQty || l.UnitPriceSeen < 1 {
			bad = append(bad, model.MergeNote{SkuID: l.SkuID, Outcome: model.MergeUnavailable})
			continue
		}
		if i, dup := at[sku]; dup {
			lines[i].Qty = min(lines[i].Qty+l.Qty, model.MaxQty)
			continue
		}
		at[sku] = len(lines)
		lines = append(lines, model.Line{SkuID: sku, Qty: l.Qty, UnitPriceSeen: l.UnitPriceSeen})
	}
	return lines, bad, nil
}
