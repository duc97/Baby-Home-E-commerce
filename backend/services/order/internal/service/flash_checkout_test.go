package service_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository"
)

// flashSale starts a sale of skuA that is running now: 700 against the regular 1000.
func (e *env) flashSale(quota, limit int) string {
	e.t.Helper()
	id := uuid.NewString()
	e.exec(`INSERT INTO flash_sales (id, name, starts_at, ends_at) VALUES ($1, 'f', now() - interval '1 hour', now() + interval '1 hour')`, id)
	e.exec(`INSERT INTO flash_sale_items (flash_sale_id, sku_id, sale_price, quota, per_user_limit) VALUES ($1, $2, 700, $3, $4)`, id, skuA, quota, limit)
	e.cat.sale, e.cat.regular, e.cat.price = id, 1000, 700
	return id
}

// flashOrder sends qty of skuA, expecting the price, as user.
func (e *env) flashOrder(user string, qty int32, price int64, method string) model.Result {
	e.t.Helper()
	in := request(newKey(), qty)
	in.Lines[0].ExpectedPrice, in.Method = price, method
	res, err := e.svc.Create(ctx, user, "token", in)
	if err != nil {
		e.t.Fatalf("create: %v", err)
	}
	return res
}

func (e *env) quotaTaken(sale string) int {
	return e.count(`SELECT sold FROM flash_sale_items WHERE flash_sale_id = $1`, sale)
}

// everyone runs n orders at once, each by a shopper of its own.
func everyone(n int, f func(i int) model.Result) []model.Result {
	var wg sync.WaitGroup
	got := make([]model.Result, n)
	for i := range got {
		wg.Add(1)
		go func() { defer wg.Done(); got[i] = f(i) }()
	}
	wg.Wait()
	return got
}

// flashConsistent is the invariant after every scenario: the quota taken is what the orders that still stand hold, and
// the shoppers' allowances never add up to more than that.
func (e *env) flashConsistent() {
	e.t.Helper()
	if n := e.count(`SELECT count(*) FROM flash_sale_items f WHERE sold <> (SELECT coalesce(sum(i.qty), 0) FROM order_items i JOIN orders o ON o.id = i.order_id
		WHERE i.flash_sale_id = f.flash_sale_id AND i.sku_id = f.sku_id AND o.status <> 'CANCELLED')`); n != 0 {
		e.t.Errorf("%d items whose sold is not the quantity of the orders that stand", n)
	}
	if n := e.count(`SELECT count(*) FROM flash_sale_items f WHERE sold < (SELECT coalesce(sum(p.qty), 0) FROM flash_sale_purchases p WHERE p.flash_sale_id = f.flash_sale_id AND p.sku_id = f.sku_id)`); n != 0 {
		e.t.Errorf("%d items whose shoppers' allowances exceed what was sold", n)
	}
}

func TestFlashCheckout(t *testing.T) {
	e := newEnv(t)
	for name, f := range map[string]func(*testing.T, *env){
		"quota 10, 25 shoppers at once: exactly 10 get the sale price, the rest are told the regular one, and it ends once": soldOut,
		"a shopper who asks for the regular price gets it, and takes no quota":                                              regularPrice,
		"one left, everyone wants two: told the regular price, they end at it and the sale never gets stuck":                chase,
		"per-person limit 2 with 10 parallel orders of one shopper: exactly 2":                                              perShopper,
		"a cancelled order gives its quota and allowance back once, also when the account is gone":                          cancelGivesQuotaBack,
		"a sale that ended does not give its price, and the regular price still buys":                                       saleEnded,
		"a flash line takes no voucher and counts nothing towards its minimum":                                              voucherSkipsFlash,
		"a row lock that is not free in 2 seconds is a rolled-back order and a freed key, not a hung request":               lockWait,
		"a deadlock the database breaks is a rolled-back order and a freed key too, not an internal error":                  deadlockWait,
	} {
		t.Run(name, func(t *testing.T) { s := e.sub(t); f(t, s); s.flashConsistent() })
	}
}

func soldOut(t *testing.T, e *env) {
	sale := e.flashSale(10, 2)
	got := everyone(25, func(int) model.Result { return e.flashOrder(uuid.NewString(), 1, 700, "COD") })
	won := 0
	for _, r := range got {
		switch {
		case r.Order != nil && r.Order.Lines[0].Price == 700 && r.Order.Lines[0].FlashSaleID == sale:
			won++
		case r.Refusal != model.RefusalPriceChanged || r.Price != 1000 || r.SkuID != skuA:
			t.Errorf("answer %+v", r)
		}
	}
	if won != 10 || e.quotaTaken(sale) != 10 {
		t.Errorf("%d orders at the sale price, sold %d", won, e.quotaTaken(sale))
	}
	if n := e.events(sale, "order.flash_sale_ended"); n != 1 {
		t.Errorf("%d sold-out events", n)
	}
}

func regularPrice(t *testing.T, e *env) {
	sale := e.flashSale(10, 2)
	res := e.flashOrder(e.user, 1, 1000, "COD")
	if res.Order == nil || res.Order.Lines[0].Price != 1000 || res.Order.Lines[0].FlashSaleID != "" || e.quotaTaken(sale) != 0 {
		t.Errorf("%+v, sold %d", res, e.quotaTaken(sale))
	}
	if res = e.flashOrder(e.user, 1, 999, "COD"); res.Refusal != model.RefusalPriceChanged || res.Price != 700 {
		t.Errorf("a price that is neither: %+v", res)
	}
}

func chase(t *testing.T, e *env) {
	sale := e.flashSale(1, 5)
	res := e.flashOrder(e.user, 2, 700, "COD")
	if res.Refusal != model.RefusalPriceChanged || res.Price != 1000 {
		t.Fatalf("%+v", res)
	}
	if res = e.flashOrder(e.user, 2, res.Price, "COD"); res.Order == nil || e.quotaTaken(sale) != 0 {
		t.Errorf("%+v, sold %d", res, e.quotaTaken(sale))
	}
}

func perShopper(t *testing.T, e *env) {
	e.flashSale(100, 2)
	got := everyone(10, func(int) model.Result { return e.flashOrder(e.user, 1, 700, "COD") })
	won := 0
	for _, r := range got {
		if r.Order != nil {
			won++
		} else if r.Refusal != model.RefusalPurchaseLimit || r.Price != 1000 || r.SkuID != skuA {
			t.Errorf("answer %+v", r)
		}
	}
	if won != 2 {
		t.Errorf("%d orders, want 2", won)
	}
	if r := e.flashOrder(uuid.NewString(), 3, 700, "COD"); r.Refusal != model.RefusalPurchaseLimit {
		t.Errorf("3 at once with a limit of 2: %+v", r)
	}
}

func cancelGivesQuotaBack(t *testing.T, e *env) {
	sale := e.flashSale(10, 5)
	o := e.flashOrder(e.user, 2, 700, "VNPAY").Order
	other := uuid.NewString()
	gone := e.flashOrder(other, 3, 700, "VNPAY").Order
	if o == nil || gone == nil || e.quotaTaken(sale) != 5 {
		t.Fatalf("%+v, %+v, sold %d", o, gone, e.quotaTaken(sale))
	}
	for range 2 { // the second changes nothing
		if err := e.svc.PaymentFailed(ctx, o.ID); err != nil {
			t.Fatal(err)
		}
	}
	if e.quotaTaken(sale) != 3 || e.count(`SELECT count(*) FROM flash_sale_purchases WHERE user_id = $1`, e.user) != 0 {
		t.Errorf("sold %d after one cancel", e.quotaTaken(sale))
	}
	if err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error { return repository.NewOrder(e.pool).DeleteUserData(ctx, tx, other) }); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM flash_sale_purchases WHERE user_id = $1`, other); n != 0 {
		t.Errorf("%d allowances left after the account was deleted", n)
	}
	if err := e.svc.PaymentFailed(ctx, gone.ID); err != nil || e.quotaTaken(sale) != 0 {
		t.Errorf("%v, sold %d: the quota of an order without an account still comes back", err, e.quotaTaken(sale))
	}
}

func saleEnded(t *testing.T, e *env) {
	sale := e.flashSale(10, 2)
	e.exec(`UPDATE flash_sales SET starts_at = now() - interval '2 hours', ends_at = now() - interval '1 second' WHERE id = $1`, sale)
	if res := e.flashOrder(e.user, 1, 700, "COD"); res.Refusal != model.RefusalPriceChanged || res.Price != 1000 {
		t.Errorf("%+v", res)
	}
	if res := e.flashOrder(e.user, 1, 1000, "COD"); res.Order == nil || res.Order.Lines[0].FlashSaleID != "" {
		t.Errorf("%+v", res)
	}
}

func voucherSkipsFlash(t *testing.T, e *env) {
	e.flashSale(10, 2)
	line := func(sku string, price int64) model.Line { return model.Line{SkuID: sku, Qty: 1, ExpectedPrice: price} }
	code := e.voucher("FIXED", 5000, ", min_order_total", ", 500")
	// Worth 1000, but only the 300 of the towel may be discounted: below the minimum of 500.
	if r := e.withVoucher(e.user, code, "COD", line(skuA, 700), line(skuGift, 300)); r.Refusal != model.RefusalVoucherMinOrder {
		t.Fatalf("%+v", r)
	}
	e.exec(`UPDATE vouchers SET min_order_total = 0 WHERE code = $1`, code)
	r := e.withVoucher(e.user, code, "COD", line(skuA, 700), line(skuGift, 300))
	if r.Order == nil || r.Order.Voucher != 300 || r.Order.Total != 700 {
		t.Fatalf("%+v", r)
	}
	for _, l := range r.Order.Lines {
		if l.SkuID == skuA && l.Voucher != 0 {
			t.Errorf("the flash line took %d of the voucher", l.Voucher)
		}
	}
}

func lockWait(t *testing.T, e *env) {
	sale := e.flashSale(10, 2)
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM flash_sale_items WHERE flash_sale_id = $1 FOR UPDATE`, sale); err != nil {
		t.Fatal(err)
	}
	in := request(newKey(), 1)
	in.Lines[0].ExpectedPrice = 700
	start := time.Now()
	_, err = e.svc.Create(ctx, e.user, "token", in)
	if !errors.Is(err, model.ErrBusy) || time.Since(start) > 10*time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	released := 0
	for _, n := range e.cat.releases {
		released += n
	}
	if keys := e.count(`SELECT count(*) FROM idempotency_keys WHERE user_id = $1`, e.user); released != 1 || keys != 0 || e.orders() != 0 {
		t.Errorf("%d releases, %d keys, %d orders", released, keys, e.orders())
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if res, err := e.svc.Create(ctx, e.user, "token", in); err != nil || res.Order == nil {
		t.Errorf("sent again: %+v, %v", res, err)
	}
}

// deadlockWait makes Place the first waiter of a cycle: it holds the idempotency key and waits for a flash-sale row that
// the test transaction holds, which then asks for the key. deadlock_timeout (1 s) fires before lock_timeout (2 s), and the
// first waiter is the one that detects the cycle and aborts, so Place gets 40P01.
func deadlockWait(t *testing.T, e *env) {
	sale := e.flashSale(10, 2)
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM flash_sale_items WHERE flash_sale_id = $1 FOR UPDATE`, sale); err != nil {
		t.Fatal(err)
	}
	in := request(newKey(), 1)
	in.Lines[0].ExpectedPrice = 700
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 { // Place is waiting for the flash row: only then ask for what it holds
			if e.count(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0 {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		_, _ = tx.Exec(ctx, `SELECT 1 FROM idempotency_keys WHERE user_id = $1 AND key = $2 FOR UPDATE`, e.user, in.Key)
		_ = tx.Rollback(ctx) // it gets the key row once Place is the victim; holding it would block the key's cleanup
	}()
	defer func() { <-done }() // runs before the Rollback above: the goroutine uses tx and e.pool, which must outlive it
	start := time.Now()
	_, err = e.svc.Create(ctx, e.user, "token", in)
	if !errors.Is(err, model.ErrBusy) || time.Since(start) > 10*time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	released := 0
	for _, n := range e.cat.releases {
		released += n
	}
	if keys := e.count(`SELECT count(*) FROM idempotency_keys WHERE user_id = $1`, e.user); released != 1 || keys != 0 || e.orders() != 0 {
		t.Errorf("%d releases, %d keys, %d orders", released, keys, e.orders())
	}
}
