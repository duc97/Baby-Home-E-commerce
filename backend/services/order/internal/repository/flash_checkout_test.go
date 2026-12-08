package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/migrations"
)

// The quota and the shopper's allowance are taken in the placing transaction or not at all.
func TestFlashQuotaAndAllowanceAreTakenWithTheOrderOrNotAtAll(t *testing.T) {
	ctx := context.Background()
	pool, err := postgres.Open(ctx, pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "order", migrations.FS), postgres.Options{MaxConns: 5})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	r := NewOrder(pool)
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
	sale, sku := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO flash_sales (id, name, starts_at, ends_at) VALUES ($1, 'f', now() - interval '1 hour', now() + interval '1 hour')`, sale)
	exec(`INSERT INTO flash_sale_items (flash_sale_id, sku_id, sale_price, quota, per_user_limit) VALUES ($1, $2, 700, 5, 2)`, sale, sku)
	sold := func() int { return count(`SELECT sold FROM flash_sale_items WHERE flash_sale_id = $1`, sale) }
	bought := func(user string) int {
		return count(`SELECT coalesce(sum(qty), 0) FROM flash_sale_purchases WHERE user_id = $1`, user)
	}
	place := func(user string, qty int32, price int64, voucher string) (*model.Order, error) {
		key, id := uuid.NewString(), uuid.NewString()
		if c, err := r.Claim(ctx, user, key, []byte("h"), id); err != nil || c.State != model.Owned {
			t.Fatalf("%+v, %v", c, err)
		}
		o := &model.Order{ID: id, Method: "COD", Subtotal: price * int64(qty), Total: price * int64(qty),
			Lines: []model.OrderLine{{SkuID: sku, ProductID: uuid.NewString(), Name: "n", Code: "c", Price: price, Qty: qty, FlashSaleID: sale}}}
		addr := model.Address{Recipient: "A", Phone: "+84912345678", ProvinceCode: "P", WardCode: "W", Street: "s", Text: "t"}
		return o, r.Place(ctx, model.Placement{UserID: user, Key: key, Order: o, Address: addr, Locale: "vi", VoucherID: voucher})
	}
	refused := func(err error, want model.Refusal) {
		t.Helper()
		if re := (model.RefusedError{}); !errors.As(err, &re) || re.Refusal != want || re.SkuID == "" && want != model.RefusalVoucherLimitReached {
			t.Fatalf("got %v, want refusal %v", err, want)
		}
	}

	u1, u2, u3, u4 := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	_, err = place(u1, 3, 700, "") // the first purchase is over the limit: the INSERT branch refuses it
	refused(err, model.RefusalPurchaseLimit)
	if sold() != 0 || bought(u1) != 0 {
		t.Fatalf("a refused order left sold %d, bought %d", sold(), bought(u1))
	}
	o1, err := place(u1, 2, 700, "")
	if err != nil || sold() != 2 || bought(u1) != 2 {
		t.Fatalf("%v, sold %d, bought %d", err, sold(), bought(u1))
	}
	_, err = place(u1, 1, 700, "") // at the limit: the UPDATE branch refuses it
	refused(err, model.RefusalPurchaseLimit)
	if sold() != 2 {
		t.Fatalf("sold %d after a refused purchase", sold())
	}
	voucher := uuid.NewString()
	exec(`INSERT INTO vouchers (id, code, kind, value, starts_at, ends_at, usage_limit, used_count) VALUES ($1, 'T-FLASH', 'FIXED', 100, now(), now() + interval '1 day', 1, 1)`, voucher)
	_, err = place(u2, 1, 700, voucher) // the quota is taken before the voucher says no: it must roll back
	refused(err, model.RefusalVoucherLimitReached)
	if sold() != 2 || bought(u2) != 0 {
		t.Fatalf("a refused voucher left sold %d, bought %d", sold(), bought(u2))
	}
	_, err = place(u2, 1, 701, "") // not the sale's price
	refused(err, model.RefusalPriceChanged)

	if _, err = place(u2, 2, 700, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = place(u3, 1, 700, ""); err != nil { // the last of the quota
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM outbox WHERE event_type = 'order.flash_sale_ended' AND aggregate_id = $1 AND position(convert_to($2, 'UTF8') in payload) > 0`, sale, sku); sold() != 5 || n != 1 {
		t.Fatalf("sold %d, %d sold-out events", sold(), n)
	}
	_, err = place(u4, 1, 700, "")
	refused(err, model.RefusalPriceChanged)

	// Giving back: the order's quota and its shopper's allowance, in full.
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return reverseFlash(ctx, r.q.WithTx(tx), o1) }); err != nil {
		t.Fatal(err)
	}
	if sold() != 3 || bought(u1) != 0 {
		t.Errorf("after the cancel: sold %d, bought %d", sold(), bought(u1))
	}

	exec(`UPDATE flash_sales SET starts_at = now() - interval '2 hours', ends_at = now() - interval '1 second' WHERE id = $1`, sale)
	_, err = place(u4, 1, 700, "") // quota is left, but the sale is over
	refused(err, model.RefusalPriceChanged)
}
