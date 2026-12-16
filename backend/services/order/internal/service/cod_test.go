package service_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/service"
)

// delivered is a COD order whose waybill was delivered; the tracking code is returned with it.
func (e *env) delivered(method string) (*model.Order, string) {
	e.t.Helper()
	o := e.place(method)
	if method != "COD" {
		if err := e.paid(o); err != nil {
			e.t.Fatal(err)
		}
	}
	e.backdate(o.ID)
	code, staff := strings.ToUpper(strings.ReplaceAll(uuid.NewString()[:10], "-", "")), uuid.New()
	if _, err := e.ship(staff, o.ID, code); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.carrier(staff, code, "DELIVERED", 10); err != nil {
		e.t.Fatal(err)
	}
	return o, code
}

func statement(ref string, lines ...model.CODEntry) model.CODStatement {
	var total int64
	for _, l := range lines {
		total += l.Amount
	}
	return model.CODStatement{Carrier: "GHN", Ref: ref, Start: "2026-10-01", End: "2026-10-31", Total: total, Lines: lines}
}

func TestAStatementOfDeliveredCODOrdersGoesToPaymentWithTheirOrderIds(t *testing.T) {
	e := newEnv(t).sub(t)
	a, codeA := e.delivered("COD")
	e.pay.codRes = model.CODRecorded{ID: "s1", Orders: []model.CODOutcome{{OrderID: a.ID, Outcome: "SHORT", Expected: a.Total, Settled: a.Total - 1}}}
	res, err := e.svc.ImportCODStatement(ctx, uuid.New(), statement("BK1", model.CODEntry{Tracking: strings.ToLower(codeA), Amount: a.Total - 1}))
	if err != nil || res.ID != "s1" || len(res.Short) != 1 || res.Short[0].Number != a.Number || res.Short[0].Settled != a.Total-1 || len(res.Rejected) != 0 {
		t.Fatalf("%+v, %v", res, err)
	}
	if len(e.pay.codLines) != 1 || e.pay.codLines[0].OrderID != a.ID || e.pay.codLines[0].Amount != a.Total-1 {
		t.Errorf("payment got %+v", e.pay.codLines)
	}
}

func TestAStatementWithALineThatIsNotADeliveredCODOrderIsRejectedAndNothingIsRecorded(t *testing.T) {
	e := newEnv(t).sub(t)
	good, goodCode := e.delivered("COD")
	_, onlineCode := e.delivered("VNPAY")
	shipped := e.place("COD")
	e.backdate(shipped.ID)
	shippedCode := strings.ToUpper(strings.ReplaceAll(uuid.NewString()[:10], "-", ""))
	if _, err := e.ship(uuid.New(), shipped.ID, shippedCode); err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.ImportCODStatement(ctx, uuid.New(), statement("BK2", model.CODEntry{Tracking: goodCode, Amount: good.Total}, model.CODEntry{Tracking: "NOSUCH1", Amount: 5},
		model.CODEntry{Tracking: onlineCode, Amount: 5}, model.CODEntry{Tracking: shippedCode, Amount: 5}, model.CODEntry{Tracking: goodCode, Amount: 5}))
	got := map[string]string{}
	for _, r := range res.Rejected {
		got[r.Tracking] = r.Problem
	}
	want := map[string]string{"NOSUCH1": "UNKNOWN_TRACKING", onlineCode: "NOT_COD", shippedCode: "NOT_DELIVERED", goodCode: "DUPLICATE_LINE"}
	if err != nil || len(got) != len(want) || e.pay.cod != nil {
		t.Fatalf("%v, %v, payment called: %v", got, err, e.pay.cod != nil)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
}

func TestAStatementThatIsNotWellFormedIsRefusedBeforeAnythingIsLookedUp(t *testing.T) {
	e := newEnv(t).sub(t)
	ok := model.CODEntry{Tracking: "T1", Amount: 10}
	tomorrow := time.Now().In(time.FixedZone("ICT", 7*3600)).AddDate(0, 0, 1).Format(time.DateOnly)
	for name, mod := range map[string]func(*model.CODStatement){
		"carrier":              func(s *model.CODStatement) { s.Carrier = "DHL" },
		"reference":            func(s *model.CODStatement) { s.Ref = "a b" },
		"period order":         func(s *model.CODStatement) { s.Start, s.End = "2026-10-31", "2026-10-01" },
		"period length":        func(s *model.CODStatement) { s.Start, s.End = "2026-01-01", "2026-10-01" },
		"period in the future": func(s *model.CODStatement) { s.End = tomorrow },
		"date":                 func(s *model.CODStatement) { s.Start = "2026-1-1" },
		"no lines":             func(s *model.CODStatement) { s.Lines, s.Total = nil, 0 },
		"total":                func(s *model.CODStatement) { s.Total++ },
		"tracking":             func(s *model.CODStatement) { s.Lines = []model.CODEntry{{Tracking: "a b", Amount: 10}} },
		"zero amount":          func(s *model.CODStatement) { s.Lines, s.Total = []model.CODEntry{{Tracking: "T1"}}, 0 },
	} {
		st := statement("BK", ok)
		mod(&st)
		if _, err := e.svc.ImportCODStatement(ctx, uuid.New(), st); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAStatementConflictIsNotUnavailable(t *testing.T) {
	e := newEnv(t).sub(t)
	a, code := e.delivered("COD")
	e.pay.codErr = model.ErrStatementConflict
	if _, err := e.svc.ImportCODStatement(ctx, uuid.New(), statement("BK3", model.CODEntry{Tracking: code, Amount: a.Total})); !errors.Is(err, model.ErrStatementConflict) {
		t.Errorf("%v", err)
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestTheCODJobNamesTheOrdersDeliveredAWeekAgoWhoseCashWasNotCollected(t *testing.T) {
	e := newEnv(t).sub(t)
	aged := func(days int, status string) string {
		o, _ := e.delivered("COD")
		e.exec(`UPDATE orders SET delivered_at = now() - make_interval(days => $2) WHERE id = $1`, o.ID, days)
		e.pay.status[o.ID] = status
		return o.Number
	}
	open, recent, collected, old := aged(8, "PENDING_COD"), aged(3, "PENDING_COD"), aged(8, "COD_COLLECTED"), aged(91, "PENDING_COD")
	unasked, _ := e.delivered("COD") // payment has no answer for this one
	e.exec(`UPDATE orders SET delivered_at = now() - interval '9 days' WHERE id = $1`, unasked.ID)
	delete(e.pay.ids, unasked.ID)

	logs := &lockedBuffer{}
	svc := service.New(repository.NewOrder(e.pool), e.cat, addressFake{}, e.pay, slog.New(slog.NewTextHandler(logs, nil)), model.DefaultTunables)
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { svc.RunCODAging(runCtx); close(done) }()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(logs.String(), "cod cash not collected") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	stop()
	<-done
	out := logs.String()
	if !strings.Contains(out, open) || strings.Contains(out, recent) || strings.Contains(out, collected) || strings.Contains(out, old) || strings.Contains(out, unasked.Number) {
		t.Errorf("the job logged:\n%s", out)
	}
	if !strings.Contains(out, "failed=1") {
		t.Errorf("an order payment did not answer for was not counted as failed:\n%s", out)
	}
}
