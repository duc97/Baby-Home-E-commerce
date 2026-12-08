package repository_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// date is the YYYY-MM-DD of n days from now.
func date(n int) string {
	return time.Now().In(time.FixedZone("ICT", 7*3600)).AddDate(0, 0, n).Format("2006-01-02")
}

func (f *admFx) noMismatch() {
	f.t.Helper()
	if ms, err := f.inv.Reconcile(context.Background()); err != nil || len(ms) > 0 {
		f.t.Errorf("reconcile: %v, %+v", err, ms)
	}
}

func (f *admFx) lotID(code string) string {
	return f.str(`SELECT id::text FROM inventory_lots WHERE lot_code = $1`, code)
}

// lotOnHand is read straight into an int32, the type a count is made in.
func (f *admFx) lotOnHand(lot string) (n int32) {
	f.t.Helper()
	if err := f.admin.QueryRow(context.Background(), `SELECT on_hand FROM inventory_lots WHERE id = $1`, lot).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *admFx) onHand(sku string) int {
	return f.count(`SELECT on_hand FROM inventory WHERE sku_id = $1`, sku)
}

func TestAdminReceiveStockBooksLotsAndKeepsTheInvariants(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	sku := f.skuByCode(f.live(), "F").ID
	soon, later := date(30), date(90)
	rid := uuid.NewString()

	got, err := f.svc.ReceiveStock(ctx, f.actor, rid, "supplier A", []model.ReceiptLine{{SkuID: sku, LotCode: "L-LATE", ExpiresOn: later, Qty: 40}, {SkuID: sku, LotCode: "L-SOON", ExpiresOn: soon, Qty: 10}})
	if err != nil || len(got) != 1 || got[0].OnHand != 50 || got[0].Reserved != 0 || len(got[0].Lots) != 2 || got[0].Lots[0].Code != "L-SOON" || got[0].Lots[0].OnHand != 10 || got[0].Lots[0].ExpiresOn != soon {
		t.Fatalf("receipt: %v, %+v", err, got)
	}
	if n := f.count(`SELECT count(*) FROM inventory_movements WHERE reason = 'PURCHASE_RECEIPT' AND ref_id = $1 AND created_by = $2 AND note = 'supplier A' AND delta > 0`, rid, f.actor); n != 2 {
		t.Errorf("%d movements, want 2", n)
	}
	if n := f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'inventory.receipt' AND entity_id = $1 AND actor_user_id = $2`, rid, f.actor); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
	f.noMismatch()

	// The next sale takes the lot that expires first.
	order := uuid.NewString()
	if err := f.inv.Reserve(ctx, order, []model.StockLine{{SkuID: sku, Qty: 12}}); err != nil {
		t.Fatal(err)
	}
	if err := f.inv.Commit(ctx, order); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT on_hand FROM inventory_lots WHERE lot_code = 'L-SOON'`) != 0 || f.count(`SELECT on_hand FROM inventory_lots WHERE lot_code = 'L-LATE'`) != 38 {
		t.Error("FEFO did not take the earlier lot first")
	}

	// More of a lot already there adds to it; the same lot number with another expiry is refused and leaves nothing.
	if got, err = f.svc.ReceiveStock(ctx, f.actor, uuid.NewString(), "", []model.ReceiptLine{{SkuID: sku, LotCode: "L-LATE", ExpiresOn: later, Qty: 5}}); err != nil || got[0].OnHand != 43 {
		t.Fatalf("more of a lot: %v, %+v", err, got)
	}
	bad := uuid.NewString()
	_, err = f.svc.ReceiveStock(ctx, f.actor, bad, "", []model.ReceiptLine{{SkuID: sku, LotCode: "L-LATE", ExpiresOn: soon, Qty: 1}})
	is(t, "another expiry", err, model.ErrLotExpiryMismatch)
	if f.onHand(sku) != 43 || f.count(`SELECT count(*) FROM inventory_movements WHERE ref_id = $1`, bad) != 0 {
		t.Error("a refused receipt left a trace")
	}
	f.noMismatch()

	// An unknown SKU has no stock to receive into, and the stock view of an unknown product is not found.
	if _, err := f.svc.ReceiveStock(ctx, f.actor, uuid.NewString(), "", []model.ReceiptLine{{SkuID: uuid.NewString(), LotCode: "X", Qty: 1}}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("unknown SKU: %v", err)
	}
	if _, err := f.svc.GetProductStock(ctx, uuid.NewString()); err == nil || err.Error() != model.ErrNotFound.Error() {
		t.Errorf("stock of an unknown product: %v", err)
	}
	_, err = f.svc.ReceiveStock(ctx, uuid.Nil, uuid.NewString(), "", []model.ReceiptLine{{SkuID: sku, LotCode: "Z", Qty: 1}})
	isErr(t, "nil actor", err, model.ErrUnauthenticated)
}

func isErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: %v, want %v", what, err, want)
	}
}

func TestAdminReceiveStockOfAComboIsRefusedAndTheViewListsSkusWithoutStock(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.live(func(n *model.NewProduct) { n.Options = []model.OptionInput{opt("Size", "Cỡ", "S", "M")} })
	s1, s2 := f.skuByCode(p, "F-1").ID, f.skuByCode(p, "F-2").ID
	if _, err := f.svc.ReceiveStock(ctx, f.actor, uuid.NewString(), "", []model.ReceiptLine{{SkuID: s1, LotCode: "A", Qty: 3}}); err != nil {
		t.Fatal(err)
	}
	view, err := f.svc.GetProductStock(ctx, p.ID)
	if err != nil || len(view) != 2 || view[0].SkuID != s1 || view[0].OnHand != 3 || view[1].SkuID != s2 || view[1].OnHand != 0 || len(view[1].Lots) != 0 {
		t.Fatalf("view: %v, %+v", err, view)
	}
	holder := f.create(func(n *model.NewProduct) {
		n.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr("H")}
		n.CodePrefix = "H"
	})
	combo, err := f.svc.CreateBundle(ctx, f.actor, holder.ID, holder.Version, model.NewBundle{Code: "C", Price: 1000, WeightGrams: 10, Components: []model.BundleComponent{{SkuID: s1, Qty: 1}, {SkuID: s2, Qty: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ReceiveStock(ctx, f.actor, uuid.NewString(), "", []model.ReceiptLine{{SkuID: f.skuByCode(combo, "C").ID, LotCode: "A", Qty: 1}}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("stock for a combo: %v", err)
	}
}

func TestAdminReceiveStockRepeatsAreSafeAndReusedIdsAreRefused(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	sku := f.skuByCode(f.live(), "F").ID
	later := date(90)
	line := func(code string, qty int32) model.ReceiptLine {
		return model.ReceiptLine{SkuID: sku, LotCode: code, ExpiresOn: later, Qty: qty}
	}
	rid := uuid.NewString()
	if _, err := f.svc.ReceiveStock(ctx, f.actor, rid, "", []model.ReceiptLine{line("A", 10)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ReceiveStock(ctx, f.actor, rid, "", []model.ReceiptLine{line("A", 10)}); err != nil || f.onHand(sku) != 10 ||
		f.count(`SELECT count(*) FROM inventory_movements WHERE ref_id = $1`, rid) != 1 || f.count(`SELECT count(*) FROM admin_audit_log WHERE entity_id = $1`, rid) != 1 {
		t.Fatalf("a repeat booked again: %v, on hand %d", err, f.onHand(sku))
	}
	for name, lines := range map[string][]model.ReceiptLine{
		"other qty": {line("A", 11)}, "an added line": {line("A", 10), line("B", 1)}, "other lot": {line("B", 10)},
	} {
		_, err := f.svc.ReceiveStock(ctx, f.actor, rid, "", lines)
		is(t, name, err, model.ErrStockRefReused)
	}
	if f.onHand(sku) != 10 {
		t.Errorf("a refused reuse changed the stock to %d", f.onHand(sku))
	}

	// The same receipt sent at once books once.
	rid = uuid.NewString()
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			_, err := f.svc.ReceiveStock(ctx, f.actor, rid, "", []model.ReceiptLine{line("C", 7)})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("a concurrent repeat: %v", err)
		}
	}
	if f.onHand(sku) != 17 || f.count(`SELECT on_hand FROM inventory_lots WHERE lot_code = 'C'`) != 7 {
		t.Errorf("stock %d, want 17 with the lot at 7", f.onHand(sku))
	}
	f.noMismatch()
}

func TestAdminAdjustStock(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	sku := f.skuByCode(f.live(), "F").ID
	if _, err := f.svc.ReceiveStock(ctx, f.actor, uuid.NewString(), "", []model.ReceiptLine{{SkuID: sku, LotCode: "A", ExpiresOn: date(90), Qty: 10}}); err != nil {
		t.Fatal(err)
	}
	lot := f.lotID("A")
	count := func(id string, counted, expected int32) ([]model.SkuStock, error) {
		return f.svc.AdjustStock(ctx, f.actor, id, "count", []model.StockCount{{LotID: lot, Counted: counted, Expected: expected}})
	}

	aid := uuid.NewString()
	got, err := count(aid, 7, 10)
	if err != nil || got[0].OnHand != 7 || got[0].Lots[0].OnHand != 7 {
		t.Fatalf("count down: %v, %+v", err, got)
	}
	if f.count(`SELECT count(*) FROM inventory_movements WHERE reason = 'ADJUSTMENT' AND ref_id = $1 AND delta = -3 AND created_by = $2`, aid, f.actor) != 1 ||
		f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'inventory.adjustment' AND entity_id = $1 AND actor_user_id = $2`, aid, f.actor) != 1 {
		t.Error("no movement or audit row for the count")
	}
	if _, err = count(aid, 7, 10); err != nil || f.onHand(sku) != 7 || f.count(`SELECT count(*) FROM inventory_movements WHERE ref_id = $1`, aid) != 1 { // a repeat, though 10 is no longer what is on hand
		t.Errorf("a repeat of the count: %v, on hand %d", err, f.onHand(sku))
	}
	_, err = count(aid, 8, 10)
	is(t, "the id with another count", err, model.ErrStockRefReused)

	_, err = count(uuid.NewString(), 5, 10) // counted from 10 while 7 are there
	is(t, "stale count", err, model.ErrStockChanged)
	if f.onHand(sku) != 7 {
		t.Error("a stale count changed the stock")
	}
	if got, err = count(uuid.NewString(), 12, 7); err != nil || got[0].OnHand != 12 {
		t.Fatalf("count up: %v, %+v", err, got)
	}

	// Orders hold 6: a count below that is refused whole, a count at that is not.
	if err := f.inv.Reserve(ctx, uuid.NewString(), []model.StockLine{{SkuID: sku, Qty: 6}}); err != nil {
		t.Fatal(err)
	}
	below := uuid.NewString()
	_, err = count(below, 5, 12)
	is(t, "below reserved", err, model.ErrBelowReserved)
	if f.onHand(sku) != 12 || f.count(`SELECT count(*) FROM inventory_movements WHERE ref_id = $1`, below) != 0 || f.count(`SELECT on_hand FROM inventory_lots WHERE id = $1`, lot) != 12 {
		t.Error("a refused count left a trace")
	}
	if got, err = count(uuid.NewString(), 6, 12); err != nil || got[0].OnHand != 6 || got[0].Reserved != 6 {
		t.Fatalf("count down to the reserved: %v, %+v", err, got)
	}

	// Nothing counted differently books nothing; an unknown lot is not found.
	noop := uuid.NewString()
	if _, err = count(noop, 6, 6); err != nil || f.count(`SELECT count(*) FROM admin_audit_log WHERE entity_id = $1`, noop) != 0 {
		t.Errorf("a count that changes nothing: %v", err)
	}
	if _, err = f.svc.AdjustStock(ctx, f.actor, uuid.NewString(), "", []model.StockCount{{LotID: uuid.NewString(), Counted: 1, Expected: 1}}); err == nil || err.Error() != model.ErrNotFound.Error() {
		t.Errorf("an unknown lot: %v", err)
	}
	f.noMismatch()
	_, err = f.svc.AdjustStock(ctx, uuid.Nil, uuid.NewString(), "", []model.StockCount{{LotID: lot, Counted: 1, Expected: 6}})
	isErr(t, "nil actor", err, model.ErrUnauthenticated)
}

// What orders hold is counted against the stock that can still be sold (unexpired lots), not against on_hand: a count that lowers
// the sellable stock under what is held would make the held orders fail at Commit.
func TestAdminAdjustStockKeepsWhatIsHeldSellable(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	sku := f.skuByCode(f.live(), "F").ID
	if _, err := f.svc.ReceiveStock(ctx, f.actor, uuid.NewString(), "", []model.ReceiptLine{
		{SkuID: sku, LotCode: "A", ExpiresOn: date(90), Qty: 5}, {SkuID: sku, LotCode: "B", ExpiresOn: date(90), Qty: 10},
	}); err != nil {
		t.Fatal(err)
	}
	a, b := f.lotID("A"), f.lotID("B")
	if err := f.inv.Reserve(ctx, uuid.NewString(), []model.StockLine{{SkuID: sku, Qty: 5}}); err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE inventory_lots SET expires_on = (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date - 1 WHERE id = $1`, b) // 10 expired, 5 sellable, 5 held
	count := func(lot string, counted, expected int32) error {
		_, err := f.svc.AdjustStock(ctx, f.actor, uuid.NewString(), "", []model.StockCount{{LotID: lot, Counted: counted, Expected: expected}})
		return err
	}

	err := count(a, 3, 5) // on_hand 13 would stay above the 5 held, but only 3 can be sold
	is(t, "sellable stock below what is held", err, model.ErrBelowReserved)
	if f.lotOnHand(a) != 5 {
		t.Error("a refused count changed the lot")
	}
	if err := count(a, 5, 5); err != nil { // counting nothing differently is fine
		t.Errorf("a count that changes nothing: %v", err)
	}

	// Expired stock is not sellable, so counting it down never lowers what can be sold, even when a lot that expired overnight
	// has already left less than what is held: that must not block every count.
	f.exec(`UPDATE inventory_lots SET expires_on = (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date - 1 WHERE id = $1`, a)
	if err := count(b, 8, 10); err != nil {
		t.Errorf("count down of an expired lot while the sellable stock is already below what is held: %v", err)
	}
	f.noMismatch()
}

// Receipts, counts, reservations and commits of the same SKU all start by locking its inventory row (§2.4): none of them deadlocks.
func TestAdminStockWritesDoNotDeadlockWithSales(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	sku := f.skuByCode(f.live(), "F").ID
	if _, err := f.svc.ReceiveStock(ctx, f.actor, uuid.NewString(), "", []model.ReceiptLine{{SkuID: sku, LotCode: "BASE", ExpiresOn: date(90), Qty: 100}}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := range 10 {
		wg.Go(func() {
			_, err := f.svc.ReceiveStock(ctx, f.actor, uuid.NewString(), "", []model.ReceiptLine{{SkuID: sku, LotCode: fmt.Sprintf("R%d", i), ExpiresOn: date(60 + i), Qty: 5}})
			errs <- err
		})
		wg.Go(func() {
			order := uuid.NewString()
			err := f.inv.Reserve(ctx, order, []model.StockLine{{SkuID: sku, Qty: 1}})
			if err == nil {
				err = f.inv.Commit(ctx, order)
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("a stock write failed: %v", err)
		}
	}
	if f.onHand(sku) != 100+50-10 {
		t.Errorf("stock %d, want 140", f.onHand(sku))
	}
	f.noMismatch()
}

// §2.4: a stock write starts by locking the inventory rows of its SKUs. Someone holding the row (a sale in flight)
// makes the write wait, before it touches a lot.
func TestAdminStockWritesWaitForTheInventoryRow(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	sku := f.skuByCode(f.live(), "F").ID
	if _, err := f.svc.ReceiveStock(ctx, f.actor, uuid.NewString(), "", []model.ReceiptLine{{SkuID: sku, LotCode: "A", ExpiresOn: date(90), Qty: 10}}); err != nil {
		t.Fatal(err)
	}
	lot := f.lotID("A")
	for _, tc := range []struct {
		name  string
		write func() error
	}{
		{"receipt", func() error {
			_, err := f.svc.ReceiveStock(ctx, f.actor, uuid.NewString(), "", []model.ReceiptLine{{SkuID: sku, LotCode: "A", ExpiresOn: date(90), Qty: 1}})
			return err
		}},
		{"count", func() error {
			_, err := f.svc.AdjustStock(ctx, f.actor, uuid.NewString(), "", []model.StockCount{{LotID: lot, Counted: 12, Expected: f.lotOnHand(lot)}})
			return err
		}},
	} {
		name, write := tc.name, tc.write
		tx, err := f.admin.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, `SELECT 1 FROM inventory WHERE sku_id = $1 FOR UPDATE`, sku); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- write() }()
		select {
		case err := <-done:
			t.Errorf("%s did not wait for the inventory row: %v", name, err)
		case <-time.After(300 * time.Millisecond):
		}
		// Waiting on the inventory row it has not locked a lot yet: a sale holding a lot and wanting the row would otherwise deadlock with it.
		if _, err := f.admin.Exec(ctx, `SELECT 1 FROM inventory_lots WHERE id = $1 FOR UPDATE NOWAIT`, lot); err != nil {
			t.Errorf("%s locked a lot before the inventory row: %v", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Errorf("%s after the lock was released: %v", name, err)
		}
	}
	f.noMismatch()
}

func TestAdminStockGuardsFromReview(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	sku := f.skuByCode(f.live(), "F").ID
	other := f.skuByCode(f.live(func(n *model.NewProduct) {
		n.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr("Other")}
		n.CodePrefix = "G"
	}), "G").ID
	line := func(s string) model.ReceiptLine {
		return model.ReceiptLine{SkuID: s, LotCode: "A", ExpiresOn: date(90), Qty: 5}
	}

	// The same id on two different SKUs, at once, books one of them: the id covers one receipt.
	rid := uuid.NewString()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, s := range []string{sku, other} {
		wg.Go(func() {
			_, err := f.svc.ReceiveStock(ctx, f.actor, rid, "", []model.ReceiptLine{line(s)})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	var ok, reused int
	for err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, model.ErrStockRefReused):
			reused++
		default:
			t.Errorf("unexpected: %v", err)
		}
	}
	if ok != 1 || reused != 1 || f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'inventory.receipt' AND entity_id = $1`, rid) != 1 {
		t.Errorf("one id on two SKUs: %d booked, %d refused", ok, reused)
	}

	// What makes that hold: calls with one id queue on a lock of their own, before any inventory row.
	held := uuid.NewString()
	tx, err := f.admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('PURCHASE_RECEIPT' || $1::text, 0))`, held); err != nil {
		t.Fatal(err)
	}
	waiting := make(chan error, 1)
	go func() {
		_, err := f.svc.ReceiveStock(ctx, f.actor, held, "", []model.ReceiptLine{{SkuID: other, LotCode: "H", ExpiresOn: date(90), Qty: 1}})
		waiting <- err
	}()
	waited := true
	select {
	case <-waiting:
		waited = false
		t.Error("a receipt did not wait for its id's lock")
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if waited {
		if err := <-waiting; err != nil {
			t.Errorf("after the id's lock was released: %v", err)
		}
	}

	sku = f.str(`SELECT sku_id::text FROM inventory_lots WHERE lot_code = 'A'`) // the one that won
	// The same id with another expiry is not a repeat.
	moved := line(sku)
	moved.ExpiresOn = date(120)
	if _, err := f.svc.ReceiveStock(ctx, f.actor, rid, "", []model.ReceiptLine{moved}); err == nil {
		t.Error("a receipt id repeated with another expiry was accepted")
	}

	// An expired lot is not counted up (down is fine).
	lot := f.lotID("A")
	f.exec(`UPDATE inventory_lots SET expires_on = (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date - 1 WHERE id = $1`, lot)
	onHand := f.lotOnHand(lot)
	if _, err := f.svc.AdjustStock(ctx, f.actor, uuid.NewString(), "", []model.StockCount{{LotID: lot, Counted: onHand + 1, Expected: onHand}}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("count up of an expired lot: %v", err)
	}
	if _, err := f.svc.AdjustStock(ctx, f.actor, uuid.NewString(), "", []model.StockCount{{LotID: lot, Counted: onHand - 1, Expected: onHand}}); err != nil {
		t.Errorf("count down of an expired lot: %v", err)
	}

	// A sum past int32 is a refusal, not an internal error.
	f.exec(`UPDATE inventory_lots SET expires_on = NULL, on_hand = 2147483000 WHERE id = $1`, lot)
	f.exec(`UPDATE inventory SET on_hand = 2147483000 WHERE sku_id = $1`, sku)
	if _, err := f.svc.ReceiveStock(ctx, f.actor, uuid.NewString(), "", []model.ReceiptLine{{SkuID: sku, LotCode: "A", Qty: 1000}}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("overflow: %v", err)
	}
}
