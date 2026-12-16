package service_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

// Hand-written fakes for the repositories: no Postgres, no Docker.

type fakeProducts struct {
	byID           map[string]model.Product
	slugs          map[string]string // slug → product id
	err            error
	calls          int
	lastQuery      model.ProductQuery
	lastFacetQuery model.ProductQuery
	listed         []model.Product // what ListActiveProducts returns
	ratings        model.RatingSummary
	searched       string        // the query SearchActiveProducts last got
	entered        chan struct{} // when set, SearchActiveProducts signals here, then blocks on hold
	hold           chan struct{}
}

func (f *fakeProducts) GetProduct(_ context.Context, id string, locale model.Locale) (model.Product, error) {
	f.calls++
	if f.err != nil {
		return model.Product{}, f.err
	}
	p, ok := f.byID[id]
	if !ok {
		return model.Product{}, model.ErrNotFound
	}
	p.Locale = locale
	return p, nil
}

func (f *fakeProducts) ResolveSlug(_ context.Context, slug string, _ model.Locale) (string, error) {
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	id, ok := f.slugs[slug]
	if !ok {
		return "", model.ErrNotFound
	}
	return id, nil
}

func (f *fakeProducts) GetProducts(_ context.Context, ids []string, _ model.Locale) ([]model.Product, error) {
	f.calls++
	var out []model.Product
	for _, id := range ids {
		if p, ok := f.byID[id]; ok {
			out = append(out, p)
		}
	}
	return out, f.err
}

func (f *fakeProducts) Images(context.Context, []string) (map[string][]string, error) {
	return map[string][]string{}, f.err
}

func (f *fakeProducts) RatingSummary(context.Context) (model.RatingSummary, error) {
	return f.ratings, f.err
}

func (f *fakeProducts) ListActiveProducts(_ context.Context, q model.ProductQuery) ([]model.Product, error) {
	f.calls++
	f.lastQuery = q
	return f.listed[:min(len(f.listed), q.Limit)], f.err
}

func (f *fakeProducts) PriceBucketCounts(_ context.Context, q model.ProductQuery, _ [3]int64) ([4]int64, error) {
	f.calls++
	f.lastFacetQuery = q
	return [4]int64{1, 2, 3, 4}, f.err
}

func (f *fakeProducts) SearchActiveProducts(_ context.Context, query string, _ model.Locale, limit int) ([]model.Product, error) {
	if f.hold != nil {
		f.entered <- struct{}{}
		<-f.hold
		return nil, nil
	}
	f.calls++
	f.searched = query
	return f.listed[:min(len(f.listed), limit)], f.err
}

type fakeCategories struct {
	cats    []model.Category
	parents map[string]bool // ids that have sub-categories
}

func (f *fakeCategories) HasChildren(_ context.Context, id string) (bool, error) {
	return f.parents[id], nil
}

func (f *fakeCategories) ListActiveCategories(context.Context, model.Locale) ([]model.Category, error) {
	return f.cats, nil
}

func (f *fakeCategories) GetActiveCategories(_ context.Context, ids []string, _ model.Locale) ([]model.Category, error) {
	var out []model.Category
	for _, c := range f.cats {
		if slices.Contains(ids, c.ID) {
			out = append(out, c)
		}
	}
	return out, nil
}

type fakePrices struct {
	pricing []model.SkuPricing
	at      time.Time
}

func (f *fakePrices) GetSkuPricing(_ context.Context, _ []string, at time.Time) ([]model.SkuPricing, error) {
	f.at = at
	return f.pricing, nil
}

func i64(n int64) *int64 { return &n }
func i32(n int32) *int32 { return &n }

func id(n int) string { return fmt.Sprintf("0192f5a0-0000-7000-8000-%012d", n) }

func product(n int, status model.ProductStatus) model.Product {
	return model.Product{ID: id(n), Name: fmt.Sprintf("p%d", n), Status: status, ListingPrice: int64(100000 * n)}
}

var now = time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)

func newCatalog(p *fakeProducts, c *fakeCategories, pr *fakePrices) *service.Catalog {
	if p == nil {
		p = &fakeProducts{}
	}
	if c == nil {
		c = &fakeCategories{}
	}
	if pr == nil {
		pr = &fakePrices{}
	}
	return service.NewCatalog(service.Repositories{Products: p, Categories: c, Prices: pr}, func() time.Time { return now })
}

// --- GetProduct

func TestGetProductReturnsAnActiveProduct(t *testing.T) {
	repo := &fakeProducts{byID: map[string]model.Product{id(1): product(1, model.ProductActive)}}

	p, err := newCatalog(repo, nil, nil).GetProduct(context.Background(), id(1), model.LocaleVI)

	if err != nil || p.ID != id(1) || p.Locale != model.LocaleVI {
		t.Fatalf("GetProduct = %+v, %v", p, err)
	}
}

func TestDraftAndArchivedProductsDoNotExistForShoppers(t *testing.T) {
	for _, status := range []model.ProductStatus{model.ProductDraft, model.ProductArchived} {
		repo := &fakeProducts{byID: map[string]model.Product{id(1): product(1, status)}}

		_, err := newCatalog(repo, nil, nil).GetProduct(context.Background(), id(1), model.LocaleVI)

		if !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s product: err = %v, want ErrNotFound", status, err)
		}
	}
}

func TestRepositoryFailureIsPropagatedWithContext(t *testing.T) {
	boom := errors.New("connection reset")
	repo := &fakeProducts{err: boom}

	_, err := newCatalog(repo, nil, nil).GetProduct(context.Background(), id(1), model.LocaleVI)

	if !errors.Is(err, boom) || errors.Is(err, model.ErrNotFound) {
		t.Errorf("err = %v, want the repository error wrapped", err)
	}
}

func TestInvalidInputIsRejectedBeforeTheRepository(t *testing.T) {
	repo := &fakeProducts{}
	c := newCatalog(repo, nil, nil)
	ctx := context.Background()
	list := func(r model.ListRequest) func() error {
		r.Locale = model.LocaleVI
		return func() error { _, err := c.ListProducts(ctx, r); return err }
	}
	for name, call := range map[string]func() error{
		"product id not a UUID":       func() error { _, err := c.GetProduct(ctx, "p1", model.LocaleVI); return err },
		"product id with SQL":         func() error { _, err := c.GetProduct(ctx, id(1)+"'; DROP TABLE x", model.LocaleVI); return err },
		"unsupported locale":          func() error { _, err := c.GetProduct(ctx, id(1), "fr"); return err },
		"missing locale":              func() error { _, err := c.GetProducts(ctx, []string{id(1)}, ""); return err },
		"batch over 100":              func() error { _, err := c.GetProducts(ctx, make([]string, 101), model.LocaleVI); return err },
		"bad id in batch":             func() error { _, err := c.GetProducts(ctx, []string{id(1), "x"}, model.LocaleVI); return err },
		"page size over 100":          list(model.ListRequest{PageSize: 101}),
		"negative page size":          list(model.ListRequest{PageSize: -1}),
		"category id not a UUID":      list(model.ListRequest{CategoryID: "milk"}),
		"garbage page token":          list(model.ListRequest{PageToken: "not-a-token"}),
		"unknown sort":                list(model.ListRequest{Sort: "NEWEST"}),
		"unknown audience":            list(model.ListRequest{Filter: model.ProductFilter{Audience: "DOG"}}),
		"min price above max":         list(model.ListRequest{Filter: model.ProductFilter{MinPrice: i64(5), MaxPrice: i64(4)}}),
		"negative min price":          list(model.ListRequest{Filter: model.ProductFilter{MinPrice: i64(-1)}}),
		"negative max price":          list(model.ListRequest{Filter: model.ProductFilter{MaxPrice: i64(-1)}}),
		"age from alone":              list(model.ListRequest{Filter: model.ProductFilter{AgeFrom: i32(1)}}),
		"age to alone":                list(model.ListRequest{Filter: model.ProductFilter{AgeTo: i32(6)}}),
		"age from equals to":          list(model.ListRequest{Filter: model.ProductFilter{AgeFrom: i32(6), AgeTo: i32(6)}}),
		"negative age":                list(model.ListRequest{Filter: model.ProductFilter{AgeFrom: i32(-1), AgeTo: i32(6)}}),
		"age to out of range":         list(model.ListRequest{Filter: model.ProductFilter{AgeFrom: i32(0), AgeTo: i32(32768)}}),
		"prices batch over 100":       func() error { _, err := c.GetPrices(ctx, make([]string, 101)); return err },
		"availability batch over 100": func() error { _, err := c.GetAvailability(ctx, make([]string, 101)); return err },
		"bad SKU id":                  func() error { _, err := c.GetPrices(ctx, []string{"sku-1"}); return err },
		"bad category id (batch)":     func() error { _, err := c.GetCategories(ctx, []string{"c"}, model.LocaleVI); return err },
	} {
		if err := call(); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: err = %v, want ErrInvalidArgument", name, err)
		}
	}
	if repo.calls != 0 {
		t.Errorf("repository called %d times on invalid input", repo.calls)
	}
}

// --- GetProductBySlug

func TestGetProductBySlugResolvesThenReadsTheProduct(t *testing.T) {
	repo := &fakeProducts{byID: map[string]model.Product{id(1): product(1, model.ProductActive)}, slugs: map[string]string{"old-slug": id(1)}}

	p, err := newCatalog(repo, nil, nil).GetProductBySlug(context.Background(), "old-slug", model.LocaleVI)

	if err != nil || p.ID != id(1) || p.Locale != model.LocaleVI {
		t.Fatalf("GetProductBySlug = %+v, %v", p, err)
	}
}

func TestGetProductBySlugHidesInactiveAndUnknownProductsAlike(t *testing.T) {
	repo := &fakeProducts{
		byID:  map[string]model.Product{id(1): product(1, model.ProductDraft), id(2): product(2, model.ProductArchived)},
		slugs: map[string]string{"draft": id(1), "archived": id(2)},
	}
	for _, slug := range []string{"draft", "archived", "missing"} {
		if _, err := newCatalog(repo, nil, nil).GetProductBySlug(context.Background(), slug, model.LocaleEN); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("slug %q: err = %v, want ErrNotFound", slug, err)
		}
	}
}

func TestGetProductBySlugRejectsBadInputBeforeTheRepository(t *testing.T) {
	repo := &fakeProducts{}
	for name, call := range map[string]func() error{
		"empty slug": func() error {
			_, err := newCatalog(repo, nil, nil).GetProductBySlug(context.Background(), "", model.LocaleVI)
			return err
		},
		"huge slug": func() error {
			_, err := newCatalog(repo, nil, nil).GetProductBySlug(context.Background(), strings.Repeat("a", 201), model.LocaleVI)
			return err
		},
		"NUL slug": func() error {
			_, err := newCatalog(repo, nil, nil).GetProductBySlug(context.Background(), "a\x00b", model.LocaleVI)
			return err
		},
		"bad locale": func() error {
			_, err := newCatalog(repo, nil, nil).GetProductBySlug(context.Background(), "x", "fr")
			return err
		},
	} {
		if err := call(); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: err = %v, want ErrInvalidArgument", name, err)
		}
	}
	if repo.calls != 0 {
		t.Errorf("repository called %d times for invalid input", repo.calls)
	}
}

// --- GetProducts (DataLoader batch)

func TestGetProductsDropsInactiveAndDeduplicates(t *testing.T) {
	repo := &fakeProducts{byID: map[string]model.Product{
		id(1): product(1, model.ProductActive),
		id(2): product(2, model.ProductDraft),
		id(3): product(3, model.ProductActive),
	}}

	got, err := newCatalog(repo, nil, nil).GetProducts(context.Background(), []string{id(1), id(2), id(3), id(1), id(9)}, model.LocaleVI)

	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range got {
		ids = append(ids, p.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{id(1), id(3)}) {
		t.Errorf("ids = %v, want active ones once", ids)
	}
}

func TestEmptyBatchesSkipTheDatabase(t *testing.T) {
	repo := &fakeProducts{}
	got, err := newCatalog(repo, nil, nil).GetProducts(context.Background(), nil, model.LocaleVI)
	if err != nil || len(got) != 0 || repo.calls != 0 {
		t.Errorf("empty batch = %v, %v (calls %d)", got, err, repo.calls)
	}
}

// --- ListProducts

func TestListProductsPagesWithAToken(t *testing.T) {
	var all []model.Product
	for n := 1; n <= 5; n++ {
		all = append(all, product(n, model.ProductActive))
	}
	repo := &fakeProducts{listed: all}
	c := newCatalog(repo, nil, nil)

	page, err := c.ListProducts(context.Background(), model.ListRequest{Locale: model.LocaleEN, CategoryID: id(42), PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Products) != 2 || page.NextPageToken == "" {
		t.Fatalf("page 1 = %d products, token %q", len(page.Products), page.NextPageToken)
	}
	if repo.lastQuery.Limit != 3 || repo.lastQuery.CategoryID != id(42) || repo.lastQuery.Locale != model.LocaleEN {
		t.Errorf("query = %+v, want one extra row to detect the next page", repo.lastQuery)
	}

	if _, err := c.ListProducts(context.Background(), model.ListRequest{Locale: model.LocaleEN, CategoryID: id(42), PageSize: 2, PageToken: page.NextPageToken}); err != nil {
		t.Fatal(err)
	}
	if after := repo.lastQuery.After; after == nil || after.ID != id(2) || after.ListingPrice != 200000 {
		t.Errorf("cursor = %+v, want the last product of page 1", after)
	}
}

func TestLastPageHasNoToken(t *testing.T) {
	repo := &fakeProducts{listed: []model.Product{product(1, model.ProductActive)}}

	page, err := newCatalog(repo, nil, nil).ListProducts(context.Background(), model.ListRequest{Locale: model.LocaleVI})

	if err != nil || len(page.Products) != 1 || page.NextPageToken != "" {
		t.Errorf("page = %+v, %v", page, err)
	}
	if repo.lastQuery.Limit != 25 {
		t.Errorf("default page size: limit = %d, want 24 + 1", repo.lastQuery.Limit)
	}
}

func TestListProductsRoutesLeafAndParentCategories(t *testing.T) {
	repo := &fakeProducts{}
	c := newCatalog(repo, &fakeCategories{parents: map[string]bool{id(1): true}}, nil)
	for catID, leaf := range map[string]bool{id(1): false, id(2): true, "": false} {
		if _, err := c.ListProducts(context.Background(), model.ListRequest{Locale: model.LocaleEN, CategoryID: catID}); err != nil {
			t.Fatal(err)
		}
		if repo.lastQuery.CategoryIsLeaf != leaf {
			t.Errorf("category %q: leaf = %v, want %v", catID, repo.lastQuery.CategoryIsLeaf, leaf)
		}
	}
}

func TestPageTokensBelongToTheirSort(t *testing.T) {
	var all []model.Product
	for n := 1; n <= 3; n++ {
		p := product(n, model.ProductActive)
		p.SoldCount = int32(10 - n)
		all = append(all, p)
	}
	c := newCatalog(&fakeProducts{listed: all}, nil, nil)
	ctx := context.Background()
	for _, sort := range []model.ProductSort{model.SortPriceAsc, model.SortPriceDesc, model.SortBestseller} {
		page, err := c.ListProducts(ctx, model.ListRequest{Locale: model.LocaleEN, PageSize: 2, Sort: sort})
		if err != nil || page.NextPageToken == "" {
			t.Fatalf("%q: %+v, %v", sort, page, err)
		}
		for _, other := range []model.ProductSort{model.SortPriceAsc, model.SortPriceDesc, model.SortBestseller} {
			_, err := c.ListProducts(ctx, model.ListRequest{Locale: model.LocaleEN, PageSize: 2, Sort: other, PageToken: page.NextPageToken})
			if (other == sort) != (err == nil) || (other != sort && !errors.Is(err, model.ErrInvalidArgument)) {
				t.Errorf("token of %q used with %q: err %v", sort, other, err)
			}
		}
	}
}

func TestATokenWithoutASortIsPriceAscending(t *testing.T) {
	legacy := base64.RawURLEncoding.EncodeToString([]byte(`{"p":200000,"i":"` + id(2) + `"}`)) // as issued before B2.10b
	repo := &fakeProducts{}
	c := newCatalog(repo, nil, nil)

	if _, err := c.ListProducts(context.Background(), model.ListRequest{Locale: model.LocaleEN, PageToken: legacy}); err != nil {
		t.Fatal(err)
	}
	if a := repo.lastQuery.After; a == nil || a.Sort != model.SortPriceAsc || a.ListingPrice != 200000 || a.ID != id(2) {
		t.Errorf("cursor = %+v", a)
	}
	if _, err := c.ListProducts(context.Background(), model.ListRequest{Locale: model.LocaleEN, PageToken: legacy, Sort: model.SortPriceDesc}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a legacy token with price descending: %v", err)
	}
}

func TestPriceFacetsOnlyWhenAskedAndWithTheServiceBounds(t *testing.T) {
	repo := &fakeProducts{}
	c := newCatalog(repo, nil, nil)
	ctx := context.Background()

	off, err := c.ListProducts(ctx, model.ListRequest{Locale: model.LocaleEN})
	if err != nil || off.PriceFacets != nil || repo.lastFacetQuery.Locale != "" {
		t.Errorf("without the flag: %+v, %v, facet query %+v", off.PriceFacets, err, repo.lastFacetQuery)
	}
	on, err := c.ListProducts(ctx, model.ListRequest{Locale: model.LocaleEN, PriceFacets: true, Filter: model.ProductFilter{MinPrice: i64(1)}})
	if err != nil || len(on.PriceFacets) != 4 {
		t.Fatalf("facets = %+v, %v", on.PriceFacets, err)
	}
	want := []struct {
		min   int64
		max   int64 // 0 = open
		count int64
	}{{0, 200000, 1}, {200000, 500000, 2}, {500000, 1000000, 3}, {1000000, 0, 4}}
	for i, w := range want {
		f := on.PriceFacets[i]
		if f.Min != w.min || f.Count != w.count || (w.max == 0) != (f.Max == nil) || (f.Max != nil && *f.Max != w.max) {
			t.Errorf("bucket %d = %+v (max %v), want %+v", i, f, f.Max, w)
		}
	}
}

// --- categories

func TestGetCategoriesFiltersByID(t *testing.T) {
	cats := &fakeCategories{cats: []model.Category{{ID: id(1)}, {ID: id(2)}}}

	got, err := newCatalog(nil, cats, nil).GetCategories(context.Background(), []string{id(2)}, model.LocaleVI)

	if err != nil || len(got) != 1 || got[0].ID != id(2) {
		t.Errorf("got %v, %v", got, err)
	}
}

// --- GetPrices: the one place a charged price is computed (backend-plan.html §5.5)

func TestGetPricesAppliesTheRuleAtTheCurrentInstant(t *testing.T) {
	scheduleEnd := now.Add(6 * time.Hour)
	nextStart := now.Add(48 * time.Hour)
	sale := id(90)
	prices := &fakePrices{pricing: []model.SkuPricing{
		{SkuID: id(1), ProductID: id(11), RegularPrice: 589000, CompareAtPrice: 650000, Active: true, ProductActive: true,
			Current: &model.ScheduledPrice{Price: 499000, Source: model.PriceFlashSale, SourceRef: sale, EndsAt: scheduleEnd}},
		{SkuID: id(2), ProductID: id(12), RegularPrice: 120000, Active: true, ProductActive: true, NextStart: &nextStart},
		{SkuID: id(3), ProductID: id(13), RegularPrice: 90000, Active: true, ProductActive: true},
		{SkuID: id(4), ProductID: id(14), RegularPrice: 50000, Active: false, ProductActive: true},
	}}

	got, err := newCatalog(nil, nil, prices).GetPrices(context.Background(), []string{id(1), id(2), id(3), id(4)})

	if err != nil {
		t.Fatal(err)
	}
	if !prices.at.Equal(now) {
		t.Errorf("pricing asked at %v, want the service clock %v", prices.at, now)
	}
	assertPrices(t, got, map[string]model.SkuPrice{
		id(1): {SkuID: id(1), ProductID: id(11), Price: 499000, RegularPrice: 589000, CompareAtPrice: 650000,
			Source: model.PriceFlashSale, SourceRef: sale, ValidUntil: scheduleEnd, Active: true},
		id(2): {SkuID: id(2), ProductID: id(12), Price: 120000, RegularPrice: 120000, Source: model.PriceRegular, ValidUntil: nextStart, Active: true},
		id(3): {SkuID: id(3), ProductID: id(13), Price: 90000, RegularPrice: 90000, Source: model.PriceRegular, Active: true},
		id(4): {SkuID: id(4), ProductID: id(14), Price: 50000, RegularPrice: 50000, Source: model.PriceRegular, Active: false},
	})
}

// A SKU is only buyable while its product is ACTIVE: a draft or archived product's SKU keeps
// is_active = true in skus, but must not be sold (backend-plan.html §5.5).
func TestSkuOfAnInactiveProductIsNotBuyable(t *testing.T) {
	prices := &fakePrices{pricing: []model.SkuPricing{
		{SkuID: id(1), ProductID: id(11), RegularPrice: 90000, Active: true, ProductActive: false},
	}}

	got, err := newCatalog(nil, nil, prices).GetPrices(context.Background(), []string{id(1)})

	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Active {
		t.Errorf("got %+v, want the SKU reported inactive", got)
	}
}

// Formula for under-24-months may not be discounted (backend-plan.html §13): even if a schedule
// slipped in, the regular price is charged and nothing is announced as "valid until".
func TestPromotionRestrictedProductsIgnoreSchedules(t *testing.T) {
	nextStart := now.Add(48 * time.Hour)
	prices := &fakePrices{pricing: []model.SkuPricing{
		{SkuID: id(1), ProductID: id(11), RegularPrice: 575000, Active: true, ProductActive: true, PromotionRestricted: true,
			Current: &model.ScheduledPrice{Price: 499000, Source: model.PriceFlashSale, SourceRef: id(90), EndsAt: now.Add(time.Hour)}},
		{SkuID: id(2), ProductID: id(12), RegularPrice: 499000, Active: true, ProductActive: true, PromotionRestricted: true,
			NextStart: &nextStart},
	}}

	got, err := newCatalog(nil, nil, prices).GetPrices(context.Background(), []string{id(1), id(2)})

	if err != nil {
		t.Fatal(err)
	}
	assertPrices(t, got, map[string]model.SkuPrice{
		id(1): {SkuID: id(1), ProductID: id(11), Price: 575000, RegularPrice: 575000, Source: model.PriceRegular,
			Active: true, PromotionRestricted: true},
		id(2): {SkuID: id(2), ProductID: id(12), Price: 499000, RegularPrice: 499000, Source: model.PriceRegular,
			Active: true, PromotionRestricted: true},
	})
}

func assertPrices(t *testing.T, got []model.SkuPrice, want map[string]model.SkuPrice) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d prices, want %d", len(got), len(want))
	}
	for _, p := range got {
		if p != want[p.SkuID] {
			t.Errorf("%s:\n got  %+v\n want %+v", p.SkuID, p, want[p.SkuID])
		}
	}
}

func TestErrorsNameTheOffendingValue(t *testing.T) {
	_, err := newCatalog(nil, nil, nil).GetPrices(context.Background(), []string{"sku-1"})
	if err == nil || !strings.Contains(err.Error(), "sku-1") {
		t.Errorf("err = %v, want it to name the bad id", err)
	}
}

func TestGetRatingSummaryPassesTheTotalsAndWrapsErrors(t *testing.T) {
	repo := &fakeProducts{ratings: model.RatingSummary{Sum: 14, Count: 3}}
	got, err := service.NewCatalog(service.Repositories{Products: repo}, nil).GetRatingSummary(context.Background())
	if err != nil || got != repo.ratings {
		t.Errorf("summary = %+v, %v", got, err)
	}
	repo.err = errors.New("db down")
	if _, err := service.NewCatalog(service.Repositories{Products: repo}, nil).GetRatingSummary(context.Background()); !errors.Is(err, repo.err) {
		t.Errorf("err = %v, want it wrapped", err)
	}
}

func TestGetProductImagesRejectsABadIDOrTooManyIDs(t *testing.T) {
	c := service.NewCatalog(service.Repositories{Products: &fakeProducts{}}, nil)
	good := "0190a2f0-0000-7000-8000-000000000001"
	if _, err := c.GetProductImages(context.Background(), []string{good}); err != nil {
		t.Errorf("a canonical id: %v", err)
	}
	for _, ids := range [][]string{{"not-an-id"}, make([]string, 101)} {
		if _, err := c.GetProductImages(context.Background(), ids); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%d ids: err = %v, want ErrInvalidArgument", len(ids), err)
		}
	}
}

func TestSearchProductsValidatesTheQueryInCharacters(t *testing.T) {
	for _, tc := range []struct {
		name  string
		query string
		ok    bool
	}{
		{"one character", "a", true},
		{"empty", "", false},
		{"two characters", "ab", true},
		{"100 characters", strings.Repeat("a", 100), true},
		{"101 characters", strings.Repeat("a", 101), false},
		{"whitespace only", " \t\n ", false},
		{"padding does not count", "  " + strings.Repeat("a", 100) + "  ", true},
		{"padding does not make it longer", " " + strings.Repeat("a", 101) + " ", false},
		// 2 characters but 6 bytes, and 100 characters but 300 bytes: the limit is on characters
		{"two multi-byte characters", "ứa", true},
		{"100 multi-byte characters", strings.Repeat("ệ", 100), true},
		{"101 multi-byte characters", strings.Repeat("ệ", 101), false},
		{"NUL", "su\x00a", false},
	} {
		p := &fakeProducts{}
		_, err := newCatalog(p, nil, nil).SearchProducts(context.Background(), model.LocaleVI, tc.query)

		if tc.ok != (err == nil) || (!tc.ok && !errors.Is(err, model.ErrInvalidArgument)) {
			t.Errorf("%s: err = %v, want ok=%v", tc.name, err, tc.ok)
		}
		if !tc.ok && p.calls != 0 {
			t.Errorf("%s: rejected query reached the repository", tc.name)
		}
	}
}

func TestSearchProductsTrimsAndLimits(t *testing.T) {
	var many []model.Product
	for i := 1; i <= 30; i++ {
		many = append(many, product(i, model.ProductActive))
	}
	p := &fakeProducts{listed: many}

	got, err := newCatalog(p, nil, nil).SearchProducts(context.Background(), model.LocaleEN, "  sua  ")

	if err != nil || p.searched != "sua" || len(got) != 24 {
		t.Errorf("got %d products, query %q, err %v; want 24 for the trimmed query", len(got), p.searched, err)
	}
}

func TestSearchProductsRejectsAnUnknownLocale(t *testing.T) {
	_, err := newCatalog(nil, nil, nil).SearchProducts(context.Background(), "", "sua")
	if !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("err = %v, want INVALID_ARGUMENT", err)
	}
}

func TestSearchProductsFailsFastWhenTooManySearchesRun(t *testing.T) {
	p := &fakeProducts{entered: make(chan struct{}, 4), hold: make(chan struct{})}
	c := newCatalog(p, nil, nil)
	done := make(chan error)
	for range 3 {
		go func() { _, err := c.SearchProducts(context.Background(), model.LocaleVI, "sua"); done <- err }()
		<-p.entered
	}

	_, err := c.SearchProducts(context.Background(), model.LocaleVI, "sua")

	if !errors.Is(err, model.ErrBusy) {
		t.Errorf("4th search: err = %v, want ErrBusy", err)
	}
	close(p.hold)
	for range 3 {
		if err := <-done; err != nil {
			t.Errorf("running search: %v", err)
		}
	}
	if _, err := c.SearchProducts(context.Background(), model.LocaleVI, "sua"); err != nil {
		t.Errorf("after the slots free up: %v", err) // the slot is released
	}
}

// A changed config takes effect on the next search, with no restart: a shorter list, and a lower ceiling on concurrent searches.
func TestSearchLimitsFollowTheTunables(t *testing.T) {
	var many []model.Product
	for i := 1; i <= 30; i++ {
		many = append(many, product(i, model.ProductActive))
	}
	cur := model.DefaultTunables()
	p := &fakeProducts{listed: many}
	c := newCatalog(p, nil, nil).WithTunables(func() model.Tunables { return cur })
	cur.SearchLimit = 5
	if got, err := c.SearchProducts(context.Background(), model.LocaleVI, "sua"); err != nil || len(got) != 5 {
		t.Fatalf("got %d, %v; want the new limit of 5", len(got), err)
	}

	cur = model.DefaultTunables()
	cur.SearchMaxConcurrent = 1
	p = &fakeProducts{entered: make(chan struct{}, 1), hold: make(chan struct{})}
	c = newCatalog(p, nil, nil).WithTunables(func() model.Tunables { return cur })
	done := make(chan error)
	go func() { _, err := c.SearchProducts(context.Background(), model.LocaleVI, "sua"); done <- err }()
	<-p.entered
	if _, err := c.SearchProducts(context.Background(), model.LocaleVI, "sua"); !errors.Is(err, model.ErrBusy) {
		t.Errorf("2nd search with a ceiling of 1: err = %v, want ErrBusy", err)
	}
	close(p.hold)
	if err := <-done; err != nil {
		t.Errorf("running search: %v", err)
	}
}
