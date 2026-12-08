// Package service is cart's business logic: the rules a change to a cart must satisfy.
package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
)

// Store is the cart's persistence (repository.Cart).
type Store interface {
	Lines(ctx context.Context, userID string) ([]model.Line, error)
	Apply(ctx context.Context, userID, skuID string, price int64, decide func(lines []model.Line) (int32, error)) error
	Merge(ctx context.Context, userID, guestCartID string, decide func(lines []model.Line) []model.Line) (merged bool, err error)
	AddWishlist(ctx context.Context, userID, productID string) error
	RemoveWishlist(ctx context.Context, userID, productID string) error
	Wishlist(ctx context.Context, userID string) ([]string, error)
}

// Catalog says what the SKUs cost and how many can be bought (catalog.Client).
type Catalog interface {
	Quote(ctx context.Context, skuIDs []string) (map[string]model.Quote, error)
	// ProductExists is true for a product catalog has and shows (active).
	ProductExists(ctx context.Context, productID string) (bool, error)
}

// Cart changes and shows the carts of signed-in shoppers. Catalog is asked before a transaction
// opens, never inside one: a slow catalog must not hold the cart's row lock. Its stock answer is
// advice for the shopper; the hold at checkout is what decides.
type Cart struct {
	store   Store
	catalog Catalog
}

// New returns the service.
func New(store Store, catalog Catalog) *Cart { return &Cart{store: store, catalog: catalog} }

// errRefused rolls a change back when decide refuses it; the refusal itself is in the Change.
var errRefused = errors.New("refused")

// Get returns the user's lines, each with the quote for it.
func (c *Cart) Get(ctx context.Context, userID string) ([]model.CartLine, error) {
	lines, err := c.store.Lines(ctx, userID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(lines))
	for i, l := range lines {
		ids[i] = l.SkuID
	}
	quotes, err := c.catalog.Quote(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]model.CartLine, len(lines))
	for i, l := range lines {
		out[i] = model.CartLine{Line: l, Quote: quotes[l.SkuID]} // not known to catalog: no price, not buyable
	}
	return out, nil
}

// AddItem puts qty more of the SKU in the cart.
func (c *Cart) AddItem(ctx context.Context, userID, skuID string, qty int32, expectedPrice int64) (model.Change, error) {
	return c.put(ctx, userID, skuID, qty, expectedPrice, true)
}

// SetItemQty sets the SKU's quantity to qty.
func (c *Cart) SetItemQty(ctx context.Context, userID, skuID string, qty int32, expectedPrice int64) (model.Change, error) {
	return c.put(ctx, userID, skuID, qty, expectedPrice, false)
}

// RemoveItem removes the SKU's line, whether or not it is there.
func (c *Cart) RemoveItem(ctx context.Context, userID, skuID string) (model.Change, error) {
	skuID, err := canonical("sku id", skuID)
	if err != nil {
		return model.Change{}, err
	}
	if err := c.store.Apply(ctx, userID, skuID, 0, func([]model.Line) (int32, error) { return 0, nil }); err != nil {
		return model.Change{}, err
	}
	return c.after(ctx, userID, model.Change{})
}

// put adds qty to the SKU's line (add) or sets it. The refusals are checked in the order of
// model.Refusal; any of them leaves the cart untouched.
func (c *Cart) put(ctx context.Context, userID, skuID string, qty int32, expectedPrice int64, add bool) (model.Change, error) {
	skuID, err := canonical("sku id", skuID)
	if err != nil {
		return model.Change{}, err
	}
	if qty < 1 || qty > model.MaxQty || expectedPrice < 1 {
		return model.Change{}, fmt.Errorf("%w: quantity must be 1-%d and the expected price above 0", model.ErrInvalidArgument, model.MaxQty)
	}
	quotes, err := c.catalog.Quote(ctx, []string{skuID})
	if err != nil {
		return model.Change{}, err
	}
	quote, ok := quotes[skuID]
	if !ok {
		return model.Change{}, fmt.Errorf("%w: sku %s", model.ErrNotFound, skuID)
	}

	var ch model.Change
	err = c.store.Apply(ctx, userID, skuID, quote.Price, func(lines []model.Line) (int32, error) {
		var have int32
		for _, l := range lines {
			if l.SkuID == skuID {
				have = l.Qty
			}
		}
		want := qty
		if add {
			want += have
		}
		switch {
		case !quote.Buyable:
			ch.Refusal = model.RefusalSkuUnavailable
		case quote.Price != expectedPrice:
			ch.Refusal, ch.Price = model.RefusalPriceChanged, quote.Price
		case have == 0 && len(lines) >= model.MaxLines:
			ch.Refusal = model.RefusalLimitReached
		case want > have && want > quote.Available: // lowering a quantity needs no stock (the price is still checked)
			ch.Refusal, ch.Available = model.RefusalOutOfStock, quote.Available
		default:
			return want, nil
		}
		return 0, errRefused
	})
	if err != nil && !errors.Is(err, errRefused) {
		return model.Change{}, err
	}
	return c.after(ctx, userID, ch)
}

// after fills in the cart as it is now. The change is already committed, so a catalog that fails
// here must not turn it into an error the shopper would retry (and add twice): the stored lines are
// answered unpriced instead.
func (c *Cart) after(ctx context.Context, userID string, ch model.Change) (model.Change, error) {
	lines, err := c.Get(ctx, userID)
	if err != nil {
		stored, serr := c.store.Lines(ctx, userID)
		if serr != nil {
			return ch, serr
		}
		lines = make([]model.CartLine, len(stored))
		for i, l := range stored {
			lines[i] = model.CartLine{Line: l}
		}
	}
	ch.Lines = lines
	return ch, nil
}

// canonical returns the id in the lower-case form catalog answers with.
func canonical(what, id string) (string, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return "", fmt.Errorf("%w: %s %q", model.ErrInvalidArgument, what, id)
	}
	return u.String(), nil
}
