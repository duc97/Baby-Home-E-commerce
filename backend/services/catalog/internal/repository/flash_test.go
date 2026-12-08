package repository_test

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository"
)

type flashFx struct {
	*admFx
	flash *repository.Flash
	a, b  string // SKU ids of two live products, 100000 each
	pa    model.AdminProduct
}

func newFlashFx(t *testing.T) *flashFx {
	f := &flashFx{admFx: newAdmFx(t)}
	f.flash = repository.NewFlash(f.appPool(""), f.rec)
	f.pa = f.live()
	other := f.live(func(n *model.NewProduct) {
		n.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr("Other")}
		n.CodePrefix = "G"
	})
	f.a, f.b = f.skuByCode(f.pa, "F").ID, f.skuByCode(other, "G").ID
	return f
}

// terms are the sale's items sorted by SKU id, as the service hands them over.
func (f *flashFx) terms(price int64) []model.FlashPrice {
	items := []model.FlashPrice{{SkuID: f.a, Price: price}, {SkuID: f.b, Price: price}}
	sort.Slice(items, func(i, j int) bool { return items[i].SkuID < items[j].SkuID })
	return items
}

func (f *flashFx) rows(id string) int {
	return f.count(`SELECT count(*) FROM sku_price_schedules WHERE source = 'FLASH_SALE' AND source_ref = $1`, id)
}

func TestFlashScheduleShowsThePriceAndRepeatsAreNoOps(t *testing.T) {
	f := newFlashFx(t)
	ctx, id, now := context.Background(), uuid.NewString(), time.Now()
	if err := f.flash.ScheduleFlashSale(ctx, id, f.terms(70000), now.Add(-time.Minute), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if f.rows(id) != 2 || f.listing(f.pa.ID) != 70000 {
		t.Fatalf("%d schedules, listing %d: want 2 and 70000", f.rows(id), f.listing(f.pa.ID))
	}
	if got := f.mustGet(f.pa.ID); got.Version != f.pa.Version {
		t.Errorf("version %d, was %d: a sale must not bump the product", got.Version, f.pa.Version)
	}
	if len(f.rec.ids) < 2 {
		t.Errorf("cache told about %v, want both products", f.rec.ids)
	}
	if err := f.flash.ScheduleFlashSale(ctx, id, f.terms(70000), now.Add(-time.Minute), now.Add(time.Hour)); err != nil || f.rows(id) != 2 {
		t.Errorf("same terms again: %v, %d rows", err, f.rows(id))
	}
	if err := f.flash.EndFlashSale(ctx, id, f.a); err != nil { // one SKU sold out: the same request is still the same sale
		t.Fatal(err)
	}
	if err := f.flash.ScheduleFlashSale(ctx, id, f.terms(70000), now.Add(-time.Minute), now.Add(time.Hour)); err != nil || f.rows(id) != 2 {
		t.Errorf("same terms after one SKU ended: %v, %d rows", err, f.rows(id))
	}
	is(t, "other price, same id", f.flash.ScheduleFlashSale(ctx, id, f.terms(60000), now.Add(-time.Minute), now.Add(time.Hour)), model.ErrFlashSaleIDReused)
	is(t, "other period, same id", f.flash.ScheduleFlashSale(ctx, id, f.terms(70000), now.Add(-time.Minute), now.Add(2*time.Hour)), model.ErrFlashSaleIDReused)
	is(t, "other SKUs, same id", f.flash.ScheduleFlashSale(ctx, id, f.terms(70000)[:1], now.Add(-time.Minute), now.Add(time.Hour)), model.ErrFlashSaleIDReused)
}

func TestFlashScheduleRefusesAndLeavesNothing(t *testing.T) {
	f := newFlashFx(t)
	ctx, now := context.Background(), time.Now()
	restricted := f.live(func(n *model.NewProduct) {
		n.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr("Formula")}
		n.CodePrefix = "H"
		n.Fields.PromotionRestricted = ptr(true)
	})
	camp := f.mustGet(f.pa.ID)
	if _, err := f.svc.CreatePriceSchedule(ctx, f.actor, camp.ID, f.a, camp.Version, model.Campaign{Price: 90000, Start: now.Add(time.Hour), End: now.Add(2 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	run := func(items ...model.FlashPrice) error {
		sort.Slice(items, func(i, j int) bool { return items[i].SkuID < items[j].SkuID })
		return f.flash.ScheduleFlashSale(ctx, uuid.NewString(), items, now, now.Add(3*time.Hour))
	}
	is(t, "restricted", run(model.FlashPrice{SkuID: f.b, Price: 70000}, model.FlashPrice{SkuID: f.skuByCode(restricted, "H").ID, Price: 70000}), model.ErrPromotionRestricted)
	is(t, "not below the regular price", run(model.FlashPrice{SkuID: f.b, Price: 100000}), model.ErrSalePriceNotLower)
	is(t, "unknown SKU", run(model.FlashPrice{SkuID: f.b, Price: 70000}, model.FlashPrice{SkuID: uuid.NewString(), Price: 1}), model.ErrSkuNotFound)
	is(t, "overlaps a campaign", run(model.FlashPrice{SkuID: f.b, Price: 70000}, model.FlashPrice{SkuID: f.a, Price: 70000}), model.ErrScheduleOverlap)
	if n := f.count(`SELECT count(*) FROM sku_price_schedules WHERE source = 'FLASH_SALE'`); n != 0 {
		t.Errorf("%d flash schedules after refusals, want none (all or nothing)", n)
	}
}

func TestFlashScheduleInParallelMakesOneSet(t *testing.T) {
	f := newFlashFx(t)
	ctx, id, now := context.Background(), uuid.NewString(), time.Now()
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() { errs[i] = f.flash.ScheduleFlashSale(ctx, id, f.terms(70000), now, now.Add(time.Hour)) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Errorf("a parallel create: %v", err)
		}
	}
	if f.rows(id) != 2 {
		t.Errorf("%d schedules, want 2", f.rows(id))
	}
}

func TestFlashEndDeletesWhatHasNotStartedAndEndsWhatRuns(t *testing.T) {
	f := newFlashFx(t)
	ctx, now := context.Background(), time.Now()
	running, later := uuid.NewString(), uuid.NewString()
	if err := f.flash.ScheduleFlashSale(ctx, running, f.terms(70000), now.Add(-time.Minute), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := f.flash.ScheduleFlashSale(ctx, later, f.terms(60000), now.Add(2*time.Hour), now.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := f.flash.EndFlashSale(ctx, running, f.a); err != nil { // one SKU of the running sale
		t.Fatal(err)
	}
	if f.listing(f.pa.ID) != 100000 || f.listing(f.mustGet(f.pa.ID).ID) != 100000 || f.rows(running) != 2 {
		t.Errorf("listing %d, %d rows: want the regular price and both rows kept", f.listing(f.pa.ID), f.rows(running))
	}
	if n := f.count(`SELECT count(*) FROM sku_price_schedules WHERE source_ref = $1 AND ends_at > now()`, running); n != 1 {
		t.Errorf("%d of the running sale still open, want 1 (the other SKU)", n)
	}
	for range 2 { // the whole sale, and again
		if err := f.flash.EndFlashSale(ctx, running, ""); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.count(`SELECT count(*) FROM sku_price_schedules WHERE source_ref = $1 AND ends_at > now()`, running); n != 0 {
		t.Errorf("%d still open after ending the sale", n)
	}
	if err := f.flash.EndFlashSale(ctx, later, ""); err != nil || f.rows(later) != 0 {
		t.Errorf("not started: %v, %d rows left, want it deleted", err, f.rows(later))
	}
	if err := f.flash.EndFlashSale(ctx, uuid.NewString(), ""); err != nil {
		t.Errorf("an unknown sale: %v", err)
	}
}

func TestFlashEndLeavesATombstoneSoALateScheduleCreatesNothing(t *testing.T) {
	f := newFlashFx(t)
	ctx, now := context.Background(), time.Now()
	gone, partial := uuid.NewString(), uuid.NewString()
	if err := f.flash.EndFlashSale(ctx, gone, ""); err != nil { // the end arrives before any schedule
		t.Fatal(err)
	}
	if err := f.flash.ScheduleFlashSale(ctx, gone, f.terms(70000), now, now.Add(time.Hour)); !errors.Is(err, model.ErrFlashSaleIDReused) || f.rows(gone) != 0 {
		t.Errorf("schedule after the end: %v, %d rows, want FLASH_SALE_ID_REUSED and none", err, f.rows(gone))
	}
	if err := f.flash.EndFlashSale(ctx, partial, f.a); err != nil { // one SKU is not the whole sale
		t.Fatal(err)
	}
	if err := f.flash.ScheduleFlashSale(ctx, partial, f.terms(70000), now, now.Add(time.Hour)); err != nil || f.rows(partial) != 2 {
		t.Errorf("schedule after one SKU ended: %v, %d rows, want 2", err, f.rows(partial))
	}
}
