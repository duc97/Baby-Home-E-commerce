package service_test

import (
	"errors"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository"
)

// voucher inserts a FIXED or FREE_SHIPPING voucher (valid for an hour) and returns its code; `extra` are more
// columns, `vals` their values.
func (e *env) voucher(kind string, value int64, extra, vals string) string {
	e.t.Helper()
	code := "T-" + strings.ToUpper(e.user[:8])
	e.exec(`INSERT INTO vouchers (id, code, kind, value, starts_at, ends_at`+extra+`) VALUES (gen_random_uuid(), $1, $2, $3, now() - interval '1 hour', now() + interval '1 hour'`+vals+`)`, code, kind, value)
	return code
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(ctx, sql, args...); err != nil {
		e.t.Fatal(err)
	}
}

// withVoucher places an order of qty of skuA (1000 each) as user, under a new key, with the voucher.
func (e *env) withVoucher(user, code, method string, lines ...model.Line) model.Result {
	e.t.Helper()
	in := request(newKey(), 1)
	in.VoucherCode, in.Method = code, method
	if len(lines) > 0 {
		in.Lines = lines
	}
	res, err := e.svc.Create(ctx, user, "token", in)
	if err != nil {
		e.t.Fatalf("create: %v", err)
	}
	return res
}

// consistent is the invariant of the counters after every scenario: what the vouchers say they gave out is what
// the redemptions that still stand say, in total and per shopper, and the lines add up to the order.
func (e *env) consistent() {
	e.t.Helper()
	if n := e.count(`SELECT count(*) FROM vouchers v WHERE used_count <> (SELECT count(*) FROM voucher_redemptions r WHERE r.voucher_id = v.id AND r.status = 'APPLIED')`); n != 0 {
		e.t.Errorf("%d vouchers whose used_count is not their APPLIED redemptions", n)
	}
	if n := e.count(`SELECT count(*) FROM voucher_user_usage u WHERE used <> (SELECT count(*) FROM voucher_redemptions r WHERE r.voucher_id = u.voucher_id AND r.user_id = u.user_id AND r.status = 'APPLIED')`); n != 0 {
		e.t.Errorf("%d shoppers whose use count is not their APPLIED redemptions", n)
	}
	if n := e.count(`SELECT count(*) FROM orders o WHERE voucher_discount <> (SELECT coalesce(sum(line_voucher_discount), 0) FROM order_items i WHERE i.order_id = o.id)`); n != 0 {
		e.t.Errorf("%d orders whose lines do not add up to their voucher discount", n)
	}
	e.sold()
}

func TestVouchers(t *testing.T) {
	e := newEnv(t)
	for name, f := range map[string]func(*testing.T, *env){
		"two checkouts at once with a one-use voucher: one is discounted, the other is refused and releases": oneUsePerShopper,
		"a voucher with one use left goes to one of two shoppers":                                            lastUse,
		"milk takes no discount; a toy next to it takes all of it":                                           milkTakesNone,
		"a voucher that pays everything makes a ZERO_TOTAL order, confirmed at once":                         zeroTotal,
		"the refusals, and a private voucher is not found before it is expired":                              voucherRefusals,
		"the same request again uses the voucher once; another code under the key is refused":                sameKeyAgain,
		"cancelling gives the use back once":                                                                 cancelGivesBack,
		"a voucher that ends while a checkout waits for its row is refused, not used":                        endedWhileWaiting,
		"deleting the account leaves no trace of the voucher, and a later cancel still gives the use back":   deletedAccount,
		"a gift is added, left out when out of stock, and not given with milk":                               gifts,
		"a ZERO_TOTAL order that never finished is cancelled by the expiry job, and the use comes back":      zeroTotalExpires,
		"a full 100-line cart still gets its gift: the gifts are quoted apart":                               fullCartGift,
		"a takeover after the gift rule ended still places one order":                                        giftsChangeOnTakeover,
	} {
		t.Run(name, func(t *testing.T) { s := e.sub(t); f(t, s); s.consistent() })
	}
}

func oneUsePerShopper(t *testing.T, e *env) {
	code := e.voucher("FIXED", 100, "", "")
	var wg sync.WaitGroup
	got := make([]model.Result, 2)
	for i := range got {
		wg.Add(1)
		go func() { defer wg.Done(); got[i] = e.withVoucher(e.user, code, "COD") }()
	}
	wg.Wait()
	won := 0
	for _, r := range got {
		if r.Order != nil {
			won++
			if r.Order.Voucher != 100 || r.Order.Total != 900 {
				t.Errorf("order %+v", r.Order)
			}
		} else if r.Refusal != model.RefusalVoucherLimitReached {
			t.Errorf("refusal %v", r.Refusal)
		}
	}
	if won != 1 {
		t.Fatalf("%d discounted orders, want 1", won)
	}
	// The loser is refused before it holds stock (the winner had committed) or after (the counter said no): what it held
	// is released either way, and its key is free again.
	released := 0
	for _, n := range e.cat.releases {
		released += n
	}
	if keys := e.count(`SELECT count(*) FROM idempotency_keys WHERE user_id = $1`, e.user); released != len(e.cat.reserves)-1 || keys != 1 {
		t.Errorf("%d reserves, %d releases, %d keys left", len(e.cat.reserves), released, keys)
	}
}

func lastUse(t *testing.T, e *env) {
	code := e.voucher("FIXED", 100, ", usage_limit", ", 1")
	var wg sync.WaitGroup
	got := make([]model.Result, 2)
	for i, user := range []string{e.user, "00000000-0000-4000-8000-000000000001"} {
		wg.Add(1)
		go func() { defer wg.Done(); got[i] = e.withVoucher(user, code, "COD") }()
	}
	wg.Wait()
	if (got[0].Order == nil) == (got[1].Order == nil) {
		t.Fatalf("exactly one wins: %+v / %+v", got[0], got[1])
	}
	for _, r := range got {
		if r.Order == nil && r.Refusal != model.RefusalVoucherLimitReached {
			t.Errorf("the loser is told %v", r.Refusal)
		}
	}
}

func milkTakesNone(t *testing.T, e *env) {
	code := e.voucher("FIXED", 5000, "", "")
	milk := model.Line{SkuID: skuMilk, Qty: 1, ExpectedPrice: 2000}
	toy := model.Line{SkuID: skuA, Qty: 1, ExpectedPrice: 1000}
	if res := e.withVoucher(e.user, code, "COD", milk); res.Refusal != model.RefusalVoucherNotApplicable || len(e.cat.reserves) != 0 {
		t.Errorf("only milk: %+v, %d reserves", res, len(e.cat.reserves))
	}
	res := e.withVoucher(e.user, code, "COD", milk, toy)
	if res.Order == nil || res.Order.Voucher != 1000 || res.Order.Total != 2000 {
		t.Fatalf("milk and a toy: %+v", res)
	}
	if n := e.count(`SELECT count(*) FROM order_items WHERE order_id = $1 AND promotion_restricted AND line_voucher_discount > 0`, res.Order.ID); n != 0 {
		t.Errorf("milk took a discount")
	}
	// The database refuses what the service would never write.
	if _, err := e.pool.Exec(ctx, `UPDATE order_items SET line_voucher_discount = 1, line_total = line_total - 1 WHERE order_id = $1 AND promotion_restricted`, res.Order.ID); err == nil {
		t.Error("the database let milk take a discount")
	}
}

func zeroTotal(t *testing.T, e *env) {
	code := e.voucher("FIXED", 1000, "", "")
	res := e.withVoucher(e.user, code, "VNPAY")
	o := res.Order
	if o == nil || o.Method != "ZERO_TOTAL" || o.Total != 0 || o.Status != model.Confirmed {
		t.Fatalf("%+v, %+v", res, o)
	}
	if e.pay.creates[o.ID] != 0 || e.cat.commits[o.ID] != 1 || res.RedirectURL != "" {
		t.Errorf("payments %d, commits %d, url %q", e.pay.creates[o.ID], e.cat.commits[o.ID], res.RedirectURL)
	}
}

func voucherRefusals(t *testing.T, e *env) {
	for name, tc := range map[string]struct {
		kind, extra, vals string
		want              model.Refusal
	}{
		"private":       {"FIXED", ", is_public", ", false", model.RefusalVoucherNotFound},
		"minimum":       {"FIXED", ", min_order_total", ", 5000", model.RefusalVoucherMinOrder},
		"free shipping": {"FREE_SHIPPING", "", "", model.RefusalVoucherNotApplicable},
		"expired":       {"FIXED", "", "", model.RefusalVoucherExpired},
	} {
		code := e.voucher(tc.kind, 100, tc.extra, tc.vals)
		if name == "expired" || name == "private" { // a private voucher that is also expired is still "not found"
			e.exec(`UPDATE vouchers SET ends_at = now() - interval '1 minute', starts_at = now() - interval '2 minutes' WHERE code = $1`, code)
		}
		if res := e.withVoucher(e.user, code, "COD"); res.Refusal != tc.want {
			t.Errorf("%s: %v, want %v", name, res.Refusal, tc.want)
		}
		e.exec(`DELETE FROM vouchers WHERE code = $1`, code)
	}
	if res := e.withVoucher(e.user, "NOSUCH", "COD"); res.Refusal != model.RefusalVoucherNotFound {
		t.Errorf("no such voucher: %v", res.Refusal)
	}
	in := request(newKey(), 1)
	in.VoucherCode = "save10"
	if _, err := e.svc.Create(ctx, e.user, "token", in); err == nil {
		t.Error("a code in lower case reached the saga")
	}
}

func sameKeyAgain(t *testing.T, e *env) {
	code := e.voucher("FIXED", 100, "", "")
	in := request(newKey(), 1)
	in.VoucherCode = code
	first, _ := e.svc.Create(ctx, e.user, "token", in)
	again, err := e.svc.Create(ctx, e.user, "token", in)
	if err != nil || first.Order == nil || again.Order == nil || again.Order.ID != first.Order.ID {
		t.Fatalf("%+v / %+v, %v", first, again, err)
	}
	in.VoucherCode = "OTHER-CODE"
	if res, _ := e.svc.Create(ctx, e.user, "token", in); res.Refusal != model.RefusalKeyReused {
		t.Errorf("another code under the same key: %v", res.Refusal)
	}
}

func cancelGivesBack(t *testing.T, e *env) {
	code := e.voucher("FIXED", 100, "", "")
	o := e.withVoucher(e.user, code, "VNPAY").Order
	for range 2 {
		if err := e.svc.PaymentFailed(ctx, o.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.count(`SELECT used_count FROM vouchers WHERE code = $1`, code); n != 0 {
		t.Errorf("used_count %d", n)
	}
	if res := e.withVoucher(e.user, code, "COD"); res.Order == nil { // the shopper has the use again
		t.Errorf("the use did not come back: %+v", res)
	}
}

func deletedAccount(t *testing.T, e *env) {
	code := e.voucher("FIXED", 100, "", "")
	e.exec(`INSERT INTO voucher_assignments (voucher_id, user_id) SELECT id, $2 FROM vouchers WHERE code = $1`, code, e.user)
	o := e.withVoucher(e.user, code, "VNPAY").Order
	if err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error { return repository.NewOrder(e.pool).DeleteUserData(ctx, tx, e.user) }); err != nil {
		t.Fatal(err)
	}
	if hits, err := pgtest.Leftovers(ctx, e.pool, e.user); err != nil || len(hits) != 0 {
		t.Errorf("still there: %v, %v", hits, err)
	}
	if err := e.svc.PaymentFailed(ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT used_count FROM vouchers WHERE code = $1`, code); n != 0 {
		t.Errorf("used_count %d: the use did not come back", n)
	}
	if n := e.count(`SELECT count(*) FROM voucher_user_usage WHERE user_id = $1`, e.user); n != 0 {
		t.Errorf("the deleted shopper's use count came back")
	}
}

// A paid-nothing order whose saga died after it was written is cancelled by the expiry job, which gives the use back.
func zeroTotalExpires(t *testing.T, e *env) {
	code := e.voucher("FIXED", 1000, "", "")
	e.pay.createErr = errors.New("down") // not asked for ZERO_TOTAL: it must not matter
	o := e.withVoucher(e.user, code, "COD").Order
	e.exec(`UPDATE orders SET status = 'PENDING_PAYMENT', confirmed_at = NULL WHERE id = $1`, o.ID) // as if the saga died before step 4
	e.age(o.ID, 16*time.Minute)
	if err := e.svc.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	if e.status(o.ID) != "CANCELLED" || e.count(`SELECT used_count FROM vouchers WHERE code = $1`, code) != 0 {
		t.Errorf("%s, used_count %d", e.status(o.ID), e.count(`SELECT used_count FROM vouchers WHERE code = $1`, code))
	}
}

// The first try dies in Reserve; the gift rule ends before the takeover, which still places exactly one order. (The
// fake does not model catalog refusing a Reserve whose lines differ: that case is a documented residual risk.)
func giftsChangeOnTakeover(t *testing.T, e *env) {
	e.exec(`INSERT INTO gift_rules (id, name, trigger_sku_id, gift_sku_id, gift_qty, starts_at, ends_at) VALUES (gen_random_uuid(), $3, $1, $2, 1, now() - interval '1 hour', now() + interval '1 hour')`, skuA, skuGift, e.user)
	t.Cleanup(func() { e.exec(`DELETE FROM gift_rules WHERE name = $1`, e.user) })
	in := request(newKey(), 1)
	e.cat.onReserve = func(string) error { runtime.Goexit(); return nil } // the first try dies inside Reserve
	done := make(chan struct{})
	go func() { defer close(done); _, _ = e.svc.Create(ctx, e.user, "token", in) }()
	<-done
	e.cat.onReserve = nil
	e.expire(in.Key)
	e.exec(`DELETE FROM gift_rules WHERE name = $1`, e.user) // the rule ended meanwhile
	res, err := e.svc.Create(ctx, e.user, "token", in)
	if err != nil || res.Order == nil || e.orders() != 1 {
		t.Fatalf("%+v, %v, %d orders", res, err, e.orders())
	}
}

func gifts(t *testing.T, e *env) {
	e.exec(`INSERT INTO gift_rules (id, name, trigger_sku_id, gift_sku_id, gift_qty, starts_at, ends_at) VALUES (gen_random_uuid(), $3, $1, $2, 1, now() - interval '1 hour', now() + interval '1 hour')`, skuA, skuGift, e.user)
	t.Cleanup(func() { e.exec(`DELETE FROM gift_rules WHERE name = $1`, e.user) })
	toy := model.Line{SkuID: skuA, Qty: 1, ExpectedPrice: 1000}
	giftLines := func(o *model.Order) (n int) {
		for _, l := range o.Lines {
			if l.Gift && l.SkuID == skuGift && l.Price == 0 {
				n++
			}
		}
		return n
	}
	o := e.withVoucher(e.user, "", "COD", toy).Order
	if o == nil || giftLines(o) != 1 || o.Total != 1000 || len(e.cat.lines[o.ID]) != 2 {
		t.Fatalf("a gift: %+v, reserved %+v", o, e.cat.lines[o.ID])
	}
	e.cat.giftOut = true
	o = e.withVoucher(e.user, "", "COD", toy).Order
	if o == nil || giftLines(o) != 0 || len(e.cat.lines[o.ID]) != 1 {
		t.Fatalf("no gift in stock: %+v, reserved %+v", o, e.cat.lines[o.ID])
	}
	e.cat.giftOut = false
	o = e.withVoucher(e.user, "", "COD", toy, model.Line{SkuID: skuMilk, Qty: 1, ExpectedPrice: 2000}).Order
	if o == nil || giftLines(o) != 0 {
		t.Fatalf("milk in the cart: %+v", o)
	}
}

func fullCartGift(t *testing.T, e *env) {
	e.exec(`INSERT INTO gift_rules (id, name, min_order_total, gift_sku_id, gift_qty, starts_at, ends_at) VALUES (gen_random_uuid(), $2, 1, $1, 1, now() - interval '1 hour', now() + interval '1 hour')`, skuGift, e.user)
	t.Cleanup(func() { e.exec(`DELETE FROM gift_rules WHERE name = $1`, e.user) })
	e.cat.anySku = true
	lines := make([]model.Line, model.MaxLines)
	for i := range lines {
		lines[i] = model.Line{SkuID: uuid.NewString(), Qty: 1, ExpectedPrice: 1000}
	}
	o := e.withVoucher(e.user, "", "COD", lines...).Order
	if o == nil || len(o.Lines) != model.MaxLines+1 || !o.Lines[model.MaxLines].Gift {
		t.Fatalf("%+v", o)
	}
}

// UseVoucher judges the dates when it gets the row, not when its transaction began (now() would be the start): a checkout that
// waited for the row of a voucher staff ended meanwhile must not use it.
func endedWhileWaiting(t *testing.T, e *env) {
	code := e.voucher("FIXED", 300, "", "")
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM vouchers WHERE code = $1 FOR UPDATE`, code); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 { // the checkout is waiting for the row: only then end the voucher
			if e.count(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0 {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		_, _ = tx.Exec(ctx, `UPDATE vouchers SET ends_at = clock_timestamp() WHERE code = $1`, code) // not now(): that is before the checkout began
		_ = tx.Commit(ctx)
	}()
	defer func() { <-done }() // runs before the Rollback above: the goroutine uses tx and e.pool, which must outlive it
	res := e.withVoucher(e.user, code, "COD")
	if res.Order != nil || e.orders() != 0 || e.count(`SELECT used_count FROM vouchers WHERE code = $1`, code) != 0 {
		t.Errorf("an ended voucher was used: %+v, %d orders", res, e.orders())
	}
}
