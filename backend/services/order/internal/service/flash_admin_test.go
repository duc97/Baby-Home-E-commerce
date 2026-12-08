package service_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

func (e *staffEnv) flash(mut ...func(*model.FlashSale)) model.FlashSale {
	f := model.FlashSale{ID: uuid.NewString(), Name: "Midnight deal", StartsAt: *e.now, EndsAt: e.now.Add(time.Hour), Items: []model.FlashItem{
		{SkuID: uuid.NewString(), SalePrice: 70000, Quota: 100, PerUserLimit: 2}, {SkuID: uuid.NewString(), SalePrice: 5000, Quota: 10, PerUserLimit: 1}}}
	for _, m := range mut {
		m(&f)
	}
	return f
}

func (e *staffEnv) ended(id string) int {
	// the relay sends rows in id order: the id is a UUIDv7 (position 15 is its version), like every other event's
	n := e.count(`SELECT count(*) FROM outbox WHERE event_type = 'order.flash_sale_ended' AND aggregate_id = $1 AND substr(id::text, 15, 1) = '7'`, id)
	var payload []byte
	if n == 0 {
		return 0
	}
	if err := e.pool.QueryRow(ctx, `SELECT payload FROM outbox WHERE event_type = 'order.flash_sale_ended' AND aggregate_id = $1 LIMIT 1`, id).Scan(&payload); err != nil {
		e.t.Fatal(err)
	}
	var ev eventsv1.FlashSaleEnded
	if proto.Unmarshal(payload, &ev) != nil || ev.GetFlashSaleId() != id || ev.GetEventId() == "" {
		e.t.Errorf("the event of %s is %v", id, &ev)
	}
	return n
}

func flashCreate(t *testing.T, e *staffEnv) {
	f := e.flash()
	got, err := e.adm.CreateFlashSale(ctx, e.admin, f)
	if err != nil || len(got.Items) != 2 || got.Items[0].Sold != 0 || got.Name != f.Name {
		t.Fatalf("%+v, %v", got, err)
	}
	if len(e.skus.scheduled) != 1 || e.audits("flash_sale.create", f.ID) != 1 {
		t.Errorf("catalog asked %d times, %d audits, want 1 and 1", len(e.skus.scheduled), e.audits("flash_sale.create", f.ID))
	}
	if read, err := e.adm.FlashSale(ctx, f.ID); err != nil || len(read.Items) != 2 {
		t.Errorf("read back: %+v, %v", read, err)
	}
	if list, err := e.adm.FlashSales(ctx); err != nil || len(list) == 0 {
		t.Errorf("list: %d, %v", len(list), err)
	}
	// The same terms again, much later: no second sale, no second audit, catalog is asked again (idempotent there).
	*e.now = e.now.Add(3 * time.Hour)
	if _, err := e.adm.CreateFlashSale(ctx, e.admin, f); err != nil || e.audits("flash_sale.create", f.ID) != 1 || len(e.skus.scheduled) != 2 {
		t.Errorf("repeat: %v, %d audits, %d catalog calls", err, e.audits("flash_sale.create", f.ID), len(e.skus.scheduled))
	}
	for name, mut := range map[string]func(*model.FlashSale){
		"another name":  func(s *model.FlashSale) { s.Name = "Other" },
		"another price": func(s *model.FlashSale) { s.Items[0].SalePrice++ },
		"another quota": func(s *model.FlashSale) { s.Items[1].Quota++ },
		"fewer items":   func(s *model.FlashSale) { s.Items = s.Items[:1] },
	} {
		other := f
		other.Items = append([]model.FlashItem(nil), f.Items...)
		mut(&other)
		if _, err := e.adm.CreateFlashSale(ctx, e.admin, other); !errors.Is(err, model.ErrFlashSaleIDReused) {
			t.Errorf("%s: %v, want FLASH_SALE_ID_REUSED", name, err)
		}
	}
	for name, mut := range map[string]func(*model.FlashSale){
		"no name":             func(s *model.FlashSale) { s.Name = " " },
		"no items":            func(s *model.FlashSale) { s.Items = nil },
		"51 items":            func(s *model.FlashSale) { s.Items = make([]model.FlashItem, 51) },
		"the same SKU twice":  func(s *model.FlashSale) { s.Items[1].SkuID = s.Items[0].SkuID },
		"a price of 199":      func(s *model.FlashSale) { s.Items[0].SalePrice = 199 },
		"a quota of 0":        func(s *model.FlashSale) { s.Items[0].Quota = 0 },
		"a limit of 11":       func(s *model.FlashSale) { s.Items[0].PerUserLimit = 11 },
		"eight days":          func(s *model.FlashSale) { s.EndsAt = s.StartsAt.Add(8 * 24 * time.Hour) },
		"an end before start": func(s *model.FlashSale) { s.EndsAt = s.StartsAt.Add(-time.Minute) },
		"a start long ago":    func(s *model.FlashSale) { s.StartsAt, s.EndsAt = s.StartsAt.Add(-time.Hour), s.EndsAt.Add(-time.Hour) },
		"a bad id":            func(s *model.FlashSale) { s.ID = "x" },
		"a bad SKU id":        func(s *model.FlashSale) { s.Items[0].SkuID = "x" },
	} {
		before := len(e.skus.scheduled)
		if _, err := e.adm.CreateFlashSale(ctx, e.admin, e.flash(mut)); !errors.Is(err, model.ErrInvalidArgument) || len(e.skus.scheduled) != before {
			t.Errorf("%s: %v (catalog asked: %v)", name, err, len(e.skus.scheduled) != before)
		}
	}
}

func flashCatalogRefuses(t *testing.T, e *staffEnv) {
	for _, r := range []*model.Reason{model.ErrRestrictedSku, model.ErrSalePriceNotLower, model.ErrSkuNotFound, model.ErrScheduleOverlap} {
		e.skus.schedule = func(string, []model.FlashItem) error { return r }
		f := e.flash()
		if _, err := e.adm.CreateFlashSale(ctx, e.admin, f); !errors.Is(err, r) {
			t.Fatalf("%s: %v", r.Code, err)
		}
		if _, err := e.adm.FlashSale(ctx, f.ID); !errors.Is(err, model.ErrNotFound) || e.audits("flash_sale.discard", f.ID) != 1 || e.ended(f.ID) != 1 {
			t.Errorf("%s: sale read %v, %d discard audits, %d events", r.Code, err, e.audits("flash_sale.discard", f.ID), e.ended(f.ID))
		}
	}
	// Catalog down: the sale stays; the retry comes after the start and still finishes the job.
	f := e.flash()
	e.skus.schedule = func(string, []model.FlashItem) error { return model.ErrUnavailable }
	if _, err := e.adm.CreateFlashSale(ctx, e.admin, f); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("catalog down: %v", err)
	}
	if _, err := e.adm.FlashSale(ctx, f.ID); err != nil || e.audits("flash_sale.discard", f.ID) != 0 {
		t.Errorf("the sale after a transient failure: %v", err)
	}
	e.skus.schedule = nil
	*e.now = e.now.Add(10 * time.Minute)
	if _, err := e.adm.CreateFlashSale(ctx, e.admin, f); err != nil {
		t.Errorf("the retry after the start: %v", err)
	}
	// Catalog says the id is its own, with other terms: nothing is deleted.
	g := e.flash()
	e.skus.schedule = func(string, []model.FlashItem) error { return model.ErrFlashSaleIDReused }
	if _, err := e.adm.CreateFlashSale(ctx, e.admin, g); !errors.Is(err, model.ErrFlashSaleIDReused) {
		t.Fatalf("%v", err)
	}
	if _, err := e.adm.FlashSale(ctx, g.ID); err != nil {
		t.Errorf("catalog's REUSED must not delete the sale: %v", err)
	}
	// Two creates of one id at once make one sale.
	h := e.flash()
	e.skus.schedule = nil
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := e.adm.CreateFlashSale(ctx, e.admin, h); err != nil {
				t.Errorf("parallel create: %v", err)
			}
		})
	}
	wg.Wait()
	if got, err := e.adm.FlashSale(ctx, h.ID); err != nil || len(got.Items) != 2 || e.audits("flash_sale.create", h.ID) != 1 {
		t.Errorf("after parallel creates: %+v, %v, %d audits", got, err, e.audits("flash_sale.create", h.ID))
	}
}

func flashEnd(t *testing.T, e *staffEnv) {
	f := e.flash(func(s *model.FlashSale) { s.StartsAt, s.EndsAt = s.StartsAt.Add(time.Hour), s.EndsAt.Add(time.Hour) }) // not started
	if _, err := e.adm.CreateFlashSale(ctx, e.admin, f); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := e.adm.EndFlashSale(ctx, e.admin, f.ID)
		if err != nil || !got.Ended || !got.StartsAt.Before(got.EndsAt) {
			t.Fatalf("end: %+v, %v", got, err)
		}
	}
	if e.ended(f.ID) != 1 || e.audits("flash_sale.end", f.ID) != 1 {
		t.Errorf("%d events, %d audits after ending twice, want 1 and 1", e.ended(f.ID), e.audits("flash_sale.end", f.ID))
	}
	before := len(e.skus.scheduled)
	if got, err := e.adm.CreateFlashSale(ctx, e.admin, f); err != nil || !got.Ended || len(e.skus.scheduled) != before { // the end moved the start: not a reuse, and nothing to show
		t.Errorf("create after the end: %+v, %v, catalog asked: %v", got, err, len(e.skus.scheduled) != before)
	}
	if _, err := e.adm.EndFlashSale(ctx, e.admin, uuid.NewString()); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("ending an unknown sale: %v", err)
	}
}
