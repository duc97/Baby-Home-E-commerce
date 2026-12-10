package repository_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository"
)

const (
	categoryRoot  = "0192f5a0-0000-7000-8000-000000000002"
	categoryChild = "0192f5a0-0000-7000-8000-000000000005"
	categoryEN    = "0192f5a0-0000-7000-8000-00000000000a" // en only
	formulaID     = "0192f5a0-0000-7000-8000-000000000003" // active, in the child category, 2 SKUs
	draftID       = "0192f5a0-0000-7000-8000-000000000004" // draft, unpriced
	bottleID      = "0192f5a0-0000-7000-8000-000000000006" // active, in the root category
	lotionID      = "0192f5a0-0000-7000-8000-000000000007" // active, en only, in categoryEN
	viOnlyID      = "0192f5a0-0000-7000-8000-000000000008" // active but vi only: hidden everywhere
	skuLotion     = "0192f5a0-0000-7000-8000-0000000000a7" // en label only
	sku800        = "0192f5a0-0000-7000-8000-000000000030"
	sku400        = "0192f5a0-0000-7000-8000-000000000031"
	skuBottle     = "0192f5a0-0000-7000-8000-000000000060"
	skuDraft      = "0192f5a0-0000-7000-8000-000000000040" // active SKU of the draft product
	flashSaleID   = "0192f5a0-0000-7000-8000-000000000090"
)

// newDB starts a real Postgres with catalog's desired schema (schema/*.sql) and the seed.
func newDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	schema, err := filepath.Glob("../../schema/*.sql")
	if err != nil || len(schema) == 0 {
		t.Fatalf("no schema files: %v", err)
	}
	c, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.WithDatabase("catalog"),
		tcpostgres.WithInitScripts(schema...), tcpostgres.BasicWaitStrategies())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	dsn, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	seed, err := os.ReadFile("testdata/seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(seed)); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return pool
}

func ids(ps []model.Product) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.ID
	}
	return out
}

var (
	sixMonths int32 = 6
	nhaBe           = model.Brand{ID: "0192f5a0-0000-7000-8000-000000000001", Name: "Nhà Bé Organic", Slug: "nha-be-organic"}
)

// One container for every repository test: they only read the seed.
func TestRepositories(t *testing.T) {
	pool := newDB(t)
	products := repository.NewProducts(pool)
	categories := repository.NewCategories(pool)
	prices := repository.NewPrices(pool)
	ctx := context.Background()

	t.Run("GetProduct maps every column, slugs and SKUs", func(t *testing.T) {
		p, err := products.GetProduct(ctx, formulaID, model.LocaleEN)
		if err != nil {
			t.Fatal(err)
		}
		want := model.Product{
			ID: formulaID, Locale: model.LocaleEN, Name: "Organic infant formula No.1 800g",
			Slug: "organic-infant-formula-1", Description: "For babies 0–6 months.", Status: model.ProductActive,
			BrandID: "0192f5a0-0000-7000-8000-000000000001", CategoryID: categoryChild,
			ListingPrice: 589000, PromotionRestricted: true,
			Brand:  nhaBe,
			AgeMax: &sixMonths, IsVietnamese: true, IsOrganic: true,
			Slugs: []model.LocalizedSlug{{Locale: model.LocaleEN, Slug: "organic-infant-formula-1"}, {Locale: model.LocaleVI, Slug: "sua-cong-thuc-so-1-huu-co"}},
			Skus: []model.Sku{
				{ID: sku800, Code: "SUA1-800", VariantLabel: "800g can", Active: true},
				{ID: sku400, Code: "SUA1-400", VariantLabel: "", Active: false}, // vi label only: nothing to fall back to
			},
		}
		if !reflect.DeepEqual(p, want) {
			t.Errorf("got  %+v\nwant %+v", p, want)
		}
	})

	t.Run("GetProduct picks the requested locale when it exists", func(t *testing.T) {
		p, err := products.GetProduct(ctx, formulaID, model.LocaleVI)
		if err != nil || p.Locale != model.LocaleVI || p.Name != "Sữa công thức số 1 hữu cơ 800g" ||
			p.Description != "Cho bé 0–6 tháng." || p.Slug != "sua-cong-thuc-so-1-huu-co" || p.Skus[1].VariantLabel != "Hộp 400g" {
			t.Errorf("vi = %+v, %v", p, err)
		}
	})

	t.Run("GetProduct falls back to the whole en row and says so", func(t *testing.T) {
		p, err := products.GetProduct(ctx, lotionID, model.LocaleVI)
		if err != nil {
			t.Fatal(err)
		}
		want := model.Product{
			ID: lotionID, Locale: model.LocaleEN, Name: "Baby lotion 200ml", Slug: "baby-lotion-200ml",
			Description: "Fragrance free.", Status: model.ProductActive,
			BrandID: "0192f5a0-0000-7000-8000-000000000001", CategoryID: categoryEN, ListingPrice: 700000, Brand: nhaBe,
			// every supported locale gets a slug, so the language switcher always has a target
			Slugs: []model.LocalizedSlug{{Locale: model.LocaleEN, Slug: "baby-lotion-200ml"}, {Locale: model.LocaleVI, Slug: "baby-lotion-200ml"}},
			Skus:  []model.Sku{{ID: skuLotion, Code: "LOTION-200", VariantLabel: "Pack of 2", Active: true}},
		}
		if !reflect.DeepEqual(p, want) {
			t.Errorf("got  %+v\nwant %+v", p, want)
		}
	})

	t.Run("RatingSummary counts active products only", func(t *testing.T) {
		got, err := products.RatingSummary(ctx)
		if err != nil || got != (model.RatingSummary{Sum: 14, Count: 3}) {
			t.Errorf("summary = %+v, %v; want sum 14 over 3 ratings (the draft's 5 excluded)", got, err)
		}
	})

	t.Run("SearchActiveProducts finds a typo, a missing accent, or a case difference", func(t *testing.T) {
		for _, q := range []string{"sua cong thuc", "sua cong thuk", "sưa công thứ", "SỮA CÔNG THỨC", "sua"} { // "sua": `<%` matches a long name, `%` (0.14 < 0.3) would not
			ps, err := products.SearchActiveProducts(ctx, q, model.LocaleVI, 24)
			if err != nil || !slices.Contains(ids(ps), formulaID) {
				t.Errorf("%q: got %v, %v; want the formula", q, ids(ps), err)
			}
		}
		ps, _ := products.SearchActiveProducts(ctx, "sua cong thuk", model.LocaleVI, 24)
		if len(ps) != 1 || ps[0].Name != "Sữa công thức số 1 hữu cơ 800g" || ps[0].Locale != model.LocaleVI || ps[0].Status != model.ProductActive {
			t.Errorf("rare typo: got %+v, want only the formula, in vi", ps)
		}
	})

	t.Run("SearchActiveProducts leaves out drafts and products without en", func(t *testing.T) {
		for _, q := range []string{"thu nghiem", "khan uot"} { // the draft's name; the vi-only product's name
			if ps, err := products.SearchActiveProducts(ctx, q, model.LocaleVI, 24); err != nil || len(ps) != 0 {
				t.Errorf("%q: got %v, %v; want nothing", q, ids(ps), err)
			}
		}
	})

	t.Run("SearchActiveProducts finds an en-only product from vi and returns it in en", func(t *testing.T) {
		ps, err := products.SearchActiveProducts(ctx, "baby lotion", model.LocaleVI, 24)
		if err != nil || len(ps) != 1 || ps[0].ID != lotionID || ps[0].Locale != model.LocaleEN || ps[0].Name != "Baby lotion 200ml" {
			t.Errorf("got %+v, %v", ps, err)
		}
	})

	t.Run("SearchActiveProducts returns each product once, in the requested locale", func(t *testing.T) {
		ps, err := products.SearchActiveProducts(ctx, "formula", model.LocaleVI, 24) // matches only the en name
		if err != nil || len(ps) != 1 || ps[0].ID != formulaID || ps[0].Locale != model.LocaleVI {
			t.Errorf("got %+v, %v; want the formula once, shown in vi", ps, err)
		}
		ps, err = products.SearchActiveProducts(ctx, "organic infant formula", model.LocaleEN, 24)
		if err != nil || len(ps) != 1 || ps[0].ID != formulaID || ps[0].Locale != model.LocaleEN {
			t.Errorf("en: got %+v, %v", ps, err)
		}
		if ps, err = products.SearchActiveProducts(ctx, "sua cong thuc", model.LocaleEN, 24); err != nil || len(ps) != 0 {
			t.Errorf("an en reader does not search vi names: got %v, %v", ids(ps), err)
		}
	})

	t.Run("an unpriced draft has zero listing price", func(t *testing.T) {
		p, err := products.GetProduct(ctx, draftID, model.LocaleVI)
		if err != nil || p.Status != model.ProductDraft || p.ListingPrice != 0 {
			t.Errorf("draft = %+v, %v (the service hides drafts, not the repository)", p, err)
		}
	})

	t.Run("a missing product, or one without en, is ErrNotFound", func(t *testing.T) {
		if _, err := products.GetProduct(ctx, "0192f5a0-0000-7000-8000-0000000000ff", model.LocaleVI); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("unknown id: %v", err)
		}
		for _, l := range []model.Locale{model.LocaleVI, model.LocaleEN} {
			if _, err := products.GetProduct(ctx, viOnlyID, l); !errors.Is(err, model.ErrNotFound) {
				t.Errorf("vi-only product in %s: %v (en is required)", l, err)
			}
		}
	})

	t.Run("ResolveSlug: current slug, old slug, and the en fallback", func(t *testing.T) {
		for _, tc := range []struct {
			name, slug string
			locale     model.Locale
			want       string
		}{
			{"current vi", "sua-cong-thuc-so-1-huu-co", model.LocaleVI, formulaID},
			{"current en", "organic-infant-formula-1", model.LocaleEN, formulaID},
			{"old vi slug", "sua-cong-thuc-so-1", model.LocaleVI, formulaID},
			{"en slug read as vi (no vi translation, or the link a vi reader was given)", "organic-infant-formula-1", model.LocaleVI, formulaID},
			{"requested locale beats the en fallback", "baby-lotion-200ml", model.LocaleVI, bottleID},
			{"…and en still finds its own", "baby-lotion-200ml", model.LocaleEN, lotionID},
			{"a hidden product does not mask an active one (draft P4 has this as an old vi slug)", "organic-infant-formula-1", model.LocaleVI, formulaID},
			{"current slug beats a renamed one in the same locale", "khan-uot-chi-tieng-viet", model.LocaleVI, viOnlyID},
			{"a vi slug read as en (the language switcher keeps the path)", "sua-cong-thuc-so-1-huu-co", model.LocaleEN, formulaID},
			{"an old vi slug read as en", "sua-cong-thuc-so-1", model.LocaleEN, formulaID},
			{"draft products resolve too: the service hides them", "binh-sua-thu-nghiem", model.LocaleVI, draftID},
		} {
			if got, err := products.ResolveSlug(ctx, tc.slug, tc.locale); err != nil || got != tc.want {
				t.Errorf("%s: ResolveSlug(%q, %s) = %q, %v; want %q", tc.name, tc.slug, tc.locale, got, err, tc.want)
			}
		}
		for _, tc := range []struct {
			slug   string
			locale model.Locale
		}{
			{"no-such-slug", model.LocaleVI},
			{"", model.LocaleVI},
		} {
			if _, err := products.ResolveSlug(ctx, tc.slug, tc.locale); !errors.Is(err, model.ErrNotFound) {
				t.Errorf("ResolveSlug(%q, %s): %v, want ErrNotFound", tc.slug, tc.locale, err)
			}
		}
	})

	t.Run("GetProducts returns every product with en, any status, falling back per product", func(t *testing.T) {
		got, err := products.GetProducts(ctx, []string{formulaID, draftID, bottleID, lotionID, viOnlyID, "0192f5a0-0000-7000-8000-0000000000ff"}, model.LocaleVI)
		if err != nil {
			t.Fatal(err)
		}
		locales := map[string]model.Locale{}
		for _, p := range got {
			locales[p.ID] = p.Locale
		}
		want := map[string]model.Locale{formulaID: model.LocaleVI, draftID: model.LocaleVI, bottleID: model.LocaleVI, lotionID: model.LocaleEN}
		if !reflect.DeepEqual(locales, want) {
			t.Errorf("locales = %v, want %v (vi-only and unknown ids absent)", locales, want)
		}
		for _, p := range got { // slugs and SKUs grouped onto the right product (formula has 2 SKUs)
			if one, err := products.GetProduct(ctx, p.ID, model.LocaleVI); err != nil || !reflect.DeepEqual(p, one) {
				t.Errorf("batch %+v\nwant  %+v, %v", p, one, err)
			}
		}
	})

	t.Run("ListActiveProducts: cheapest first, category includes descendants, keyset cursor", func(t *testing.T) {
		list := func(q model.ProductQuery) []string {
			t.Helper()
			ps, err := products.ListActiveProducts(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			return ids(ps)
		}
		if got := list(model.ProductQuery{Locale: model.LocaleVI, Limit: 10}); !slices.Equal(got, []string{bottleID, formulaID, lotionID}) {
			t.Errorf("all = %v, want bottle (120k), formula (589k), lotion (700k): no draft, no vi-only (50k)", got)
		}
		if got := list(model.ProductQuery{Locale: model.LocaleVI, CategoryID: categoryRoot, Limit: 10}); len(got) != 3 {
			t.Errorf("root category = %v, want its own product and its children's", got)
		}
		if got := list(model.ProductQuery{Locale: model.LocaleVI, CategoryID: categoryChild, Limit: 10}); !slices.Equal(got, []string{formulaID}) {
			t.Errorf("child category = %v", got)
		}
		after := &model.ProductCursor{ListingPrice: 120000, ID: bottleID}
		if got := list(model.ProductQuery{Locale: model.LocaleVI, After: after, Limit: 10}); !slices.Equal(got, []string{formulaID, lotionID}) {
			t.Errorf("after the bottle = %v", got)
		}
		ps, err := products.ListActiveProducts(ctx, model.ProductQuery{Locale: model.LocaleVI, CategoryID: categoryEN, Limit: 10})
		if err != nil || len(ps) != 1 || ps[0].Locale != model.LocaleEN || ps[0].Name != "Baby lotion 200ml" {
			t.Errorf("en-only product listed for vi = %+v, %v", ps, err)
		}
		all, _ := products.ListActiveProducts(ctx, model.ProductQuery{Locale: model.LocaleVI, Limit: 10})
		if f, b := all[1], all[0]; f.Brand != nhaBe || f.AgeMax == nil || *f.AgeMax != 6 || !f.IsOrganic || b.AgeMax != nil || b.IsOrganic {
			t.Errorf("list rows carry brand, age and flags: formula %+v, bottle %+v", f, b)
		}
		if got := list(model.ProductQuery{Locale: model.LocaleVI, Limit: 1}); len(got) != 1 {
			t.Errorf("limit 1 = %v", got)
		}
	})

	t.Run("categories: roots first, every locale's slug", func(t *testing.T) {
		cats, err := categories.ListActiveCategories(ctx, model.LocaleEN)
		if err != nil {
			t.Fatal(err)
		}
		if len(cats) != 3 || cats[0].ID != categoryRoot || cats[1].ID != categoryChild || cats[2].ID != categoryEN {
			t.Fatalf("order = %+v (the vi-only category is hidden)", cats)
		}
		child := cats[1]
		if child.ParentID != categoryRoot || child.Name != "Infant formula" || !slices.Equal(child.Path, []string{categoryRoot, categoryChild}) || len(child.Slugs) != 2 {
			t.Errorf("child = %+v", child)
		}
		if cats[0].ParentID != "" {
			t.Errorf("root parent = %q, want empty", cats[0].ParentID)
		}
		got, err := categories.GetActiveCategories(ctx, []string{categoryChild}, model.LocaleVI)
		if err != nil || len(got) != 1 || got[0].Slug != "sua-cong-thuc" || got[0].Locale != model.LocaleVI {
			t.Errorf("by id = %+v, %v", got, err)
		}
	})

	t.Run("categories fall back to en and always carry every locale's slug", func(t *testing.T) {
		cats, err := categories.ListActiveCategories(ctx, model.LocaleVI)
		if err != nil {
			t.Fatal(err)
		}
		if len(cats) != 3 || cats[2].ID != categoryEN {
			t.Fatalf("vi list = %+v, want R, C, then the en-only category; the vi-only one hidden", cats)
		}
		e := cats[2]
		wantSlugs := []model.LocalizedSlug{{Locale: model.LocaleEN, Slug: "baby-care"}, {Locale: model.LocaleVI, Slug: "baby-care"}}
		if e.Locale != model.LocaleEN || e.Name != "Baby care" || e.Slug != "baby-care" || !reflect.DeepEqual(e.Slugs, wantSlugs) {
			t.Errorf("en-only category read in vi = %+v", e)
		}
	})

	// A schedule is the half-open interval [starts_at, ends_at): the first instant is inside it,
	// the last is not — otherwise a sale would run one tick long, or start one tick late.
	t.Run("pricing at the edges of a schedule", func(t *testing.T) {
		start := time.Date(2026, 11, 10, 17, 0, 0, 0, time.UTC) // flash sale on SUA1-800
		end := start.Add(24 * time.Hour)
		for _, tc := range []struct {
			name      string
			at        time.Time
			wantSale  bool
			wantStart *time.Time
		}{
			{"one microsecond before starts_at", start.Add(-time.Microsecond), false, &start},
			{"at starts_at", start, true, nil},
			{"one microsecond before ends_at", end.Add(-time.Microsecond), true, nil},
			{"at ends_at", end, false, nil},
		} {
			got, err := prices.GetSkuPricing(ctx, []string{sku800}, tc.at)
			if err != nil || len(got) != 1 {
				t.Fatalf("%s: %v, %d rows", tc.name, err, len(got))
			}
			if inSale := got[0].Current != nil; inSale != tc.wantSale {
				t.Errorf("%s: sale in effect = %v, want %v", tc.name, inSale, tc.wantSale)
			}
			if !reflect.DeepEqual(got[0].NextStart, tc.wantStart) && (got[0].NextStart == nil || tc.wantStart == nil || !got[0].NextStart.Equal(*tc.wantStart)) {
				t.Errorf("%s: next start = %v, want %v", tc.name, got[0].NextStart, tc.wantStart)
			}
		}
	})

	// Many products share a price; the cursor is (price, id), so a page boundary inside a run of
	// equal prices must neither skip nor repeat a product. Rolled back: the other subtests read
	// the shared seed.
	t.Run("keyset pages cross a run of equal prices without loss or repeats", func(t *testing.T) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for i := 0; i < 5; i++ {
			id := fmt.Sprintf("0192f5a0-0000-7000-8000-0000000001%02d", i)
			if _, err := tx.Exec(ctx, `INSERT INTO products (id, brand_id, category_id, category_path, status, listing_price)
				SELECT $1, brand_id, category_id, category_path, 'ACTIVE', 589000 FROM products WHERE id = $2`, id, formulaID); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO product_translations (product_id, locale, name, slug) VALUES ($1, 'en', $2, $2)`, id, "tie-"+id); err != nil {
				t.Fatal(err)
			}
		}
		tied := repository.NewProducts(tx)
		all, err := tied.ListActiveProducts(ctx, model.ProductQuery{Locale: model.LocaleEN, Limit: 100})
		if err != nil || len(all) != 8 { // bottle, formula, 5 tied at 589k, lotion
			t.Fatalf("all = %d products, %v", len(all), err)
		}
		var paged []string
		var after *model.ProductCursor
		for range all { // at most one page per product: a stuck cursor fails below instead of hanging
			page, err := tied.ListActiveProducts(ctx, model.ProductQuery{Locale: model.LocaleEN, Limit: 2, After: after})
			if err != nil {
				t.Fatal(err)
			}
			if len(page) == 0 {
				break
			}
			paged = append(paged, ids(page)...)
			last := page[len(page)-1]
			after = &model.ProductCursor{ListingPrice: last.ListingPrice, ID: last.ID}
		}
		if !slices.Equal(paged, ids(all)) {
			t.Errorf("pages of 2 = %v\nfull list  = %v", paged, ids(all))
		}
	})

	t.Run("pricing inputs at an instant", func(t *testing.T) {
		at := time.Date(2026, 11, 11, 12, 0, 0, 0, time.FixedZone("ICT", 7*3600))
		got, err := prices.GetSkuPricing(ctx, []string{sku800, sku400, skuBottle, skuDraft, "0192f5a0-0000-7000-8000-0000000000ff"}, at)
		if err != nil {
			t.Fatal(err)
		}
		bySku := map[string]model.SkuPricing{}
		for _, p := range got {
			bySku[p.SkuID] = p
		}
		if len(bySku) != 4 {
			t.Fatalf("got %d SKUs, want 4 (unknown one left out)", len(bySku))
		}
		flash := bySku[sku800]
		if flash.Current == nil || flash.Current.Price != 499000 || flash.Current.Source != model.PriceFlashSale ||
			!flash.Current.EndsAt.Equal(time.Date(2026, 11, 11, 17, 0, 0, 0, time.UTC)) || flash.CompareAtPrice != 650000 {
			t.Errorf("SUA1-800 during the flash sale = %+v (current %+v)", flash, flash.Current)
		}
		// product-level inputs: owner, status and the §13 flag (P3 is restricted formula)
		if flash.ProductID != formulaID || !flash.ProductActive || !flash.PromotionRestricted || flash.Current.SourceRef != flashSaleID {
			t.Errorf("SUA1-800 product inputs = %+v (current %+v)", flash, flash.Current)
		}
		if d := bySku[skuDraft]; !d.Active || d.ProductActive || d.ProductID != draftID {
			t.Errorf("DRAFT-1 (active SKU, draft product) = %+v", d)
		}
		if b := bySku[skuBottle]; b.Current != nil || b.PromotionRestricted || b.NextStart == nil || !b.NextStart.Equal(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)) {
			t.Errorf("BINH-120 before its campaign = %+v", b)
		}
		if s := bySku[sku400]; s.Current != nil || s.NextStart != nil || s.Active || s.CompareAtPrice != 0 || s.RegularPrice != 329000 {
			t.Errorf("SUA1-400 (inactive, no schedule) = %+v", s)
		}
	})
}

// Equal distance and similarity: the product id decides, so the order never changes between runs.
func TestSearchActiveProductsOrdersTiesByID(t *testing.T) {
	pool := newDB(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// inserted in reverse id order, so heap order alone would give the wrong answer
	for _, n := range []string{"c", "b", "a"} {
		pid := "0192f5a0-0000-7000-8000-0000000000" + n + "0"
		if _, err := tx.Exec(ctx, `INSERT INTO products (id, brand_id, category_id, category_path, status, listing_price)
			VALUES ($1, '0192f5a0-0000-7000-8000-000000000001', $2, ARRAY[$2]::uuid[], 'ACTIVE', 1000)`, pid, categoryRoot); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO product_translations (product_id, locale, name, slug) VALUES ($1, 'en', 'Tã dán Bobby', $2)`, pid, "bobby-"+n); err != nil {
			t.Fatal(err)
		}
	}

	ps, err := repository.NewProducts(tx).SearchActiveProducts(ctx, "ta dan bobby", model.LocaleVI, 24)

	want := []string{"0192f5a0-0000-7000-8000-0000000000a0", "0192f5a0-0000-7000-8000-0000000000b0", "0192f5a0-0000-7000-8000-0000000000c0"}
	if err != nil || !reflect.DeepEqual(ids(ps), want) {
		t.Errorf("got %v, %v; want %v", ids(ps), err, want)
	}
}

// The closer name comes first even though its id is larger, and a product whose vi and en names
// both match is one row, not two.
func TestSearchActiveProductsRanksByDistanceAndDedupes(t *testing.T) {
	pool := newDB(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	const near, far = "0192f5a0-0000-7000-8000-0000000000f2", "0192f5a0-0000-7000-8000-0000000000f1"
	for _, p := range []struct{ id, vi, en string }{{far, "Tã dán Bobbie siêu mềm size L", "Diaper Bobbie"}, {near, "Tã dán Bobby", "Ta dan Bobby"}} {
		if _, err := tx.Exec(ctx, `INSERT INTO products (id, brand_id, category_id, category_path, status, listing_price)
			VALUES ($1, '0192f5a0-0000-7000-8000-000000000001', $2, ARRAY[$2]::uuid[], 'ACTIVE', 1000)`, p.id, categoryRoot); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO product_translations (product_id, locale, name, slug) VALUES ($1, 'vi', $2, $3), ($1, 'en', $4, $5)`,
			p.id, p.vi, "vi-"+p.id, p.en, "en-"+p.id); err != nil {
			t.Fatal(err)
		}
	}

	ps, err := repository.NewProducts(tx).SearchActiveProducts(ctx, "ta dan bobby", model.LocaleVI, 24)

	if err != nil || !reflect.DeepEqual(ids(ps), []string{near, far}) {
		t.Errorf("got %v, %v; want [%s %s]", ids(ps), err, near, far)
	}
}

func TestImagesInSortOrderAndAbsentWhenNone(t *testing.T) {
	pool := newDB(t)
	ctx := context.Background()
	for i, key := range []string{"products/a/second.jpg", "products/a/first.jpg"} {
		if _, err := pool.Exec(ctx, `INSERT INTO product_images (id, product_id, storage_key, sort_order) VALUES ($1, $2, $3, $4)`,
			uuid.NewString(), formulaID, key, 1-i); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repository.NewProducts(pool).Images(ctx, []string{formulaID, lotionID})
	want := map[string][]string{formulaID: {"products/a/first.jpg", "products/a/second.jpg"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("images = %v, %v; want %v", got, err, want)
	}
}
