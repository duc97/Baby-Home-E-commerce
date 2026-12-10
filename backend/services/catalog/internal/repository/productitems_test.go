package repository_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"time"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository"
)

// itemEvents are the catalog.product_changed events of a product, oldest first.
func (f *admFx) itemEvents(pid string) (out []*eventsv1.ProductChanged) {
	f.t.Helper()
	rs, err := f.admin.Query(context.Background(), `SELECT payload FROM outbox WHERE event_type = 'catalog.product_changed' AND aggregate_type = 'product' AND aggregate_id = $1 ORDER BY id`, pid)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rs.Close()
	for rs.Next() {
		var b []byte
		if err := rs.Scan(&b); err != nil {
			f.t.Fatal(err)
		}
		m := new(eventsv1.ProductChanged)
		if err := proto.Unmarshal(b, m); err != nil || m.EventId == "" || m.OccurredAt == nil || m.ProductId != pid {
			f.t.Fatalf("event %v: %v", m, err)
		}
		out = append(out, m)
	}
	return out
}

func (f *admFx) lastItem(pid string) *eventsv1.ProductChanged {
	f.t.Helper()
	ev := f.itemEvents(pid)
	if len(ev) == 0 {
		f.t.Fatalf("no catalog.product_changed for %s", pid)
	}
	return ev[len(ev)-1]
}

// Every staff write that may change what catalog-items.v1 says writes the whole state of the product in the same transaction; a write that
// changes nothing writes nothing.
func TestProductChangedOnStaffWrites(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.live()
	last := f.lastItem(p.ID) // the activation
	if last.Status != "ACTIVE" || last.ListPriceVnd != 100000 || last.SalePriceVnd != 100000 || last.InStock || last.NameEn == "" || last.SlugEn == "" || last.CategoryId != f.cat || last.BrandId != f.brand || last.AgeMaxMonths <= last.AgeMinMonths {
		t.Fatalf("state after activation: %v", last)
	}
	n := len(f.itemEvents(p.ID))

	got, err := f.svc.UpdateProduct(ctx, f.actor, p.ID, p.Version, model.ProductFields{AgeMax: ptr(int32(24))}, map[model.Locale]model.TranslationInput{
		model.LocaleVI: {Name: ptr("Tên mới")}, model.LocaleEN: {Name: ptr("New name")},
	})
	if err != nil {
		t.Fatal(err)
	}
	last = f.lastItem(p.ID)
	if len(f.itemEvents(p.ID)) != n+1 || last.NameVi != "Tên mới" || last.NameEn != "New name" || last.SlugVi != "ten-moi" || last.AgeMaxMonths != 24 {
		t.Errorf("after a rename: %v", last)
	}
	n++

	sku := f.skuByCode(got, "F")
	if got, err = f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, got.Version, model.PriceChange{Price: 120000, CompareAt: 150000}); err != nil {
		t.Fatal(err)
	}
	if last = f.lastItem(p.ID); len(f.itemEvents(p.ID)) != n+1 || last.ListPriceVnd != 120000 || last.SalePriceVnd != 120000 {
		t.Errorf("after a price change: %v", last)
	}
	n++

	if _, err := f.svc.SetSkuPrice(ctx, f.actor, p.ID, sku.ID, got.Version, model.PriceChange{Price: 120000, CompareAt: 150000}); err != nil || len(f.itemEvents(p.ID)) != n {
		t.Errorf("an unchanged price: %v, %d events, want %d", err, len(f.itemEvents(p.ID)), n)
	}
}

// Stock moves on the hot paths without an event of its own; the minute job finds the products whose stock moved lately and writes the
// state of each (with in_stock), and the daily job writes every product.
func TestProductItemJobs(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.live()
	other := f.live(func(n *model.NewProduct) {
		n.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr("Other")}
		n.CodePrefix = "G"
	})
	jobs := repository.NewListing(f.appPool(""), func(context.Context, []string) {})
	before, beforeOther := len(f.itemEvents(p.ID)), len(f.itemEvents(other.ID))

	if _, err := f.svc.ReceiveStock(ctx, f.actor, uuid.NewString(), "supplier", []model.ReceiptLine{{SkuID: f.skuByCode(p, "F").ID, LotCode: "L1", Qty: 5}}); err != nil {
		t.Fatal(err)
	}
	if len(f.itemEvents(p.ID)) != before {
		t.Fatal("receiving stock must not write the product event itself: the minute job does")
	}
	if _, err := jobs.PublishStockChanges(ctx, time.Now().Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if last := f.lastItem(p.ID); len(f.itemEvents(p.ID)) != before+1 || !last.InStock {
		t.Errorf("after stock came in: %v", last)
	}
	if len(f.itemEvents(other.ID)) != beforeOther {
		t.Error("a product whose stock did not move got an event")
	}
	if _, err := jobs.PublishStockChanges(ctx, time.Now().Add(time.Minute)); err != nil || len(f.itemEvents(p.ID)) != before+1 {
		t.Errorf("nothing moved since: %v, %d events", err, len(f.itemEvents(p.ID)))
	}

	if run, err := jobs.PublishAllItems(ctx); err != nil || run.Rows < 2 {
		t.Fatalf("daily: %v, %+v", err, run)
	}
	if len(f.itemEvents(p.ID)) != before+2 || len(f.itemEvents(other.ID)) != beforeOther+1 {
		t.Errorf("the daily pass must write every product once: %d and %d new events", len(f.itemEvents(p.ID))-before-1, len(f.itemEvents(other.ID))-beforeOther)
	}
}

// A price schedule that starts is found by the listing-price job, which tells the product's readers the new price.
func TestProductChangedWhenAScheduleStarts(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.live()
	sku := f.skuByCode(p, "F")
	jobs := repository.NewListing(f.appPool(""), func(context.Context, []string) {})
	f.exec(`INSERT INTO sku_price_schedules (id, sku_id, price, starts_at, ends_at, source) VALUES (gen_random_uuid(), $1, 80000, now() + interval '1 hour', now() + interval '2 hours', 'CAMPAIGN')`, sku.ID)
	n := len(f.itemEvents(p.ID))
	if _, err := jobs.RefreshListingPrices(ctx, time.Now().Add(90*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if last := f.lastItem(p.ID); len(f.itemEvents(p.ID)) != n+1 || last.SalePriceVnd != 80000 || last.ListPriceVnd != 100000 {
		t.Errorf("when the schedule starts: %v", last)
	}
}
