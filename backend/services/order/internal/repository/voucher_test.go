package repository

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/migrations"
)

func TestVoucherUseIsGivenBackOnceAndLinesMustAddUp(t *testing.T) {
	ctx := context.Background()
	pool, err := postgres.Open(ctx, pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "order", migrations.FS), postgres.Options{MaxConns: 5})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	r := NewOrder(pool)
	user, voucher := uuid.NewString(), uuid.NewString()
	count := func(sql string, args ...any) (n int) {
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	exec := func(sql string, args ...any) {
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	key, orderID := uuid.NewString(), uuid.NewString()
	claim, err := r.Claim(ctx, user, key, []byte("h"), orderID)
	if err != nil || claim.State != model.Owned {
		t.Fatalf("%+v, %v", claim, err)
	}
	exec(`INSERT INTO vouchers (id, code, kind, value, starts_at, ends_at, used_count) VALUES ($1, 'T-ONCE', 'FIXED', 100, now(), now() + interval '1 day', 2)`, voucher)
	exec(`UPDATE vouchers SET per_user_limit = 5 WHERE id = $1`, voucher)
	exec(`INSERT INTO voucher_user_usage (voucher_id, user_id, used) VALUES ($1, $2, 2)`, voucher, user)
	line := model.OrderLine{SkuID: uuid.NewString(), ProductID: uuid.NewString(), Name: "n", Code: "c", Price: 1000, Qty: 1, Voucher: 100}
	order := &model.Order{ID: orderID, Method: "COD", Subtotal: 1000, Voucher: 100, Total: 900, Lines: []model.OrderLine{line}}
	p := model.Placement{UserID: user, Key: key, Order: order, Address: model.Address{Recipient: "A", Phone: "+84912345678", ProvinceCode: "P", WardCode: "W", Street: "s", Text: "t"}, Locale: "vi", VoucherID: voucher}

	order.Voucher, order.Total = 200, 800 // the order says 200, its lines say 100
	if err := r.Place(ctx, p); err == nil || count(`SELECT count(*) FROM orders WHERE id = $1`, orderID) != 0 {
		t.Fatalf("lines that do not add up were placed: %v", err)
	}
	order.Voucher, order.Total = 100, 900
	if err := r.Place(ctx, p); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return reverseVoucher(ctx, r.q.WithTx(tx), orderID) }); err != nil {
			t.Fatal(err)
		}
	}
	if n, u := count(`SELECT used_count FROM vouchers WHERE id = $1`, voucher), count(`SELECT used FROM voucher_user_usage WHERE voucher_id = $1`, voucher); n != 2 || u != 2 {
		t.Errorf("after place (+1) and two reversals (-1 once): used_count %d, used %d, want 2 and 2", n, u)
	}
}
