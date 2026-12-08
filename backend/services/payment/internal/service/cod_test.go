package service_test

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/model"
)

func (e *codEnv) order(amount int64) string {
	e.t.Helper()
	id := uuid.NewString()
	if _, err := e.svc.Create(ctx, id, "COD", amount, soon(), model.Buyer{}); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *codEnv) record(ref string, lines ...model.CODLine) (model.CODResult, error) {
	var total int64
	for _, l := range lines {
		total += l.Amount
	}
	return e.svc.RecordCOD(ctx, model.CODStatement{Staff: e.staff, Carrier: "GHN", Ref: ref, Start: "2026-10-25", End: "2026-10-31", Total: total, Lines: lines})
}

func (e *codEnv) status(order string) (s string) {
	e.t.Helper()
	if err := e.pool.QueryRow(ctx, `SELECT status FROM payments WHERE order_id = $1`, order).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

func line(order string, amount int64) model.CODLine {
	return model.CODLine{OrderID: order, Amount: amount}
}

func outcome(res model.CODResult, order string) string {
	for _, o := range res.Orders {
		if o.OrderID == order {
			return o.Outcome
		}
	}
	return ""
}

func TestAStatementCollectsTheOrdersItPaysInFullAndIsRecordedOnce(t *testing.T) {
	e := newCOD(t)
	a, b := e.order(500), e.order(700)
	res, err := e.record("BK1", line(a, 500), line(b, 700))
	if err != nil || res.Already || outcome(res, a) != "COLLECTED" || outcome(res, b) != "COLLECTED" || e.status(a) != "COD_COLLECTED" || e.status(b) != "COD_COLLECTED" {
		t.Fatalf("%+v, %v", res, err)
	}
	if count(t, e.pool, `SELECT count(*) FROM payments WHERE order_id = $1 AND succeeded_at IS NOT NULL`, a) != 1 {
		t.Error("a collected payment has no succeeded_at")
	}
	again, err := e.record("BK1", line(b, 700), line(a, 500))
	if err != nil || !again.Already || again.ID != res.ID || len(again.Orders) != 0 {
		t.Errorf("the same statement again: %+v, %v", again, err)
	}
	if n := count(t, e.pool, `SELECT count(*) FROM admin_audit_log WHERE action = 'cod_statement.import'`); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
}

func TestAStatementWithOtherContentUnderTheSameReferenceChangesNothing(t *testing.T) {
	e := newCOD(t)
	a := e.order(500)
	if _, err := e.record("BK1", line(a, 500)); err != nil {
		t.Fatal(err)
	}
	other := e.order(500)
	for name, st := range map[string]model.CODStatement{
		"another order":  {Total: 500, Lines: []model.CODLine{line(other, 500)}},
		"another amount": {Total: 400, Lines: []model.CODLine{line(a, 400)}},
		"another period": {Total: 500, End: "2026-11-01", Lines: []model.CODLine{line(a, 500)}},
	} {
		st.Staff, st.Carrier, st.Ref, st.Start = e.staff, "GHN", "BK1", "2026-10-25"
		if st.End == "" {
			st.End = "2026-10-31"
		}
		if _, err := e.svc.RecordCOD(ctx, st); !errors.Is(err, model.ErrStatementConflict) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if e.status(other) != "PENDING_COD" || count(t, e.pool, `SELECT count(*) FROM cod_settlement_lines`) != 1 {
		t.Error("a conflicting statement changed something")
	}
}

func TestAShortOrderIsCollectedWhenALaterStatementMakesItUp(t *testing.T) {
	e := newCOD(t)
	a := e.order(500)
	if res, err := e.record("BK1", line(a, 450)); err != nil || outcome(res, a) != "SHORT" || e.status(a) != "PENDING_COD" {
		t.Fatalf("short: %+v, %v", res, err)
	}
	if res, err := e.record("BK2", line(a, 50)); err != nil || outcome(res, a) != "COLLECTED" || e.status(a) != "COD_COLLECTED" {
		t.Fatalf("made up: %+v, %v", res, err)
	}
	if res, err := e.record("BK3", line(a, 500)); err != nil || outcome(res, a) != "OVERPAID" || e.status(a) != "COD_COLLECTED" {
		t.Fatalf("paid twice: %+v, %v", res, err)
	}
	if count(t, e.pool, `SELECT count(*) FROM cod_settlement_lines WHERE order_id = $1`, a) != 3 {
		t.Error("an overpaid line was not kept as evidence")
	}
}

func TestTwoStatementsForOneOrderAtOnceCollectItOnce(t *testing.T) {
	e := newCOD(t)
	a := e.order(500)
	// Both statements are held at the payment's row until each has started, so that they really overlap.
	hold, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(ctx, `SELECT 1 FROM payments WHERE order_id = $1 FOR UPDATE`, a); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	got := make([]string, 2)
	for i, ref := range []string{"P1", "P2"} {
		wg.Go(func() {
			res, err := e.record(ref, line(a, 500))
			if err != nil {
				t.Error(err)
				return
			}
			got[i] = outcome(res, a)
		})
	}
	time.Sleep(300 * time.Millisecond)
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	slices.Sort(got) // one of the two collected it, the other was told it was too late
	if got[0] != "COLLECTED" || got[1] != "OVERPAID" || e.status(a) != "COD_COLLECTED" {
		t.Errorf("outcomes %v, status %s", got, e.status(a))
	}
}

func TestACancelledOrdersPaymentIsOverpaidAndAnOrderWithoutACODPaymentStoresNothing(t *testing.T) {
	e := newCOD(t)
	a := e.order(500)
	e.exec(`UPDATE payments SET status = 'COD_FAILED' WHERE order_id = $1`, a)
	if res, err := e.record("BK1", line(a, 500)); err != nil || outcome(res, a) != "OVERPAID" || e.status(a) != "COD_FAILED" {
		t.Errorf("%+v, %v", res, err)
	}
	b := e.order(500)
	if _, err := e.record("BK2", line(b, 500), line(uuid.NewString(), 100)); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("an order with no payment: %v", err)
	}
	if count(t, e.pool, `SELECT count(*) FROM cod_settlements WHERE statement_ref = 'BK2'`) != 0 || e.status(b) != "PENDING_COD" {
		t.Error("a refused statement left something behind")
	}
	if _, err := e.svc.RecordCOD(ctx, model.CODStatement{Staff: e.staff, Carrier: "GHN", Ref: "X", Start: "2026-10-25", End: "2026-10-31", Total: 1, Lines: []model.CODLine{line(b, 2)}}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("lines that do not add up: %v", err)
	}
	if _, err := e.record("Y", line(b, 1), line(b, 1)); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("an order twice in one statement: %v", err)
	}
}
