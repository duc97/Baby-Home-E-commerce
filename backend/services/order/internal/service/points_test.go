package service_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository"
)

// givePoints puts n points in a lot of the shopper's that expires in days days (negative: it is past), booked as an ADJUST.
func (e *env) givePoints(n, days int) {
	e.t.Helper()
	e.exec(`INSERT INTO loyalty_accounts (user_id, balance) VALUES ($1, $2) ON CONFLICT (user_id) DO UPDATE SET balance = loyalty_accounts.balance + $2`, e.user, n)
	e.exec(`INSERT INTO loyalty_lots (id, user_id, points_earned, points_remaining, expires_at) VALUES (gen_random_uuid(), $1, $2, $2, now() + $3 * interval '1 day')`, e.user, n, days)
	e.exec(`INSERT INTO loyalty_ledger (id, user_id, delta, reason, note) VALUES (gen_random_uuid(), $1, $2, 'ADJUST', 'test grant')`, e.user, n)
}

func (e *env) balance() int {
	return e.count(`SELECT coalesce(sum(balance), 0) FROM loyalty_accounts WHERE user_id = $1`, e.user)
}

// withPoints places an order of skuA (1000) as the shopper, spending points.
func (e *env) withPoints(method string, points int64) model.Result {
	e.t.Helper()
	in := request(newKey(), 1)
	in.Method, in.Points = method, points
	res, err := e.svc.Create(ctx, e.user, "token", in)
	if err != nil {
		e.t.Fatalf("create: %v", err)
	}
	return res
}

// pointsConsistent is the invariant after every scenario: each balance is what its lots and its ledger add up to, and each
// order's points discount is what its lines say.
func (e *env) pointsConsistent() {
	e.t.Helper()
	if n := e.count(`SELECT count(*) FROM loyalty_accounts a WHERE balance <> coalesce((SELECT sum(points_remaining) FROM loyalty_lots WHERE user_id = a.user_id), 0)
		OR balance <> coalesce((SELECT sum(delta) FROM loyalty_ledger WHERE user_id = a.user_id), 0)`); n != 0 {
		e.t.Errorf("%d accounts whose balance is not their lots and ledger", n)
	}
	if n := e.count(`SELECT count(*) FROM orders o WHERE points_discount <> (SELECT coalesce(sum(line_points_discount), 0) FROM order_items i WHERE i.order_id = o.id)`); n != 0 {
		e.t.Errorf("%d orders whose lines do not add up to their points discount", n)
	}
}

func TestPoints(t *testing.T) {
	e := newEnv(t)
	for name, f := range map[string]func(*testing.T, *env){
		"points take 10 VND each off the line, and the lots that expire first are spent first": spendsOldestFirst,
		"cancelling gives the points back to the lots they came from, once":                    cancelGivesPointsBack,
		"too few points, or points that expired, are refused before any stock is held":         tooFewPoints,
		"points lost between the filter and the placing are refused, stock released":           lostBetween,
		"a flash-sale line takes no points":                                                    flashTakesNone,
		"cancelling for a deleted account, or with one lot of two expired, keeps books":        cancelOddCases,
		"more than the line may take, or on infant formula, is refused":                        notApplicable,
		"a voucher and points together take at most half a line":                               withVoucherAndPoints,
		"the same key with other points is another request":                                    pointsInTheHash,
		"ten checkouts at once spend each point once":                                          spentOnce,
		"points returned to a lot that expired meanwhile are gone at once":                     returnedToExpired,
	} {
		t.Run(name, func(t *testing.T) { s := e.sub(t); f(t, s); s.pointsConsistent() })
	}
}

func spendsOldestFirst(t *testing.T, e *env) {
	e.givePoints(20, 5)
	e.givePoints(50, 10)
	res := e.withPoints("COD", 30)
	o := res.Order
	if o == nil || o.Points != 300 || o.Lines[0].Points != 300 || o.Total != 700 || e.balance() != 40 {
		t.Fatalf("%+v, balance %d", res, e.balance())
	}
	if n := e.count(`SELECT count(*) FROM loyalty_lots WHERE user_id = $1 AND points_remaining = 0`, e.user); n != 1 {
		t.Errorf("%d empty lots: the lot that expires first should be spent first", n)
	}
	if n := e.count(`SELECT count(*) FROM loyalty_ledger WHERE order_id = $1 AND reason = 'REDEEM_ORDER' AND lot_id IS NOT NULL`, o.ID); n != 2 {
		t.Errorf("%d ledger lines for 2 lots", n)
	}
}

func cancelGivesPointsBack(t *testing.T, e *env) {
	e.givePoints(20, 5)
	e.givePoints(50, 10)
	o := e.withPoints("VNPAY", 30).Order
	for range 2 {
		if err := e.svc.PaymentFailed(ctx, o.ID); err != nil {
			t.Fatal(err)
		}
	}
	if e.balance() != 70 || e.count(`SELECT count(*) FROM loyalty_lots WHERE user_id = $1 AND points_remaining IN (20, 50)`, e.user) != 2 {
		t.Errorf("balance %d: the points did not go back to their own lots", e.balance())
	}
}

func tooFewPoints(t *testing.T, e *env) {
	e.givePoints(10, 5)
	e.givePoints(100, -1) // past its date: in the balance until the job runs, but not spendable
	if r := e.withPoints("COD", 20); r.Refusal != model.RefusalPointsInsufficient || e.orders() != 0 || len(e.cat.reserves) != 0 || e.balance() != 110 {
		t.Errorf("%+v, %d orders, %d reserves, balance %d", r, e.orders(), len(e.cat.reserves), e.balance())
	}
	if r := e.withPoints("COD", 10); r.Order == nil {
		t.Errorf("the points that are good were refused: %+v", r)
	}
}

func notApplicable(t *testing.T, e *env) {
	e.givePoints(500, 5)
	if r := e.withPoints("COD", 51); r.Refusal != model.RefusalPointsNotApplicable { // half of 1000 is 50 points
		t.Errorf("51 points on a 1000 line: %+v", r)
	}
	in := request(newKey(), 1)
	in.Lines, in.Points = []model.Line{{SkuID: skuMilk, Qty: 1, ExpectedPrice: 2000}}, 10
	if res, err := e.svc.Create(ctx, e.user, "token", in); err != nil || res.Refusal != model.RefusalPointsNotApplicable {
		t.Errorf("points on infant formula: %+v, %v", res, err)
	}
	if e.orders() != 0 || e.balance() != 500 {
		t.Errorf("%d orders, balance %d", e.orders(), e.balance())
	}
}

func withVoucherAndPoints(t *testing.T, e *env) {
	e.givePoints(500, 5)
	code := e.voucher("FIXED", 100, "", "")
	in := request(newKey(), 1)
	in.VoucherCode, in.Points = code, 41 // 500 - 100 = 400 VND: 40 points
	if res, err := e.svc.Create(ctx, e.user, "token", in); err != nil || res.Refusal != model.RefusalPointsNotApplicable {
		t.Fatalf("%+v, %v", res, err)
	}
	in.Points = 40
	if res, err := e.svc.Create(ctx, e.user, "token", in); err != nil || res.Order == nil || res.Order.Total != 500 {
		t.Errorf("%+v, %v", res, err)
	}
}

func pointsInTheHash(t *testing.T, e *env) {
	e.givePoints(100, 5)
	in := request(newKey(), 1)
	in.Points = 10
	first, err := e.svc.Create(ctx, e.user, "token", in)
	if err != nil || first.Order == nil {
		t.Fatalf("%+v, %v", first, err)
	}
	in.Points = 20
	if res, err := e.svc.Create(ctx, e.user, "token", in); err != nil || res.Refusal != model.RefusalKeyReused {
		t.Errorf("%+v, %v", res, err)
	}
	in.Points = 10
	if res, err := e.svc.Create(ctx, e.user, "token", in); err != nil || res.Order == nil || res.Order.ID != first.Order.ID || e.balance() != 90 {
		t.Errorf("the same request again: %+v, %v, balance %d", res, err, e.balance())
	}
}

func spentOnce(t *testing.T, e *env) {
	e.givePoints(200, 5)
	var wg sync.WaitGroup
	got := make([]model.Result, 10)
	errs := make([]error, 10)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			in := request(newKey(), 1)
			in.Points = 50
			got[i], errs[i] = e.svc.Create(ctx, e.user, "token", in)
		}()
	}
	wg.Wait()
	won := 0
	for i, r := range got {
		switch {
		case r.Order != nil:
			won++
		case errs[i] != nil && errors.Is(errs[i], model.ErrBusy): // a hot account row: told to try again, nothing spent
		case r.Refusal != model.RefusalPointsInsufficient:
			t.Errorf("answer %+v, %v", r, errs[i])
		}
	}
	if won < 1 || won > 4 || e.balance() != 200-50*won {
		t.Errorf("%d orders, balance %d", won, e.balance())
	}
}

func returnedToExpired(t *testing.T, e *env) {
	e.givePoints(50, 5)
	o := e.withPoints("VNPAY", 30).Order
	e.exec(`UPDATE loyalty_lots SET expires_at = now() - interval '1 second' WHERE user_id = $1`, e.user)
	if err := e.svc.PaymentFailed(ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM loyalty_ledger WHERE order_id = $1 AND reason = 'REVERSE_REDEEM' AND delta = 30`, o.ID); n != 1 || e.balance() != 20 {
		t.Errorf("%d reversal lines, balance %d: the points returned to an expired lot must not be spendable", n, e.balance())
	}
}

func lostBetween(t *testing.T, e *env) {
	e.givePoints(50, 5)
	e.cat.onReserve = func(string) error { // the lot runs out while the stock is being held
		_, err := e.pool.Exec(ctx, `UPDATE loyalty_lots SET expires_at = now() - interval '1 second' WHERE user_id = $1`, e.user)
		return err
	}
	if r := e.withPoints("COD", 30); r.Refusal != model.RefusalPointsInsufficient || e.orders() != 0 || len(e.cat.releases) != 1 {
		t.Errorf("%+v, %d orders, %d releases", r, e.orders(), len(e.cat.releases))
	}
}

func flashTakesNone(t *testing.T, e *env) {
	e.givePoints(500, 5)
	e.flashSale(10, 2)
	in := request(newKey(), 1)
	in.Lines[0].ExpectedPrice, in.Points = 700, 10
	if res, err := e.svc.Create(ctx, e.user, "token", in); err != nil || res.Refusal != model.RefusalPointsNotApplicable {
		t.Errorf("%+v, %v", res, err)
	}
}

func cancelOddCases(t *testing.T, e *env) {
	e.givePoints(20, 5)
	e.givePoints(50, 10)
	o := e.withPoints("VNPAY", 30).Order // 20 from the first lot, 10 from the second
	e.exec(`UPDATE loyalty_lots SET expires_at = now() - interval '1 second' WHERE user_id = $1 AND points_earned = 20`, e.user)
	if err := e.svc.PaymentFailed(ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	if e.balance() != 50 || e.count(`SELECT count(*) FROM loyalty_lots WHERE user_id = $1 AND points_remaining = 50`, e.user) != 1 {
		t.Errorf("balance %d: only the lot that is still good takes its points back", e.balance())
	}

	gone := e.sub(t)
	gone.givePoints(50, 5)
	o = gone.withPoints("VNPAY", 30).Order
	if err := pgx.BeginFunc(ctx, gone.pool, func(tx pgx.Tx) error { return repository.NewOrder(gone.pool).DeleteUserData(ctx, tx, gone.user) }); err != nil {
		t.Fatal(err)
	}
	if err := gone.svc.PaymentFailed(ctx, o.ID); err != nil || gone.count(`SELECT count(*) FROM loyalty_accounts WHERE user_id = $1`, gone.user) != 0 {
		t.Errorf("cancel after the account was deleted: %v", err)
	}
}
