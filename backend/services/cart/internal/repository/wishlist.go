package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/cart/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/repository/sqlcdb"
)

// AddWishlist favourites a product; one already there is not an error, and is let in even when the
// list is full. The cart's row lock serializes it with every other change of the user's data, so the
// limit holds under concurrency. A product really added is one cart.wishlist_changed event, written in the same
// transaction; one already there, and one refused, write none.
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
		return wishlistChanged(ctx, tx, userID, productID, eventsv1.WishlistAction_WISHLIST_ACTION_ADDED)
	})
}

// RemoveWishlist drops a product; one that is not there is not an error and writes no event. Under the cart's row lock
// like AddWishlist, so the events of a user come out in the order the list changed.
func (r *Cart) RemoveWishlist(ctx context.Context, userID, productID string) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := q.LockCart(ctx, userID); err != nil {
			return fmt.Errorf("lock cart: %w", err)
		}
		n, err := q.RemoveWishlist(ctx, sqlcdb.RemoveWishlistParams{UserID: userID, ProductID: productID})
		if err != nil {
			return fmt.Errorf("remove wishlist: %w", err)
		}
		if n == 0 {
			return nil
		}
		return wishlistChanged(ctx, tx, userID, productID, eventsv1.WishlistAction_WISHLIST_ACTION_REMOVED)
	})
}

func wishlistChanged(ctx context.Context, tx pgx.Tx, userID, productID string, action eventsv1.WishlistAction) error {
	return outbox.Append(ctx, tx, "wishlist", userID, "cart.wishlist_changed", &eventsv1.WishlistChanged{
		EventId: uuid.Must(uuid.NewV7()).String(), OccurredAt: timestamppb.Now(), UserId: userID, ProductId: productID, Action: action})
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
// consumer owns and commits with the event's processed id (database-design.html §10).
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
	if err := q.DeleteWishlistEvents(ctx, userID); err != nil {
		return fmt.Errorf("delete wishlist events: %w", err)
	}
	return nil
}
