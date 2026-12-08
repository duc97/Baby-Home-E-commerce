package repository_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository"
)

func TestAReviewIsWrittenOnceForAnOrderAndProductAndItsAuthorIsForgottenOnDeletion(t *testing.T) {
	f := newInvFx(t)
	ctx, repo, user, other := context.Background(), repository.NewReviews(f.appPool("")), uuid.NewString(), uuid.NewString()
	rev := func(order string) model.Review {
		return model.Review{OrderID: order, ProductID: f.product, Rating: 4, Body: "tốt", DisplayName: "Ngọc A."}
	}
	order := uuid.NewString()
	for i, want := range []bool{true, false} { // the second try, with another text, writes nothing
		r := rev(order)
		if i == 1 {
			r.Body = "khác"
		}
		if got, err := repo.Insert(ctx, uuid.NewString(), user, r); err != nil || got != want {
			t.Fatalf("insert %d: %v, %v, want %v", i, got, err, want)
		}
	}
	if got, err := repo.Insert(ctx, uuid.NewString(), user, rev(uuid.NewString())); err != nil || !got { // another order, same product
		t.Fatalf("second order: %v, %v", got, err)
	}
	if got, err := repo.Insert(ctx, uuid.NewString(), other, rev(uuid.NewString())); err != nil || !got {
		t.Fatalf("another shopper: %v, %v", got, err)
	}
	if n := f.count(`SELECT count(*) FROM reviews WHERE status = 'PENDING' AND body = 'tốt'`); n != 3 {
		t.Errorf("%d pending reviews, want 3 (the retry changed nothing)", n)
	}
	for range 2 { // a second delivery of user.deleted changes nothing more
		if err := pgx.BeginFunc(ctx, f.appPool(""), func(tx pgx.Tx) error { return repo.DeleteUserData(ctx, tx, user) }); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.count(`SELECT count(*) FROM reviews WHERE user_id IS NULL AND display_name = 'Khách hàng' AND body = 'tốt'`); n != 2 {
		t.Errorf("%d anonymised reviews, want 2 (text kept)", n)
	}
	if n := f.count(`SELECT count(*) FROM reviews WHERE user_id = $1 AND display_name = 'Ngọc A.'`, other); n != 1 {
		t.Errorf("the other shopper's review was touched")
	}
}
