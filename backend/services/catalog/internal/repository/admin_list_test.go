package repository_test

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// named is a live product with a Vietnamese name; its only SKU gets code and barcode.
func (f *admFx) named(vi, barcode string) model.AdminProduct {
	f.t.Helper()
	p := f.live(func(p *model.NewProduct) {
		p.Translations[model.LocaleEN] = model.TranslationInput{Name: ptr("En " + strings.Join(strings.Split(barcode, ""), "-"))} // distinct, and not a digit run a search could hit
		p.Translations[model.LocaleVI] = model.TranslationInput{Name: ptr(vi)}
		p.CodePrefix = "P" + barcode
	})
	f.exec(`UPDATE skus SET barcode = $2 WHERE product_id = $1`, p.ID, barcode)
	return p
}

// liveAs is a live product with a distinct English name (the slug comes from it) and SKU code prefix.
func (f *admFx) liveAs(name, prefix string) model.AdminProduct {
	return f.live(func(p *model.NewProduct) {
		p.Translations[model.LocaleEN] = model.TranslationInput{Name: &name}
		p.CodePrefix = prefix
	})
}

func (f *admFx) list(statuses []string, q, token string) ([]model.ProductRow, string) {
	f.t.Helper()
	rows, next, err := f.svc.ListProducts(context.Background(), model.AdminProductFilter{Statuses: statuses, Q: q}, token)
	if err != nil {
		f.t.Fatalf("ListProducts(%q): %v", q, err)
	}
	return rows, next
}

func rowIDs(rows []model.ProductRow) (out []string) {
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

func TestAdminListFindsByNameCodeBarcodeAndIDWithoutWildcards(t *testing.T) {
	f := newAdmFx(t)
	milk := f.named("Sữa Hipp số 2", "8935001234567")
	other := f.named("Bỉm Bobby", "8935007654321")
	f.exec(`UPDATE skus SET sku_code = 'HIPP-2-800' WHERE product_id = $1`, milk.ID)
	f.exec(`UPDATE skus SET sku_code = 'BOB_100' WHERE product_id = $1`, other.ID)

	for name, tc := range map[string]struct {
		q    string
		want []string
		sku  string
	}{
		"name without accents": {"sua hipp", []string{milk.ID}, ""},
		"start of a code":      {"hipp-2", []string{milk.ID}, "HIPP-2-800"},
		"code, other case":     {"Hipp-2-800", []string{milk.ID}, "HIPP-2-800"},
		"exact barcode":        {"8935007654321", []string{other.ID}, "BOB_100"},
		"half a barcode":       {"89350076", nil, ""},
		"product id":           {other.ID, []string{other.ID}, ""},
		"% is not a wildcard":  {"%", nil, ""},
		"_ is not a wildcard":  {"BOB_1", []string{other.ID}, "BOB_100"},
		"_ does not match any": {"BOB-1", nil, ""},
		"nothing like it":      {"xyz", nil, ""},
	} {
		rows, _ := f.list(nil, tc.q, "")
		got := rowIDs(rows)
		if len(got) != len(tc.want) || (len(got) == 1 && (got[0] != tc.want[0] || rows[0].MatchedSku != tc.sku)) {
			t.Errorf("%s: %+v, want %v with SKU %q", name, rows, tc.want, tc.sku)
		}
	}
}

func TestAdminListHidesArchivedByDefaultAndPagesWithoutRepeats(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	var all []string
	for i := 0; i < 52; i++ {
		all = append(all, f.liveAs(fmt.Sprintf("Formula %d", i), fmt.Sprintf("F-%d", i)).ID)
	}
	gone := f.liveAs("Gone", "G")
	if _, err := f.svc.SetProductStatus(ctx, f.actor, gone.ID, gone.Version, model.ProductArchived); err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE products SET updated_at = now() WHERE id = ANY($1)`, all[:10]) // equal timestamps: the id breaks the tie

	first, next := f.list(nil, "", "")
	if len(first) != 50 || next == "" {
		t.Fatalf("first page %d rows, next %q", len(first), next)
	}
	second, end := f.list(nil, "", next)
	seen := map[string]bool{}
	for _, r := range append(first, second...) {
		if seen[r.ID] || r.ID == gone.ID {
			t.Fatalf("%s repeated or archived", r.ID)
		}
		seen[r.ID] = true
	}
	// The seed product from the fixture is ACTIVE too.
	if len(seen) != 53 || end != "" {
		t.Errorf("%d distinct rows, end token %q; want 53 and none", len(seen), end)
	}
	if rows, _ := f.list([]string{"ARCHIVED"}, "", ""); len(rows) != 1 || rows[0].ID != gone.ID {
		t.Errorf("archived: %+v", rows)
	}
	if _, _, err := f.svc.ListProducts(ctx, model.AdminProductFilter{Statuses: []string{"BOGUS"}}, ""); err == nil {
		t.Error("an unknown status was accepted")
	}
	if _, _, err := f.svc.ListProducts(ctx, model.AdminProductFilter{}, "not-a-token"); err == nil {
		t.Error("a bad page token was accepted")
	}
}

func TestAdminListCountsStockAndSchedules(t *testing.T) {
	f := newAdmFx(t)
	p := f.live(func(p *model.NewProduct) {
		p.Options = []model.OptionInput{opt("Size", "Dung tích", "400g", "800g")}
	})
	if len(p.Skus) != 2 {
		t.Fatalf("%d SKUs", len(p.Skus))
	}
	f.exec(`INSERT INTO inventory (warehouse_id, sku_id, on_hand, reserved) VALUES ($1, $2, 10, 3)`, f.warehouse, p.Skus[0].ID)
	row := func() model.ProductRow { r, _ := f.list(nil, p.ID, ""); return r[0] }

	// One SKU has 7 left, the other has no inventory row: the total is 7 and one active SKU is out.
	if r := row(); r.ActiveSkus != 2 || r.TotalSkus != 2 || r.Available != 7 || r.OutOfStock != 1 || r.OnSchedule || r.SellingPrice != 100000 {
		t.Errorf("before: %+v", r)
	}
	f.exec(`INSERT INTO sku_price_schedules (id, sku_id, price, starts_at, ends_at, source) VALUES (gen_random_uuid(), $1, 90000, now() - interval '1 hour', now() + interval '1 hour', 'CAMPAIGN')`, p.Skus[0].ID)
	if !row().OnSchedule {
		t.Error("a running schedule is not shown")
	}
	// A product without any active SKU has no selling price, not a price of 0 that reads as free.
	f.exec(`UPDATE skus SET is_active = false WHERE product_id = $1`, p.ID)
	if r := row(); r.ActiveSkus != 0 || r.OutOfStock != 0 {
		t.Errorf("after: %+v", r)
	}
}

func TestAdminSkuSearchIsCappedAndLiteral(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	p := f.named("Sữa Hipp số 2", "8935001234567")
	f.exec(`UPDATE skus SET sku_code = 'HIPP-2' WHERE product_id = $1`, p.ID)

	for q, want := range map[string]int{"hipp": 1, "sua hipp": 1, "8935001234567": 1, "%": 0, "zzz": 0} {
		if got, err := f.svc.FindSkus(ctx, q); err != nil || len(got) != want || (want == 1 && (got[0].Code != "HIPP-2" || got[0].ProductID != p.ID || got[0].ProductName != "Sữa Hipp số 2")) {
			t.Errorf("FindSkus(%q): %+v, %v; want %d", q, got, err, want)
		}
	}
	if _, err := f.svc.FindSkus(ctx, "  "); err == nil {
		t.Error("an empty search was accepted")
	}
	for i := 0; i < 25; i++ {
		f.liveAs(fmt.Sprintf("Bulk %d", i), fmt.Sprintf("BULK-%d", i))
	}
	if got, _ := f.svc.FindSkus(ctx, "bulk"); len(got) != 20 {
		t.Errorf("%d SKUs, want the cap of 20", len(got))
	}
}

func TestAdminListFiltersByBrandCategoryAndOutOfStockAndListsTheTaxonomy(t *testing.T) {
	f := newAdmFx(t)
	ctx := context.Background()
	inCat := f.liveAs("In category", "C")
	f.exec(`UPDATE products SET category_id = $2, category_path = (SELECT path FROM categories WHERE id = $2) WHERE id = $1`, inCat.ID, f.child)
	elsewhere := f.liveAs("Elsewhere", "E")
	list := func(flt model.AdminProductFilter) []string {
		rows, _, err := f.svc.ListProducts(ctx, flt, "")
		if err != nil {
			t.Fatalf("%+v: %v", flt, err)
		}
		return rowIDs(rows)
	}
	has := func(ids []string, id string) bool { return slices.Contains(ids, id) }

	// A parent category includes its children; the child alone leaves the sibling out.
	if got := list(model.AdminProductFilter{CategoryID: f.cat}); !has(got, inCat.ID) || !has(got, elsewhere.ID) {
		t.Errorf("parent category: %v", got)
	}
	if got := list(model.AdminProductFilter{CategoryID: f.child}); len(got) != 1 || got[0] != inCat.ID {
		t.Errorf("child category: %v", got)
	}
	if got := list(model.AdminProductFilter{BrandID: f.brand}); !has(got, inCat.ID) {
		t.Errorf("brand: %v", got)
	}
	if got := list(model.AdminProductFilter{BrandID: uuid.NewString()}); len(got) != 0 {
		t.Errorf("another brand: %v", got)
	}
	// Out of stock: nothing is in the warehouse yet for these; stock one and it leaves the list.
	if got := list(model.AdminProductFilter{OnlyOutOfStock: true}); !has(got, inCat.ID) {
		t.Errorf("out of stock: %v", got)
	}
	f.exec(`INSERT INTO inventory (warehouse_id, sku_id, on_hand) VALUES ($1, $2, 5)`, f.warehouse, inCat.Skus[0].ID)
	if got := list(model.AdminProductFilter{OnlyOutOfStock: true}); has(got, inCat.ID) {
		t.Errorf("a stocked product is still out of stock: %v", got)
	}
	if _, _, err := f.svc.ListProducts(ctx, model.AdminProductFilter{BrandID: "nope"}, ""); err == nil {
		t.Error("a bad brand id was accepted")
	}

	brands, cats, err := f.svc.Taxonomy(ctx)
	if err != nil || len(brands) != 1 || brands[0].ID != f.brand {
		t.Fatalf("brands: %+v, %v", brands, err)
	}
	var depth = map[string]int32{}
	for _, c := range cats {
		depth[c.ID] = c.Depth
	}
	if depth[f.cat] != 1 || depth[f.child] != 2 {
		t.Errorf("depths %v", depth)
	}
}
