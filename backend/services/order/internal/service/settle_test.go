package service_test

import (
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/service"
)

// createWith places an order by method under key and returns what the shopper is told.
func (e *env) createWith(key, method string) model.Result {
	e.t.Helper()
	in := request(key, 1)
	in.Method = method
	res, err := e.svc.Create(ctx, e.user, "token", in)
	if err != nil {
		e.t.Fatalf("create: %v", err)
	}
	if res.Order == nil {
		e.t.Fatalf("no order: %+v", res)
	}
	return res
}

func (e *env) place(method string) *model.Order { return e.createWith(newKey(), method).Order }

func (e *env) status(id string) (s string) {
	e.t.Helper()
	if err := e.pool.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, id).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

func (e *env) events(id, typ string) int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM outbox WHERE aggregate_id = $1 AND event_type = $2`, id, typ)
}

func (e *env) age(id string, d time.Duration) {
	e.t.Helper()
	if _, err := e.pool.Exec(ctx, `UPDATE orders SET placed_at = now() - make_interval(secs => $2) WHERE id = $1`, id, d.Seconds()); err != nil {
		e.t.Fatal(err)
	}
}

// sold checks the invariant: an order is never CONFIRMED unless catalog has sold its stock.
func (e *env) sold() {
	e.t.Helper()
	rows, err := e.pool.Query(ctx, `SELECT id FROM orders WHERE user_id = $1 AND status = 'CONFIRMED'`, e.user)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			e.t.Fatal(err)
		}
		if e.cat.state[id] != "COMMITTED" {
			e.t.Errorf("order %s is CONFIRMED but its stock is %q", id, e.cat.state[id])
		}
	}
}

func (e *env) paid(o *model.Order) error {
	return e.svc.PaymentSucceeded(ctx, e.pay.ids[o.ID], o.ID, o.Total)
}

func (e *env) reason(id string) (r string) {
	e.t.Helper()
	if err := e.pool.QueryRow(ctx, `SELECT coalesce(cancel_reason, '') FROM orders WHERE id = $1`, id).Scan(&r); err != nil {
		e.t.Fatal(err)
	}
	return r
}

func TestSettlingAnOrder(t *testing.T) {
	e := newEnv(t)
	for name, f := range map[string]func(*testing.T, *env){
		"a COD order is confirmed before the shopper is answered":                           codConfirms,
		"an online order waits, and its payment confirms it once":                           onlineSucceeds,
		"a failed payment cancels the order and releases the stock":                         paymentFails,
		"the expiry job cancels what is unpaid, settles what is paid, leaves what is young": expiry,
		"a shorter expiry cancels the unpaid sooner and never what is paid":                 shorterExpiry,
		"money that arrives after the cancel is refunded, the order stays":                  lateMoney,
		"a hold that ran out is taken again before the stock is sold":                       holdExpired,
		"stock that is gone cancels the order and refunds the payment":                      noStock,
		"a payment of another amount is refunded and cancels the order":                     amountMismatch,
		"a payment of an order that does not exist is an error":                             unknownOrder,
		"a payment and the expiry job on one order take turns":                              paymentRacesExpiry,
		"a failure of the payment step resumes without holding the stock again":             paymentStepFails,
		"a failure of the COD sale resumes without holding the stock again":                 codSaleFails,
		"an order past its payment window is answered as it is":                             pastTheWindow,
	} {
		t.Run(name, func(t *testing.T) { f(t, e.sub(t)) })
	}
}

func codConfirms(t *testing.T, e *env) {
	key := newKey()
	res := e.createWith(key, "COD")
	o := res.Order
	if o.Status != "CONFIRMED" || res.RedirectURL != "" || e.status(o.ID) != "CONFIRMED" || e.pay.status[o.ID] != "PENDING_COD" || e.pay.creates[o.ID] != 1 ||
		e.events(o.ID, "order.confirmed") != 1 || e.cat.commits[o.ID] != 1 {
		t.Errorf("%+v, status %s, payment %s, creates %d, confirmed events %d, commits %d", o, e.status(o.ID), e.pay.status[o.ID], e.pay.creates[o.ID], e.events(o.ID, "order.confirmed"), e.cat.commits[o.ID])
	}
	if again := e.createWith(key, "COD"); again.Order.ID != o.ID || e.pay.creates[o.ID] != 1 {
		t.Errorf("sent again: %+v, %d creates", again.Order, e.pay.creates[o.ID])
	}
	e.sold()
}

func onlineSucceeds(t *testing.T, e *env) {
	res := e.createWith(newKey(), "VNPAY")
	o := res.Order
	if o.Status != "PENDING_PAYMENT" || res.RedirectURL != "/sandbox/pay/"+e.pay.ids[o.ID] || e.cat.commits[o.ID] != 0 {
		t.Fatalf("%+v, redirect %q: an online order waits for its payment", o, res.RedirectURL)
	}
	for range 2 { // the event is delivered twice
		if err := e.paid(o); err != nil {
			t.Fatal(err)
		}
	}
	if e.status(o.ID) != "CONFIRMED" || e.cat.commits[o.ID] != 1 || e.events(o.ID, "order.confirmed") != 1 || len(e.pay.refunds) != 0 ||
		e.count(`SELECT count(*) FROM order_status_history WHERE order_id = $1`, o.ID) != 2 {
		t.Errorf("status %s, %d commits, %d events, refunds %v", e.status(o.ID), e.cat.commits[o.ID], e.events(o.ID, "order.confirmed"), e.pay.refunds)
	}
	e.sold()
}

func paymentFails(t *testing.T, e *env) {
	o := e.place("MOMO")
	for range 2 {
		if err := e.svc.PaymentFailed(ctx, o.ID); err != nil {
			t.Fatal(err)
		}
	}
	if e.status(o.ID) != "CANCELLED" || e.reason(o.ID) != model.ReasonPaymentFailed || e.cat.releases[o.ID] != 1 || e.cat.state[o.ID] != "RELEASED" ||
		e.events(o.ID, "order.cancelled") != 1 || e.count(`SELECT count(*) FROM order_status_history WHERE order_id = $1`, o.ID) != 2 {
		t.Errorf("status %s reason %q releases %d events %d", e.status(o.ID), e.reason(o.ID), e.cat.releases[o.ID], e.events(o.ID, "order.cancelled"))
	}
}

func expiry(t *testing.T, e *env) {
	old, young, paid := e.place("VNPAY"), e.place("VNPAY"), e.place("VNPAY")
	e.age(old.ID, 16*time.Minute)
	e.age(young.ID, 14*time.Minute)
	e.age(paid.ID, 16*time.Minute)
	e.pay.status[paid.ID] = "SUCCEEDED" // its event has not been handled yet
	for range 2 {
		if err := e.svc.Expire(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if e.status(old.ID) != "CANCELLED" || e.reason(old.ID) != model.ReasonPaymentExpired || e.cat.releases[old.ID] != 1 || e.events(old.ID, "order.cancelled") != 1 {
		t.Errorf("the old order: %s %q, %d releases", e.status(old.ID), e.reason(old.ID), e.cat.releases[old.ID])
	}
	// The paid one is settled by the pass itself (its event may be parked after an outage); the young one waits.
	if e.status(young.ID) != "PENDING_PAYMENT" || e.status(paid.ID) != "CONFIRMED" || e.cat.releases[young.ID]+e.cat.releases[paid.ID] != 0 || e.cat.commits[paid.ID] != 1 {
		t.Errorf("young %s, paid %s", e.status(young.ID), e.status(paid.ID))
	}
	if err := e.paid(paid); err != nil || e.cat.commits[paid.ID] != 1 { // the event arrives after all: a repeat
		t.Errorf("paid order: %v, %d commits", err, e.cat.commits[paid.ID])
	}
	e.sold()
}

// A tunable expiry (13 minutes, its floor) is read at every pass: a payment that succeeded is settled whatever the age.
func shorterExpiry(t *testing.T, e *env) {
	tun := model.DefaultTunables()
	e.svc = service.New(repository.NewOrder(e.pool), e.cat, addressFake{}, e.pay, slog.New(slog.NewTextHandler(io.Discard, nil)), func() model.Tunables { return tun })
	unpaid, young, paid := e.place("VNPAY"), e.place("VNPAY"), e.place("VNPAY")
	e.age(unpaid.ID, 14*time.Minute)
	e.age(young.ID, 12*time.Minute)
	e.age(paid.ID, 14*time.Minute)
	e.pay.status[paid.ID] = "SUCCEEDED"
	if err := e.svc.Expire(ctx); err != nil || e.status(unpaid.ID) != "PENDING_PAYMENT" { // still the default 15
		t.Fatalf("%v %s", err, e.status(unpaid.ID))
	}
	tun.ExpireAfterMinutes = 13
	if err := e.svc.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	if e.status(unpaid.ID) != "CANCELLED" || e.status(young.ID) != "PENDING_PAYMENT" || e.status(paid.ID) != "CONFIRMED" || e.cat.releases[paid.ID] != 0 || len(e.pay.refunds) != 0 {
		t.Errorf("unpaid %s, young %s, paid %s, refunds %v", e.status(unpaid.ID), e.status(young.ID), e.status(paid.ID), e.pay.refunds)
	}
}

func lateMoney(t *testing.T, e *env) {
	o := e.place("VNPAY")
	e.age(o.ID, 16*time.Minute)
	if err := e.svc.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := e.paid(o); err != nil {
			t.Fatal(err)
		}
	}
	if refunds := e.pay.refunds[e.pay.ids[o.ID]]; e.status(o.ID) != "CANCELLED" || len(refunds) != 2 || refunds[0] != "ORDER_CANCELLED" || e.cat.commits[o.ID] != 0 || e.events(o.ID, "order.confirmed") != 0 {
		t.Errorf("status %s, refunds %v, commits %d", e.status(o.ID), refunds, e.cat.commits[o.ID])
	}
}

func holdExpired(t *testing.T, e *env) {
	o := e.place("VNPAY")
	e.cat.state[o.ID] = "EXPIRED"
	if err := e.paid(o); err != nil {
		t.Fatal(err)
	}
	if e.status(o.ID) != "CONFIRMED" || e.cat.reserves[o.ID] != 2 || len(e.pay.refunds) != 0 {
		t.Errorf("status %s, %d reserves, refunds %v", e.status(o.ID), e.cat.reserves[o.ID], e.pay.refunds)
	}
	e.sold()
}

func noStock(t *testing.T, e *env) {
	for name, arrange := range map[string]func(string){
		"the hold ran out and the shelf is empty": func(id string) { e.cat.state[id] = "EXPIRED"; e.cat.stock = false },
		"only expired lots remain":                func(string) { e.cat.commitErr = model.ErrOutOfStock },
	} {
		e.cat.stock, e.cat.commitErr = true, nil
		o := e.place("ZALOPAY")
		arrange(o.ID)
		if err := e.paid(o); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if refunds := e.pay.refunds[e.pay.ids[o.ID]]; e.status(o.ID) != "CANCELLED" || e.reason(o.ID) != model.ReasonOutOfStock || len(refunds) != 1 || refunds[0] != "OUT_OF_STOCK_AFTER_PAYMENT" || e.cat.state[o.ID] == "HELD" {
			t.Errorf("%s: status %s, refunds %v, stock %s", name, e.status(o.ID), refunds, e.cat.state[o.ID])
		}
	}
}

func amountMismatch(t *testing.T, e *env) {
	o := e.place("VNPAY")
	if err := e.svc.PaymentSucceeded(ctx, e.pay.ids[o.ID], o.ID, o.Total+1); err != nil {
		t.Fatal(err)
	}
	// No other payment can ever settle this order (one paid payment per order): it ends here, its stock back, and nothing is left to retry.
	if refunds := e.pay.refunds[e.pay.ids[o.ID]]; e.status(o.ID) != "CANCELLED" || e.reason(o.ID) != model.ReasonPaymentFailed || len(refunds) != 1 || refunds[0] != "ORPHAN_PAYMENT" ||
		e.cat.commits[o.ID] != 0 || e.cat.releases[o.ID] != 1 || e.events(o.ID, "order.cancelled") != 1 {
		t.Errorf("status %s, refunds %v, commits %d, releases %d", e.status(o.ID), refunds, e.cat.commits[o.ID], e.cat.releases[o.ID])
	}
}

func unknownOrder(t *testing.T, e *env) {
	if err := e.svc.PaymentSucceeded(ctx, uuid.NewString(), uuid.NewString(), 1); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("succeeded: %v", err)
	}
	if err := e.svc.PaymentFailed(ctx, uuid.NewString()); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("failed: %v", err)
	}
}

func paymentRacesExpiry(t *testing.T, e *env) {
	o := e.place("VNPAY")
	e.age(o.ID, 16*time.Minute)
	e.pay.status[o.ID] = "SUCCEEDED"
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := e.svc.Expire(ctx); err != nil {
			t.Error(err)
		}
	})
	wg.Go(func() {
		if err := e.paid(o); err != nil {
			t.Error(err)
		}
	})
	wg.Wait()
	if e.status(o.ID) != "CONFIRMED" || e.cat.releases[o.ID] != 0 || e.cat.commits[o.ID] != 1 {
		t.Errorf("status %s, %d releases, %d commits", e.status(o.ID), e.cat.releases[o.ID], e.cat.commits[o.ID])
	}
	e.sold()
}

// Once the order is written the saga undoes nothing: the key is freed and the next try goes on from step 4.
func paymentStepFails(t *testing.T, e *env) {
	key := newKey()
	e.pay.createErr = model.ErrUnavailable
	in := request(key, 1)
	in.Method = "VNPAY"
	if _, err := e.svc.Create(ctx, e.user, "token", in); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if e.orders() != 1 || e.cat.releases[e.pay.firstOrder()] != 0 {
		t.Fatalf("%d orders, releases %v: the order must stay and hold its stock", e.orders(), e.cat.releases)
	}
	e.pay.createErr = nil
	res := e.createWith(key, "VNPAY") // at once, no waiting for the lock
	id := res.Order.ID
	if e.orders() != 1 || e.cat.reserves[id] != 1 || e.cat.releases[id] != 0 || res.RedirectURL != "/sandbox/pay/"+e.pay.ids[id] || e.pay.creates[id] != 2 ||
		e.count(`SELECT count(*) FROM idempotency_keys WHERE key = $1 AND status = 'COMPLETED'`, key) != 1 {
		t.Errorf("%d orders, reserves %v, releases %v, redirect %q", e.orders(), e.cat.reserves, e.cat.releases, res.RedirectURL)
	}
}

func codSaleFails(t *testing.T, e *env) {
	key := newKey()
	e.cat.commitErr = model.ErrUnavailable
	if _, err := e.svc.Create(ctx, e.user, "token", request(key, 1)); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	e.cat.commitErr = nil
	res := e.createWith(key, "COD")
	id := res.Order.ID
	if res.Order.Status != "CONFIRMED" || e.orders() != 1 || e.cat.reserves[id] != 1 || e.cat.releases[id] != 0 || e.cat.commits[id] != 2 {
		t.Errorf("%s, %d orders, reserves %v, releases %v, commits %d", res.Order.Status, e.orders(), e.cat.reserves, e.cat.releases, e.cat.commits[id])
	}
	e.sold()
}

func pastTheWindow(t *testing.T, e *env) {
	key := newKey()
	e.pay.createErr = model.ErrUnavailable
	in := request(key, 1)
	in.Method = "VNPAY"
	_, _ = e.svc.Create(ctx, e.user, "token", in)
	e.pay.createErr = nil
	id := e.pay.firstOrder()
	e.age(id, 11*time.Minute) // the shopper's 10 minutes are over: no payment is opened for a late retry
	res := e.createWith(key, "VNPAY")
	if res.Order.Status != "PENDING_PAYMENT" || res.RedirectURL != "" || e.pay.creates[id] != 1 || e.count(`SELECT count(*) FROM idempotency_keys WHERE key = $1 AND status = 'COMPLETED'`, key) != 1 {
		t.Errorf("%+v, %d creates", res, e.pay.creates[id])
	}
}

func TestStaffCancelsAConfirmedOrder(t *testing.T) {
	e := newEnv(t).sub(t)
	staff := uuid.New()
	cod := e.place("COD") // COD is CONFIRMED at once
	if st, err := e.svc.Cancel(ctx, staff, cod.ID); err != nil || st != "CANCELLED" || e.status(cod.ID) != "CANCELLED" || e.reason(cod.ID) != model.ReasonStaff {
		t.Fatalf("cancel: %q, %v; status %s, reason %q", st, err, e.status(cod.ID), e.reason(cod.ID))
	}
	// the event is what tells catalog to put the stock back and payment to refund
	if n := e.events(cod.ID, "order.cancelled"); n != 1 {
		t.Errorf("%d order.cancelled events, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM order_status_history WHERE order_id = $1 AND actor = $2`, cod.ID, "admin:"+staff.String()); n != 1 {
		t.Errorf("%d history rows by the admin, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE entity_id = $1 AND actor_user_id = $2 AND action = 'order.cancel'`, cod.ID, staff); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
	// again: nothing changes
	if _, err := e.svc.Cancel(ctx, staff, cod.ID); err != nil || e.events(cod.ID, "order.cancelled") != 1 {
		t.Errorf("cancelling a cancelled order: %v, %d events", err, e.events(cod.ID, "order.cancelled"))
	}
	// an order still waiting for its payment is the expiry job's, not the staff's
	waiting := e.place("VNPAY")
	if _, err := e.svc.Cancel(ctx, staff, waiting.ID); !errors.Is(err, model.ErrNotCancellable) || e.status(waiting.ID) != "PENDING_PAYMENT" {
		t.Errorf("a PENDING_PAYMENT order: %v, status %s", err, e.status(waiting.ID))
	}
	if _, err := e.svc.Cancel(ctx, staff, uuid.NewString()); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("no such order: %v", err)
	}
	if _, err := e.svc.Cancel(ctx, staff, "x"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a bad id: %v", err)
	}
}
