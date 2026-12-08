package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/repository/sqlcdb"
)

// AddWishlist favourites a product; one already there is not an error, and is let in even when the
// list is full. The cart's row lock serializes it with every other change of the user's data, so the
// limit holds under concurrency.
func (r *Cart) AddWishlist(ctx context.Context, userID, productID string) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := q.LockCart(ctx, userID); err != nil {
			return fmt.Errorf("lock cart: %w", err)
		}
		st, err := q.WishlistState(ctx, sqlcdb.WishlistStateParams{UserID: userID, ProductID: productID})
		if err != nil {
			return fmt.Errorf("wishlist state: %w", err)
		}
		switch {
		case st.Has:
			return nil
		case st.Total >= model.MaxWishlist:
			return model.ErrLimitReached
		}
		if err := q.AddWishlist(ctx, sqlcdb.AddWishlistParams{UserID: userID, ProductID: productID}); err != nil {
			return fmt.Errorf("add wishlist: %w", err)
		}
		return nil
	})
}

// RemoveWishlist drops a product; one that is not there is not an error.
func (r *Cart) RemoveWishlist(ctx context.Context, userID, productID string) error {
	if err := r.q.RemoveWishlist(ctx, sqlcdb.RemoveWishlistParams{UserID: userID, ProductID: productID}); err != nil {
		return fmt.Errorf("remove wishlist: %w", err)
	}
	return nil
}

// Wishlist returns the product ids, newest first.
func (r *Cart) Wishlist(ctx context.Context, userID string) ([]string, error) {
	ids, err := r.q.ListWishlist(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list wishlist: %w", err)
	}
	return ids, nil
}

// DeleteUserData removes everything cart holds about the user inside tx, which the user.deleted
// consumer owns and commits with the event's processed id (database-design.md §10).
func (r *Cart) DeleteUserData(ctx context.Context, tx pgx.Tx, userID string) error {
	q := r.q.WithTx(tx)
	if err := q.DeleteCart(ctx, userID); err != nil {
		return fmt.Errorf("delete cart: %w", err)
	}
	if err := q.DeleteMergedGuestCarts(ctx, userID); err != nil {
		return fmt.Errorf("delete merged guest carts: %w", err)
	}
	if err := q.DeleteWishlist(ctx, userID); err != nil {
		return fmt.Errorf("delete wishlist: %w", err)
	}
	return nil
}
