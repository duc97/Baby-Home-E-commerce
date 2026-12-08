package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/migrations"
)

// The points books: earned once per order, taken back without going below 0, expired, and always adding up.
func TestLoyaltyBooksAlwaysAddUp(t *testing.T) {
	ctx := context.Background()
	pool, err := postgres.Open(ctx, pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "order", migrations.FS), postgres.Options{MaxConns: 8})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	r := NewOrder(pool)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string, args ...any) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// order inserts a delivered order of the user: a paid line worth paid, a restricted line and a gift that earn nothing.
	order := func(user *string, paid int) string {
		id := uuid.NewString()
		exec(`INSERT INTO orders (id, order_number, user_id, status, payment_method, subtotal, total, locale, anonymized_at)
			VALUES ($1, $2, $3, 'DELIVERED', 'COD', $4, $4, 'vi', now())`, id, "NB-"+id[:8], user, paid+5000)
		line := func(no int, price int, restricted, gift bool) {
			exec(`INSERT INTO order_items (order_id, line_no, sku_id, product_id, product_name, sku_code, unit_price, qty, line_total, promotion_restricted, is_gift)
				VALUES ($1, $2, gen_random_uuid(), gen_random_uuid(), 'n', 'c', $3, 1, $3, $4, $5)`, id, no, price, restricted, gift)
		}
		line(1, paid, false, false)
		line(2, 5000, true, false)
		line(3, 0, false, true)
		return id
	}
	tx := func(f func(pgx.Tx) error) error { return pgx.BeginFunc(ctx, pool, f) }
	earn := func(id string) error { return tx(func(x pgx.Tx) error { return r.EarnPoints(ctx, x, id) }) }
	reverse := func(id string) error { return tx(func(x pgx.Tx) error { return r.ReversePoints(ctx, x, id) }) }
	balance := func(u string) int {
		return count(`SELECT coalesce(sum(balance), 0) FROM loyalty_accounts WHERE user_id = $1`, u)
	}
	books := func() {
		t.Helper()
		drift, err := r.PointsDrift(ctx)
		if err != nil || len(drift) > 0 {
			t.Fatalf("books do not add up: %v, %v", drift, err)
		}
	}

	u := uuid.NewString()
	a := order(&u, 100_900) // 100 points: only the paid line earns, and the 900 left over earn nothing
	var wg = make(chan error, 3)
	for range 3 {
		go func() { wg <- earn(a) }()
	}
	for range 3 {
		if err := <-wg; err != nil {
			t.Fatal(err)
		}
	}
	if balance(u) != 100 || count(`SELECT count(*) FROM loyalty_lots WHERE order_id = $1`, a) != 1 || count(`SELECT count(*) FROM loyalty_ledger WHERE order_id = $1`, a) != 1 {
		t.Fatalf("balance %d after the same order was earned 3 times", balance(u))
	}
	books()

	// The shopper spends all of it (what the checkout does, B6.8 PR2): the lot is empty, so the return finds nothing to take.
	exec(`UPDATE loyalty_lots SET points_remaining = 0 WHERE order_id = $1`, a)
	exec(`INSERT INTO loyalty_ledger (id, user_id, delta, reason) VALUES (gen_random_uuid(), $1, -100, 'REDEEM_ORDER')`, u)
	exec(`UPDATE loyalty_accounts SET balance = 0 WHERE user_id = $1`, u)
	books()
	for range 2 { // a returned order twice takes back once
		if err := reverse(a); err != nil {
			t.Fatal(err)
		}
	}
	if balance(u) != 0 || count(`SELECT count(*) FROM loyalty_ledger WHERE order_id = $1 AND reason = 'ADJUST' AND delta = 100 AND note IS NOT NULL`, a) != 1 ||
		count(`SELECT count(*) FROM loyalty_ledger WHERE order_id = $1 AND reason = 'REVERSE_EARN' AND delta = -100`, a) != 1 {
		t.Fatalf("balance %d after the return of spent points", balance(u))
	}
	books()
	if n := count(`SELECT count(*) FROM loyalty_lots WHERE order_id = $1 AND expires_at <= clock_timestamp() AND points_remaining = 0`, a); n != 1 {
		t.Error("the lot of a returned order is not closed")
	}

	// A return of points that are all still there takes them all and needs no ADJUST.
	b := order(&u, 50_000)
	if err := earn(b); err != nil || balance(u) != 50 {
		t.Fatalf("%v, balance %d", err, balance(u))
	}
	if err := reverse(b); err != nil || balance(u) != 0 || count(`SELECT count(*) FROM loyalty_ledger WHERE order_id = $1 AND reason = 'ADJUST'`, b) != 0 {
		t.Fatalf("%v, balance %d", err, balance(u))
	}
	books()

	// Expiry: the lot past its date goes to 0 with its own line; one that is not due stays.
	c, d := order(&u, 30_000), order(&u, 20_000)
	for _, id := range []string{c, d} {
		if err := earn(id); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE loyalty_lots SET expires_at = now() - interval '1 second' WHERE order_id = $1`, c)
	if err := r.ExpirePoints(ctx); err != nil || balance(u) != 20 || count(`SELECT count(*) FROM loyalty_ledger WHERE reason = 'EXPIRE' AND delta = -30`) != 1 {
		t.Fatalf("%v, balance %d", err, balance(u))
	}
	if err := r.ExpirePoints(ctx); err != nil || balance(u) != 20 {
		t.Fatalf("the second run changed the balance to %d: %v", balance(u), err)
	}
	books()

	// An order whose account is gone, or that paid for nothing that earns, gives no points.
	if err := earn(order(nil, 40_000)); err != nil || count(`SELECT count(*) FROM loyalty_lots`) != 4 {
		t.Fatalf("an order without a user: %v", err)
	}
	if err := earn(order(&u, 900)); err != nil || count(`SELECT count(*) FROM loyalty_lots`) != 4 {
		t.Fatalf("an order under one point: %v", err)
	}

	// A return when the shopper spent part of it, and when the lot has expired: what is gone is not taken twice.
	u2 := uuid.NewString()
	e := order(&u2, 100_000)
	if err := earn(e); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE loyalty_lots SET points_remaining = 40 WHERE order_id = $1`, e)
	exec(`INSERT INTO loyalty_ledger (id, user_id, delta, reason) VALUES (gen_random_uuid(), $1, -60, 'REDEEM_ORDER')`, u2)
	exec(`UPDATE loyalty_accounts SET balance = 40 WHERE user_id = $1`, u2)
	books()
	if err := reverse(e); err != nil || balance(u2) != 0 || count(`SELECT count(*) FROM loyalty_ledger WHERE order_id = $1 AND reason = 'ADJUST' AND delta = 60`, e) != 1 {
		t.Fatalf("%v, balance %d after the return of half-spent points", err, balance(u2))
	}
	books()
	f := order(&u2, 10_000)
	if err := earn(f); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE loyalty_lots SET expires_at = now() - interval '1 second' WHERE order_id = $1`, f)
	if err := r.ExpirePoints(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reverse(f); err != nil || balance(u2) != 0 || count(`SELECT count(*) FROM loyalty_ledger WHERE order_id = $1 AND reason = 'ADJUST' AND delta = 10`, f) != 1 {
		t.Fatalf("%v, balance %d after the return of expired points", err, balance(u2))
	}
	books()
	// An order with no lines earns nothing, and a return of an order that earned nothing does nothing.
	empty := uuid.NewString()
	exec(`INSERT INTO orders (id, order_number, user_id, status, payment_method, subtotal, total, locale, anonymized_at)
		VALUES ($1, $2, $3, 'DELIVERED', 'COD', 1, 1, 'vi', now())`, empty, "NB-"+empty[:8], u2)
	if err := earn(empty); err != nil {
		t.Fatal(err)
	}
	if err := reverse(empty); err != nil || count(`SELECT count(*) FROM loyalty_lots WHERE order_id = $1`, empty) != 0 {
		t.Fatalf("an order with no lines: %v", err)
	}

	// Points are granted under the order's row lock: a deletion of the account that is forgetting the order first (its UPDATE not yet
	// committed) is waited for, so the grant cannot make the account again.
	held := order(&u2, 20_000)
	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lock.Exec(ctx, `UPDATE orders SET user_id = NULL WHERE id = $1`, held); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	err = pgx.BeginFunc(short, pool, func(x pgx.Tx) error { return r.EarnPoints(short, x, held) })
	cancel()
	_ = lock.Rollback(ctx)
	if err == nil {
		t.Error("points were granted while another transaction was forgetting the order's shopper")
	}

	// The drift check does see a balance that is wrong.
	exec(`UPDATE loyalty_accounts SET balance = balance + 1 WHERE user_id = $1`, u)
	if drift, err := r.PointsDrift(ctx); err != nil || len(drift) != 1 || drift[0] != u {
		t.Errorf("drift %v, %v", drift, err)
	}
	exec(`UPDATE loyalty_accounts SET balance = balance - 1 WHERE user_id = $1`, u)

	// An account's deletion removes its points and nothing of the others'.
	other := uuid.NewString()
	if err := earn(order(&other, 10_000)); err != nil {
		t.Fatal(err)
	}
	if err := tx(func(x pgx.Tx) error { return r.DeleteUserData(ctx, x, u) }); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM loyalty_accounts WHERE user_id = $1`, u) + count(`SELECT count(*) FROM loyalty_lots WHERE user_id = $1`, u) + count(`SELECT count(*) FROM loyalty_ledger WHERE user_id = $1`, u); n != 0 {
		t.Errorf("%d rows of the deleted account's points are left", n)
	}
	if balance(other) != 10 {
		t.Errorf("the other shopper's balance is %d", balance(other))
	}
	books()
}
