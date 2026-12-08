package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/migrations"
)

// notification asks what to tell the shopper: the order's number, status, language and total, and whose it is, until the
// account is deleted.
func TestAnOrderNoticeHasWhatNotificationNeedsAndNoAccountOnceDeleted(t *testing.T) {
	ctx := context.Background()
	pool, err := postgres.Open(ctx, pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "order", migrations.FS), postgres.Options{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	user, id := uuid.NewString(), uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO orders (id, order_number, user_id, status, payment_method, subtotal, total, locale, anonymized_at)
		VALUES ($1, 'NB-1', $2, 'CONFIRMED', 'COD', 90, 90, 'en', now())`, id, user); err != nil {
		t.Fatal(err)
	}
	r := NewOrder(pool)
	if n, err := r.Notice(ctx, id); err != nil || n != (model.OrderNotice{UserID: user, Number: "NB-1", Status: "CONFIRMED", Locale: "en", TotalVND: 90}) {
		t.Errorf("%+v, %v", n, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE orders SET user_id = NULL WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if n, err := r.Notice(ctx, id); err != nil || n.UserID != "" {
		t.Errorf("a deleted account's order: %+v, %v", n, err)
	}
	if _, err := r.Notice(ctx, uuid.NewString()); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("an unknown order: %v, want NOT_FOUND", err)
	}
}
