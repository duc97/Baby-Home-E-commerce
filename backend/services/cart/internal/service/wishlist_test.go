package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
)

func TestAWishlistTakesOnlyProductsCatalogHas(t *testing.T) {
	svc, store, cat := fixture()
	ctx := context.Background()
	for range 2 { // twice: still one
		if err := svc.AddWishlist(ctx, user, product); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := svc.Wishlist(ctx, user); len(got) != 1 || got[0] != product {
		t.Errorf("wishlist = %v, want one product", got)
	}
	if err := svc.AddWishlist(ctx, user, "00000000-0000-7000-8000-0000000000e2"); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("an unknown product: %v, want ErrNotFound", err)
	}
	if err := svc.AddWishlist(ctx, user, "nope"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a bad id: %v, want ErrInvalidArgument", err)
	}
	cat.err = model.ErrUnavailable
	if err := svc.AddWishlist(ctx, user, product); !errors.Is(err, model.ErrUnavailable) {
		t.Errorf("catalog down: %v, want ErrUnavailable", err)
	}
	cat.err = nil
	if err := svc.RemoveWishlist(ctx, user, "00000000-0000-7000-8000-0000000000E1"); err != nil || len(store.wishlist) != 0 { // another spelling of the same id
		t.Errorf("RemoveWishlist: %v, wishlist %v", err, store.wishlist)
	}
	if err := svc.RemoveWishlist(ctx, user, product); err != nil { // nothing there: not an error
		t.Error(err)
	}
	if err := svc.RemoveWishlist(ctx, user, "nope"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("remove, a bad id: %v", err)
	}
}
