package service

import (
	"context"
	"fmt"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
)

// AddWishlist favourites a product that catalog has, active. Catalog is asked before the
// transaction, never inside it; a product already favourited is still checked, so a catalog
// outage also blocks an idempotent re-add (cheap, and keeps the rule in one place).
func (c *Cart) AddWishlist(ctx context.Context, userID, productID string) error {
	productID, err := canonical("product id", productID)
	if err != nil {
		return err
	}
	ok, err := c.catalog.ProductExists(ctx, productID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: product %s", model.ErrNotFound, productID)
	}
	return c.store.AddWishlist(ctx, userID, productID)
}

// RemoveWishlist drops a product from the wishlist.
func (c *Cart) RemoveWishlist(ctx context.Context, userID, productID string) error {
	productID, err := canonical("product id", productID)
	if err != nil {
		return err
	}
	return c.store.RemoveWishlist(ctx, userID, productID)
}

// Wishlist returns the favourite product ids, newest first.
func (c *Cart) Wishlist(ctx context.Context, userID string) ([]string, error) {
	return c.store.Wishlist(ctx, userID)
}
