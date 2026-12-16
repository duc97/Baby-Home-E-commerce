package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

// live is a product without axes (one SKU, "F" at 100000) that is on sale.
func (f *admFx) live(mod ...func(*model.NewProduct)) model.AdminProduct {
	f.t.Helper()
	p := f.create(mod...)
	p, err := f.svc.SetProductStatus(context.Background(), f.actor, p.ID, p.Version, model.ProductActive)
	if err != nil {
		f.t.Fatalf("activate: %v", err)
	}
	return p
}

func (f *admFx) listing(pid string) (n int64) {
	f.t.Helper()
	if err := f.admin.QueryRow(context.Background(), `SELECT listing_price FROM products WHERE id = $1`, pid).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func TestAdminSetSkuPriceLeavesHistoryEventListingAndAudit(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.live()
	sku := f.skuByCode(p, "F")
	other := f.live(func(n *model.NewProduct) {
		n.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr("Other")}
		n.CodePrefix = "G"
	})
	f.rec.reset()

	got, err := f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, p.Version, model.PriceChange{Price: 120000, CompareAt: 150000})
	if err != nil || got.Version != p.Version+1 || got.ListingPrice != 120000 || f.listing(p.ID) != 120000 {
		t.Fatalf("set price: %v, %+v", err, got)
	}
	if n := f.count(`SELECT count(*) FROM sku_price_history WHERE sku_id = $1 AND old_price = 100000 AND new_price = 120000 AND changed_by = $2`, sku.ID, f.actor); n != 1 {
		t.Errorf("%d history rows, want 1", n)
	}
	var payload []byte
	var typ string
	if err := f.admin.QueryRow(ctx, `SELECT event_type, payload FROM outbox WHERE aggregate_type = 'sku' AND aggregate_id = $1`, sku.ID).Scan(&typ, &payload); err != nil {
		t.Fatalf("outbox row: %v", err)
	}
	var ev eventsv1.PriceChanged
	if err := proto.Unmarshal(payload, &ev); err != nil || typ != "catalog.price_changed" || ev.SkuId != sku.ID || ev.ProductId != p.ID || ev.OldPriceVnd != 100000 || ev.NewPriceVnd != 120000 || ev.EventId == "" {
		t.Errorf("event %s %v: %v", typ, &ev, err)
	}
	if n := f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'sku.price' AND entity_id = $1 AND actor_user_id = $2 AND after->>'product_id' = $3`, sku.ID, f.actor, p.ID); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
	if len(f.rec.ids) == 0 || f.rec.ids[0] != p.ID {
		t.Errorf("the product page was not dropped from the cache: %v", f.rec.ids)
	}

	// Only the compare-at price: no history, no event. The same values: no version, no audit, nothing.
	got, err = f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, got.Version, model.PriceChange{Price: 120000, CompareAt: 200000})
	if err != nil || f.count(`SELECT count(*) FROM sku_price_history`) != 1 || f.count(`SELECT count(*) FROM outbox WHERE event_type = 'catalog.price_changed'`) != 1 {
		t.Fatalf("compare-at only: %v", err)
	}
	same, err := f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, got.Version, model.PriceChange{Price: 120000, CompareAt: 200000})
	if err != nil || same.Version != got.Version || f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'sku.price'`) != 2 {
		t.Errorf("an unchanged price: %v, version %d want %d", err, same.Version, got.Version)
	}

	// More than half up needs a confirmation; the refusal leaves nothing behind (a drop of more than half is TestAdminPriceDropNeedsASecondAdmin).
	_, err = f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, got.Version, model.PriceChange{Price: 180001})
	is(t, "large change", err, model.ErrLargePriceChange)
	if f.count(`SELECT count(*) FROM sku_price_history`) != 1 || f.listing(p.ID) != 120000 {
		t.Error("a refused change left a trace")
	}
	for _, edge := range []int64{180000, 90000} { // exactly +50% and then exactly -50% pass without confirmation
		if got, err = f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, got.Version, model.PriceChange{Price: edge}); err != nil {
			t.Fatalf("a change to exactly %d: %v", edge, err)
		}
	}
	if got, err = f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, got.Version, model.PriceChange{Price: 200000, Confirm: true}); err != nil || got.ListingPrice != 200000 {
		t.Errorf("confirmed large change: %v, %+v", err, got)
	}

	_, err = f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, p.Version, model.PriceChange{Price: 21000}) // the version read before
	is(t, "stale version", err, model.ErrVersionConflict)
	if _, err = f.svc.SetSkuPrice(ctx, f.actor, other.ID, sku.ID, other.Version, model.PriceChange{Price: 21000}); err == nil || err.Error() != model.ErrNotFound.Error() {
		t.Errorf("another product's SKU: %v, want not found", err)
	}
	_, err = f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, got.Version, model.PriceChange{Price: 19000, CompareAt: 19000}) // CHECK, not a reason
	if err == nil {
		t.Error("compare-at not above the price was accepted")
	}
}

func TestAdminPriceDropNeedsASecondAdmin(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.live()
	sku := f.skuByCode(p, "F") // 100000
	second := uuid.New()
	status := func(id string) string {
		var s string
		if err := f.admin.QueryRow(ctx, `SELECT status FROM pending_price_changes WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	file := func(version int32, price int64) string {
		got, err := f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, version, model.PriceChange{Price: price, Confirm: true}) // Confirm does not skip the approval
		if err != nil || got.PendingID == "" || got.Version != version {
			t.Fatalf("a drop of more than half: %v, %+v", err, got)
		}
		return got.PendingID
	}

	id := file(p.Version, 49999)
	if f.listing(p.ID) != 100000 || f.count(`SELECT count(*) FROM sku_price_history`) != 0 {
		t.Fatal("a filed drop changed the price")
	}
	if n := f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'price.request' AND entity_id = $1 AND actor_user_id = $2`, id, f.actor); n != 1 {
		t.Errorf("%d request audit rows", n)
	}
	if list, err := f.svc.PendingPrices(ctx); err != nil || len(list) != 1 || list[0].Price != 49999 {
		t.Errorf("PendingPrices = %+v, %v", list, err)
	}
	if _, err := f.svc.ApprovePrice(ctx, f.actor, id); !errors.Is(err, model.ErrOwnRequest) {
		t.Errorf("self-approval: %v", err)
	}
	if err := f.svc.RejectPrice(ctx, f.actor, id); !errors.Is(err, model.ErrOwnRequest) {
		t.Errorf("self-rejection: %v", err)
	}
	got, err := f.svc.ApprovePrice(ctx, second, id)
	if err != nil || got.ListingPrice != 49999 || status(id) != "EXECUTED" {
		t.Fatalf("approval: %v, %+v", err, got)
	}
	if n := f.count(`SELECT count(*) FROM sku_price_history WHERE new_price = 49999 AND changed_by = $1`, second); n != 1 {
		t.Errorf("%d history rows by the approver", n)
	}
	if _, err := f.svc.ApprovePrice(ctx, second, id); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a second approval: %v", err)
	}

	// The product changed since the request: refused, and the request stays open.
	id = file(got.Version, 20000)
	if _, err := f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, got.Version, model.PriceChange{Price: 49999, CompareAt: 90000}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ApprovePrice(ctx, second, id); !errors.Is(err, model.ErrVersionConflict) || status(id) != "PENDING" {
		t.Errorf("a changed product: %v, %s", err, status(id))
	}
	if err := f.svc.RejectPrice(ctx, second, id); err != nil || status(id) != "REJECTED" {
		t.Errorf("rejection: %v, %s", err, status(id))
	}

	// Expired.
	cur, _ := f.svc.GetProduct(ctx, p.ID)
	id = file(cur.Version, 20000)
	f.exec(`UPDATE pending_price_changes SET expires_at = now() - interval '1 second' WHERE id = $1`, id)
	if _, err := f.svc.ApprovePrice(ctx, second, id); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("an expired request: %v", err)
	}
}

func TestVoidPendingByClosesOnlyThatUsersOpenRequests(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.live()
	sku := f.skuByCode(p, "F") // 100000
	got, err := f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, p.Version, model.PriceChange{Price: 20000})
	if err != nil || got.PendingID == "" {
		t.Fatalf("filing: %v, %+v", err, got)
	}
	other := uuid.New()
	f.exec(`INSERT INTO pending_price_changes (id, product_id, sku_id, version, price, requested_by) VALUES ($1, $2, $3, $4, 10000, $5)`, uuid.NewString(), p.ID, sku.ID, p.Version, other)
	void := func(user uuid.UUID, upTo time.Time) {
		t.Helper()
		pool := f.appPool("")
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return repository.NewAdmin(pool, f.rec).VoidPendingBy(ctx, tx, user.String(), upTo)
		}); err != nil {
			t.Fatal(err)
		}
	}
	void(f.actor, time.Now().Add(-time.Hour)) // before the request was filed: nothing
	if n := f.count(`SELECT count(*) FROM pending_price_changes WHERE status = 'VOIDED'`); n != 0 {
		t.Fatalf("%d voided by an event older than the request", n)
	}
	void(f.actor, time.Now().Add(time.Minute))
	void(f.actor, time.Now().Add(time.Minute)) // a repeat changes nothing
	if n := f.count(`SELECT count(*) FROM pending_price_changes WHERE status = 'VOIDED'`); n != 1 {
		t.Errorf("%d voided, want only %s's one", n, f.actor)
	}
	if n := f.count(`SELECT count(*) FROM pending_price_changes WHERE status = 'PENDING' AND requested_by = $1`, other); n != 1 {
		t.Error("another user's request was voided")
	}
	if _, err := f.svc.ApprovePrice(ctx, uuid.New(), got.PendingID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("approving a voided request: %v", err)
	}
	if n := f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'price.void' AND actor_user_id = $1`, f.actor); n != 1 {
		t.Errorf("%d void audit rows", n)
	}
}

func TestAdminRepeatedDropsAreMeasuredFromTheWeeksHigh(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.live()
	sku := f.skuByCode(p, "F") // 100000
	got, err := f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, p.Version, model.PriceChange{Price: 50000})
	if err != nil || got.PendingID != "" {
		t.Fatalf("a drop of exactly half: %v, %+v", err, got)
	}
	got, err = f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, got.Version, model.PriceChange{Price: 40000})
	if err != nil || got.PendingID == "" {
		t.Fatalf("a second cut that leaves 40%% of the week's high needs approval: %v, %+v", err, got)
	}
	if _, err = f.svc.CreatePriceSchedule(ctx, f.actor, p.ID, sku.ID, got.Version, model.Campaign{Price: 20000, Start: time.Now(), End: time.Now().Add(time.Hour)}); err == nil {
		t.Error("a campaign more than half off was accepted")
	}
}

func TestAdminSetSkuPriceIsAtomicWithItsEvent(t *testing.T) {
	f := newAdmFx(t)
	p := f.live()
	sku := f.skuByCode(p, "F")
	f.exec(`ALTER TABLE outbox ADD CONSTRAINT outbox_refuse_check CHECK (false) NOT VALID`) // no new event can be written (the rows the fixture made stay)
	if _, err := f.svc.SetSkuPrice(context.Background(), f.actor, p.ID, sku.ID, p.Version, model.PriceChange{Price: 110000}); err == nil {
		t.Fatal("the price changed although its event could not be written")
	}
	if f.str(`SELECT price::text FROM skus WHERE id = $1`, sku.ID) != "100000" || f.count(`SELECT count(*) FROM sku_price_history`) != 0 ||
		f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'sku.price'`) != 0 || f.str(`SELECT version::text FROM products WHERE id = $1`, p.ID) != "1" {
		t.Error("a failed event left the price, history, audit or version changed")
	}
}

func TestAdminPriceSchedules(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.live()
	sku := f.skuByCode(p, "F")
	other := f.live(func(n *model.NewProduct) {
		n.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr("Other")}
		n.CodePrefix = "G"
	})
	now := time.Now()
	camp := func(price int64, from, to time.Duration) model.Campaign {
		return model.Campaign{Price: price, Start: now.Add(from), End: now.Add(to)}
	}

	// A running schedule lowers the listing price at once and is listed.
	got, err := f.svc.CreatePriceSchedule(ctx, f.actor, p.ID, sku.ID, p.Version, camp(60000, 0, 2*time.Hour))
	if err != nil || got.ListingPrice != 60000 || len(got.Schedules) != 1 || got.Schedules[0].Source != "CAMPAIGN" || got.Schedules[0].Price != 60000 {
		t.Fatalf("running schedule: %v, %+v", err, got)
	}
	running := got.Schedules[0].ID
	if f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'price_schedule.create' AND entity_id = $1 AND actor_user_id = $2`, running, f.actor) != 1 {
		t.Error("no audit row for the schedule")
	}
	_, err = f.svc.CreatePriceSchedule(ctx, f.actor, p.ID, sku.ID, got.Version, camp(50000, time.Hour, 3*time.Hour))
	is(t, "overlap", err, model.ErrScheduleOverlap)
	if _, err = f.svc.CreatePriceSchedule(ctx, f.actor, p.ID, sku.ID, got.Version, camp(100000, 3*time.Hour, 4*time.Hour)); err == nil {
		t.Error("a campaign price equal to the regular price was accepted")
	}
	if _, err = f.svc.CreatePriceSchedule(ctx, f.actor, other.ID, sku.ID, other.Version, camp(1000, 3*time.Hour, 4*time.Hour)); err == nil || err.Error() != model.ErrNotFound.Error() {
		t.Errorf("another product's SKU: %v, want not found", err)
	}

	// A restricted product cannot have one open, and cannot be flagged while one is.
	_, err = f.svc.UpdateProduct(ctx, f.actor, p.ID, got.Version, model.ProductFields{PromotionRestricted: ptr(true)}, nil)
	is(t, "flag with an open schedule", err, model.ErrActiveSchedules)

	// Ending the running one gives the regular price back at once; a future one is deleted, not ended.
	ended, err := f.svc.EndPriceSchedule(ctx, f.actor, p.ID, sku.ID, running, got.Version)
	if err != nil || ended.ListingPrice != 100000 || len(ended.Schedules) != 0 || f.count(`SELECT count(*) FROM sku_price_schedules WHERE id = $1 AND ends_at <= now()`, running) != 1 {
		t.Fatalf("end running: %v, %+v", err, ended)
	}
	future, err := f.svc.CreatePriceSchedule(ctx, f.actor, p.ID, sku.ID, ended.Version, camp(70000, time.Hour, 2*time.Hour))
	if err != nil || future.ListingPrice != 100000 || len(future.Schedules) != 1 {
		t.Fatalf("future schedule: %v, %+v", err, future)
	}
	if _, err = f.svc.EndPriceSchedule(ctx, f.actor, p.ID, sku.ID, future.Schedules[0].ID, future.Version); err != nil || f.count(`SELECT count(*) FROM sku_price_schedules WHERE id = $1`, future.Schedules[0].ID) != 0 {
		t.Errorf("end future: %v", err)
	}
	// A start a few seconds in the past (the admin's clock) does not collide with the schedule just ended.
	cur, _ := f.svc.GetProduct(ctx, p.ID)
	back, err := f.svc.CreatePriceSchedule(ctx, f.actor, p.ID, sku.ID, cur.Version, camp(65000, -30*time.Second, 30*time.Minute))
	if err != nil || back.ListingPrice != 65000 {
		t.Fatalf("a schedule starting just before an ended one's end: %v, %+v", err, back)
	}
	_, err = f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, back.Version, model.PriceChange{Price: 65000, Confirm: true}) // the campaign would not be below it
	is(t, "price at the campaign's", err, model.ErrScheduleAbovePrice)
	_, err = f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, back.Version, model.PriceChange{Price: 90000})
	if err != nil {
		t.Errorf("a price above the campaign: %v", err)
	}
	cur, _ = f.svc.GetProduct(ctx, p.ID)
	if _, err = f.svc.EndPriceSchedule(ctx, f.actor, p.ID, sku.ID, back.Schedules[0].ID, cur.Version); err != nil {
		t.Fatal(err)
	}
	cur, _ = f.svc.GetProduct(ctx, p.ID)
	if _, err = f.svc.EndPriceSchedule(ctx, f.actor, p.ID, sku.ID, running, cur.Version); err == nil { // already ended
		t.Error("an ended schedule was ended again")
	}
	flash := "0192f5a0-0000-7000-8000-0000000000f1"
	f.exec(`INSERT INTO sku_price_schedules (id, sku_id, price, starts_at, ends_at, source) VALUES ($1, $2, 1000, now() + interval '1 day', now() + interval '2 days', 'FLASH_SALE')`, flash, sku.ID)
	if _, err = f.svc.EndPriceSchedule(ctx, f.actor, p.ID, sku.ID, flash, cur.Version); err == nil {
		t.Error("a FLASH_SALE schedule was ended by an admin")
	}
	f.exec(`DELETE FROM sku_price_schedules WHERE id = $1`, flash)

	// Flagged restricted (no open schedule now): schedules are refused.
	if cur, err = f.svc.UpdateProduct(ctx, f.actor, p.ID, cur.Version, model.ProductFields{PromotionRestricted: ptr(true)}, nil); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.CreatePriceSchedule(ctx, f.actor, p.ID, sku.ID, cur.Version, camp(50000, time.Hour, 2*time.Hour))
	is(t, "restricted product", err, model.ErrPromotionRestricted)
}

func TestAdminBundles(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	named := func(name, prefix string) func(*model.NewProduct) {
		return func(n *model.NewProduct) {
			n.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr(name)}
			n.CodePrefix = prefix
		}
	}
	restricted := func(n *model.NewProduct) { n.Fields.PromotionRestricted = ptr(true) }
	a, b := f.live(named("A", "A")), f.live(named("B", "B"))
	milk := f.live(named("Milk", "M"), restricted)
	draft := f.create(named("Draft", "D"))
	holder := f.create(named("Holder", "H")) // a product without axes: its combo goes here
	skuA, skuB, skuMilk, skuDraft := f.skuByCode(a, "A").ID, f.skuByCode(b, "B").ID, f.skuByCode(milk, "M").ID, f.skuByCode(draft, "D").ID
	bundle := func(code string, parts ...model.BundleComponent) model.NewBundle {
		return model.NewBundle{Code: code, Price: 150000, WeightGrams: 900, Components: parts}
	}
	parts := []model.BundleComponent{{SkuID: skuA, Qty: 2}, {SkuID: skuB, Qty: 1}}

	for name, tc := range map[string]model.NewBundle{
		"a draft component":    bundle("X1", model.BundleComponent{SkuID: skuA, Qty: 1}, model.BundleComponent{SkuID: skuDraft, Qty: 1}),
		"an unknown component": bundle("X2", model.BundleComponent{SkuID: skuA, Qty: 1}, model.BundleComponent{SkuID: "0192f5a0-0000-7000-8000-0000000000aa", Qty: 1}),
	} {
		if _, err := f.svc.CreateBundle(ctx, f.actor, holder.ID, holder.Version, tc); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	_, err := f.svc.CreateBundle(ctx, f.actor, holder.ID, holder.Version, bundle("X3", model.BundleComponent{SkuID: skuA, Qty: 1}, model.BundleComponent{SkuID: skuMilk, Qty: 1}))
	is(t, "restricted component in an unrestricted combo", err, model.ErrBundleRestricted)
	if f.count(`SELECT count(*) FROM skus WHERE product_id = $1`, holder.ID) != 1 {
		t.Error("a refused combo left a SKU")
	}

	got, err := f.svc.CreateBundle(ctx, f.actor, holder.ID, holder.Version, bundle("COMBO", parts...))
	if err != nil {
		t.Fatal(err)
	}
	combo := f.skuByCode(got, "COMBO")
	if !combo.IsBundle || !combo.Active || combo.Price != 150000 || len(combo.Components) != 2 || f.count(`SELECT count(*) FROM bundle_components WHERE bundle_sku_id = $1`, combo.ID) != 2 {
		t.Fatalf("combo %+v", combo)
	}
	if f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'bundle.create' AND entity_id = $1 AND actor_user_id = $2`, combo.ID, f.actor) != 1 {
		t.Error("no audit row")
	}
	if _, err = f.svc.CreateBundle(ctx, f.actor, holder.ID, got.Version, bundle("NESTED", model.BundleComponent{SkuID: combo.ID, Qty: 1}, model.BundleComponent{SkuID: skuB, Qty: 1})); err == nil {
		t.Error("a combo of a combo was accepted")
	}
	withAxes := f.create(named("Axes", "Z"), func(n *model.NewProduct) { n.Options = []model.OptionInput{opt("Size", "Cỡ", "S", "M")} })
	if _, err = f.svc.CreateBundle(ctx, f.actor, withAxes.ID, withAxes.Version, bundle("AX", parts...)); err == nil {
		t.Error("a combo on a product with variant axes was accepted")
	}

	// A combo of restricted parts belongs on a restricted product, and the flags cannot be pulled apart afterwards.
	bank := f.create(named("Bank", "K"), restricted)
	if got, err := f.svc.CreateBundle(ctx, f.actor, bank.ID, bank.Version, bundle("RB", model.BundleComponent{SkuID: skuMilk, Qty: 1}, model.BundleComponent{SkuID: skuA, Qty: 1})); err != nil {
		t.Errorf("restricted combo on a restricted product: %v", err)
	} else {
		_, err = f.svc.UpdateProduct(ctx, f.actor, bank.ID, got.Version, model.ProductFields{PromotionRestricted: ptr(false)}, nil)
		is(t, "unflag a combo that holds a restricted part", err, model.ErrBundleRestricted)
	}
	_, err = f.svc.UpdateProduct(ctx, f.actor, a.ID, a.Version, model.ProductFields{PromotionRestricted: ptr(true)}, nil)
	is(t, "flag a product whose SKU an unrestricted combo sells", err, model.ErrBundleRestricted)

	// A SKU an active combo uses cannot be switched off; once every combo that uses it is off, the usual rules apply.
	switchOff := func(pid, sku string) error {
		cur, err := f.svc.GetProduct(ctx, pid)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.svc.UpdateSku(ctx, f.actor, pid, sku, cur.Version, model.SkuPatch{Active: ptr(false)})
		return err
	}
	is(t, "deactivate a component", switchOff(a.ID, skuA), model.ErrInUseByBundle)
	if err := switchOff(holder.ID, combo.ID); err != nil {
		t.Fatal(err)
	}
	is(t, "deactivate a component of the other combo", switchOff(a.ID, skuA), model.ErrInUseByBundle)
	if err := switchOff(bank.ID, f.skuByCode(f.mustGet(bank.ID), "RB").ID); err != nil {
		t.Fatal(err)
	}
	is(t, "deactivate the last SKU of a live product", switchOff(a.ID, skuA), model.ErrLastActiveSku) // no combo stands in the way now
}

func (f *admFx) mustGet(id string) model.AdminProduct {
	p, err := f.svc.GetProduct(context.Background(), id)
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

// Whatever flips a component's sale state holds its SKU row or its product row; a combo that checked "on sale"
// earlier must wait for it and see the result, not commit beside it.
func TestAdminBundleWaitsForAComponentBeingTakenOffSale(t *testing.T) {
	for name, lock := range map[string]struct{ hold, change string }{
		"deactivating the SKU":  {`SELECT 1 FROM skus WHERE id = $1 FOR NO KEY UPDATE`, `UPDATE skus SET is_active = false WHERE id = $1`},
		"archiving the product": {`SELECT 1 FROM products WHERE id = (SELECT product_id FROM skus WHERE id = $1) FOR NO KEY UPDATE`, `UPDATE products SET status = 'ARCHIVED' WHERE id = (SELECT product_id FROM skus WHERE id = $1)`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAdmFx(t)
			ctx := context.Background()
			named := func(n, prefix string) func(*model.NewProduct) {
				return func(p *model.NewProduct) {
					p.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr(n)}
					p.CodePrefix = prefix
				}
			}
			a, b, holder := f.live(named("A", "A")), f.live(named("B", "B")), f.create(named("H", "H"))
			skuA := f.skuByCode(a, "A").ID
			tx, err := f.admin.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err = tx.Exec(ctx, lock.hold, skuA); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := f.svc.CreateBundle(ctx, f.actor, holder.ID, holder.Version, model.NewBundle{Code: "C", Price: 1000, WeightGrams: 10,
					Components: []model.BundleComponent{{SkuID: skuA, Qty: 1}, {SkuID: f.skuByCode(b, "B").ID, Qty: 1}}})
				done <- err
			}()
			select {
			case err := <-done:
				t.Fatalf("the combo did not wait: %v", err)
			case <-time.After(300 * time.Millisecond):
			}
			if _, err = tx.Exec(ctx, lock.change, skuA); err != nil {
				t.Fatal(err)
			}
			if err = tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-done; !errors.Is(err, model.ErrInvalidArgument) || f.count(`SELECT count(*) FROM skus WHERE is_bundle`) != 0 {
				t.Errorf("a combo was created from a component taken off sale meanwhile: %v", err)
			}
		})
	}
}

// Every admin write takes a product's lock before its SKUs' (bump, then the SKU). A combo must do the same with its components:
// while it waited for a component's product holding that component's SKU, a writer that held the product and wanted the SKU
// (UpdateSku, SetSkuPrice) was a deadlock.
func TestAdminBundleLocksComponentProductsBeforeTheirSkus(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	named := func(n, prefix string) func(*model.NewProduct) {
		return func(p *model.NewProduct) {
			p.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr(n)}
			p.CodePrefix = prefix
		}
	}
	a, b, holder := f.live(named("A", "A")), f.live(named("B", "B")), f.create(named("H", "H"))
	skuA := f.skuByCode(a, "A").ID
	tx, err := f.admin.Begin(ctx) // what UpdateSku does first: hold the component's product
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT 1 FROM products WHERE id = $1 FOR NO KEY UPDATE`, a.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := f.svc.CreateBundle(ctx, f.actor, holder.ID, holder.Version, model.NewBundle{Code: "C", Price: 1000, WeightGrams: 10,
			Components: []model.BundleComponent{{SkuID: skuA, Qty: 1}, {SkuID: f.skuByCode(b, "B").ID, Qty: 1}}})
		done <- err
	}()
	for range 200 { // the combo waits for the product: only then does the writer ask for the SKU
		if f.count(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	skuCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if _, err = tx.Exec(skuCtx, `SELECT 1 FROM skus WHERE id = $1 FOR NO KEY UPDATE`, skuA); err != nil {
		t.Fatalf("the writer that holds the product could not take the SKU (deadlock with the combo): %v", err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Errorf("the combo after the writer finished: %v", err)
	}
}

// A combo cannot be put back on sale with a component off sale, and a component's product cannot leave ACTIVE under an active combo.
func TestAdminBundleStaysConsistentWithItsComponents(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	named := func(n, prefix string) func(*model.NewProduct) {
		return func(p *model.NewProduct) {
			p.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr(n)}
			p.CodePrefix = prefix
		}
	}
	a := f.live(named("A", "A"))
	b := f.live(named("B", "B"))
	holder := f.create(named("H", "H"))
	skuA, skuB := f.skuByCode(a, "A").ID, f.skuByCode(b, "B").ID
	got, err := f.svc.CreateBundle(ctx, f.actor, holder.ID, holder.Version, model.NewBundle{Code: "C", Price: 1000, WeightGrams: 10,
		Components: []model.BundleComponent{{SkuID: skuA, Qty: 1}, {SkuID: skuB, Qty: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	combo := f.skuByCode(got, "C").ID
	_, err = f.svc.SetProductStatus(ctx, f.actor, a.ID, a.Version, model.ProductArchived)
	is(t, "archive a component's product", err, model.ErrInUseByBundle)
	set := func(pid, sku string, on bool) error {
		cur := f.mustGet(pid)
		_, err := f.svc.UpdateSku(ctx, f.actor, pid, sku, cur.Version, model.SkuPatch{Active: ptr(on)})
		return err
	}
	if err := set(holder.ID, combo, false); err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE skus SET is_active = false WHERE id = $1`, skuB) // B goes off sale while the combo is off
	if err := set(holder.ID, combo, true); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a combo with a component off sale went back on sale: %v", err)
	}
	f.exec(`UPDATE skus SET is_active = true WHERE id = $1`, skuB)
	if err := set(holder.ID, combo, true); err != nil {
		t.Errorf("a combo whose components are all on sale: %v", err)
	}
}

// A stricter rise guard (20%) from the tunables refuses a +30% change without a confirmation and leaves nothing behind.
func TestAdminPriceRiseGuardCanBeStricter(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.live()
	sku := f.skuByCode(p, "F") // 100000
	tun := model.DefaultTunables()
	tun.MaxPriceRisePct = 20
	svc := service.NewAdmin(repository.NewAdmin(f.appPool(""), f.rec), func() model.Tunables { return tun })
	_, err := svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, p.Version, model.PriceChange{Price: 130000})
	is(t, "+30%", err, model.ErrLargePriceChange)
	if f.count(`SELECT count(*) FROM sku_price_history`) != 0 || f.listing(p.ID) != 100000 {
		t.Error("a refused change left a trace")
	}
	if got, err := svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, p.Version, model.PriceChange{Price: 120000}); err != nil || got.ListingPrice != 120000 { // exactly +20% passes
		t.Errorf("+20%%: %v", err)
	}
}
