package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/service"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/migrations"
)

var ctx = context.Background()

func setup(t *testing.T) (*pgxpool.Pool, *repository.Payment, *service.Payment) {
	t.Helper()
	pool, err := postgres.Open(ctx, pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "payment", migrations.FS), postgres.Options{MaxConns: 10})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store := repository.NewPayment(pool)
	return pool, store, service.New(store, service.Sandbox())
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) (n int) {
	t.Helper()
	if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func events(t *testing.T, pool *pgxpool.Pool, typ string, order string) int {
	return count(t, pool, `SELECT count(*) FROM outbox o JOIN payments p ON p.id = o.aggregate_id WHERE o.event_type = $1 AND p.order_id = $2`, typ, order)
}

func TestCreatePaymentIsOncePerOrderAndNamesItsTerms(t *testing.T) {
	pool, _, svc := setup(t)
	soon := time.Now().Add(10 * time.Minute)
	order := uuid.NewString()
	first, err := svc.Create(ctx, order, "VNPAY", 5000, soon, model.Buyer{})
	if err != nil || first.Status != "PENDING" || first.RedirectURL != service.SandboxPath+first.ID {
		t.Fatalf("online: %+v, %v", first, err)
	}
	if count(t, pool, `SELECT count(*) FROM payments WHERE id = $1 AND provider_txn_ref = replace($1::text, '-', '')`, first.ID) != 1 {
		t.Error("an online payment has no vnp_TxnRef of its own")
	}
	again, err := svc.Create(ctx, order, "VNPAY", 5000, soon, model.Buyer{})
	if err != nil || again.ID != first.ID || count(t, pool, `SELECT count(*) FROM payments WHERE order_id = $1`, order) != 1 {
		t.Errorf("a second call: %+v, %v", again, err)
	}
	for name, tc := range map[string]struct {
		method string
		amount int64
	}{"another amount": {"VNPAY", 6000}, "another method": {"MOMO", 5000}} {
		if _, err := svc.Create(ctx, order, tc.method, tc.amount, soon, model.Buyer{}); !errors.Is(err, model.ErrConflict) {
			t.Errorf("%s: %v, want a conflict", name, err)
		}
	}
	cod, err := svc.Create(ctx, uuid.NewString(), "COD", 100, soon, model.Buyer{})
	if err != nil || cod.Status != "PENDING_COD" || cod.RedirectURL != "" {
		t.Errorf("cod: %+v, %v", cod, err)
	}
	for _, bad := range []struct {
		order, method string
		amount        int64
	}{{"x", "COD", 1}, {uuid.NewString(), "BITCOIN", 1}, {uuid.NewString(), "COD", 0}} {
		if _, err := svc.Create(ctx, bad.order, bad.method, bad.amount, soon, model.Buyer{}); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if _, err := service.New(nil, nil).Create(ctx, uuid.NewString(), "VNPAY", 1, soon, model.Buyer{}); !errors.Is(err, model.ErrConflict) {
		t.Errorf("an online method without the sandbox: %v", err)
	}
}

func TestAResultIsRecordedOnceAndALateOneStillIs(t *testing.T) {
	pool, store, svc := setup(t)
	soon := time.Now().Add(10 * time.Minute)
	order := uuid.NewString()
	p, _ := svc.Create(ctx, order, "VNPAY", 5000, soon, model.Buyer{})
	for i, want := range []bool{true, false} { // the second answer finds the payment settled
		if changed, err := svc.Settle(ctx, p.ID, true); err != nil || changed != want {
			t.Fatalf("settle %d: %v, %v", i, changed, err)
		}
	}
	if n := events(t, pool, "payment.succeeded", order); n != 1 {
		t.Errorf("%d payment.succeeded events, want 1", n)
	}
	if changed, _ := svc.Settle(ctx, p.ID, false); changed || events(t, pool, "payment.failed", order) != 0 {
		t.Error("a failure after a success must change nothing")
	}

	// A payment closed with its cancelled order still takes late money: order refunds it.
	late := uuid.NewString()
	l, _ := svc.Create(ctx, late, "MOMO", 700, soon, model.Buyer{})
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return store.CloseOrder(ctx, tx, late, "ORDER_CANCELLED") }); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.ForOrder(ctx, late); got.Status != "EXPIRED" || got.RedirectURL != "" {
		t.Fatalf("after the order was cancelled: %+v", got)
	}
	if changed, err := svc.Settle(ctx, l.ID, true); err != nil || !changed || events(t, pool, "payment.succeeded", late) != 1 {
		t.Errorf("late success: %v, %v", changed, err)
	}
	cod, _ := svc.Create(ctx, uuid.NewString(), "COD", 100, soon, model.Buyer{})
	_ = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return store.CloseOrder(ctx, tx, cod.OrderID, "ORDER_CANCELLED") })
	if got, _ := svc.ForOrder(ctx, cod.OrderID); got.Status != "COD_FAILED" {
		t.Errorf("a cancelled COD order's payment is %s", got.Status)
	}
}

func TestARefundIsWholeAndOnce(t *testing.T) {
	pool, _, svc := setup(t)
	soon := time.Now().Add(10 * time.Minute)
	order := uuid.NewString()
	p, _ := svc.Create(ctx, order, "ZALOPAY", 5000, soon, model.Buyer{})
	if err := svc.Refund(ctx, p.ID, "ORDER_CANCELLED"); !errors.Is(err, model.ErrConflict) {
		t.Errorf("refunding what was not paid: %v", err)
	}
	if _, err := svc.Settle(ctx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := svc.Refund(ctx, p.ID, "ORDER_CANCELLED"); err != nil {
			t.Fatal(err)
		}
	}
	if n, total := count(t, pool, `SELECT count(*) FROM refunds WHERE payment_id = $1`, p.ID), count(t, pool, `SELECT refunded_total FROM payments WHERE id = $1`, p.ID); n != 1 || total != 5000 {
		t.Errorf("%d refunds, %d refunded", n, total)
	}
	if n := events(t, pool, "payment.refunded", order); n != 1 {
		t.Errorf("%d payment.refunded events, want 1", n)
	}
	if err := svc.Refund(ctx, uuid.NewString(), "ORDER_CANCELLED"); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("an unknown payment: %v", err)
	}
	if err := svc.Refund(ctx, p.ID, "BECAUSE"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("an unknown reason: %v", err)
	}
}

func TestACancelledOrderRefundsItsPaidPayment(t *testing.T) {
	pool, store, svc := setup(t)
	soon := time.Now().Add(10 * time.Minute)
	for cancel, want := range map[string]string{"STAFF_CANCELLED": "ORDER_CANCELLED", "OUT_OF_STOCK": "OUT_OF_STOCK_AFTER_PAYMENT"} {
		order := uuid.NewString()
		p, _ := svc.Create(ctx, order, "VNPAY", 5000, soon, model.Buyer{})
		if _, err := svc.Settle(ctx, p.ID, true); err != nil {
			t.Fatal(err)
		}
		for range 2 { // the event comes twice
			if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return store.CloseOrder(ctx, tx, order, repository.CancelRefundReason(cancel)) }); err != nil {
				t.Fatal(err)
			}
		}
		if err := svc.Refund(ctx, p.ID, "ORDER_CANCELLED"); err != nil { // order's own refund after payment.succeeded: the same one
			t.Fatal(err)
		}
		if n := count(t, pool, `SELECT count(*) FROM refunds WHERE payment_id = $1 AND reason = $2 AND amount = 5000`, p.ID, want); n != 1 || events(t, pool, "payment.refunded", order) != 1 {
			t.Errorf("%s: %d refunds for %s, %d events, want 1 and 1", cancel, n, want, events(t, pool, "payment.refunded", order))
		}
	}
	// a payment that was never paid is closed, not refunded
	open := uuid.NewString()
	p, _ := svc.Create(ctx, open, "VNPAY", 700, soon, model.Buyer{})
	_ = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return store.CloseOrder(ctx, tx, open, "ORDER_CANCELLED") })
	if got, _ := svc.ForOrder(ctx, open); got.Status != "EXPIRED" || count(t, pool, `SELECT count(*) FROM refunds WHERE payment_id = $1`, p.ID) != 0 {
		t.Errorf("an unpaid payment: %+v", got)
	}
}

func TestAReturnedOrderRefundsAsReturnAndClosesACODPayment(t *testing.T) {
	pool, store, svc := setup(t)
	soon := time.Now().Add(10 * time.Minute)
	order := uuid.NewString()
	p, _ := svc.Create(ctx, order, "VNPAY", 5000, soon, model.Buyer{})
	if _, err := svc.Settle(ctx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	for range 2 { // order.returned comes twice
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return store.CloseOrder(ctx, tx, order, "RETURN") }); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, pool, `SELECT count(*) FROM refunds WHERE payment_id = $1 AND reason = 'RETURN' AND amount = 5000`, p.ID); n != 1 || events(t, pool, "payment.refunded", order) != 1 {
		t.Errorf("%d RETURN refunds, %d events, want 1 and 1", n, events(t, pool, "payment.refunded", order))
	}
	cod := uuid.NewString()
	c, _ := svc.Create(ctx, cod, "COD", 900, soon, model.Buyer{})
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return store.CloseOrder(ctx, tx, cod, "RETURN") }); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.ForOrder(ctx, cod); got.Status != "COD_FAILED" || count(t, pool, `SELECT count(*) FROM refunds WHERE payment_id = $1`, c.ID) != 0 {
		t.Errorf("a returned COD order: %+v", got)
	}
}
