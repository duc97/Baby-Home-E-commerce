package handler_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// fakeCatalog stands in for the service layer.
type fakeCatalog struct {
	gotList    model.ListRequest
	err        error
	gotLocale  model.Locale
	gotSlug    string
	gotToken   string
	product    model.Product
	page       model.ProductPage
	categories []model.Category
	prices     []model.SkuPrice
	ratings    model.RatingSummary
	gotQuery   string
	stock      []string // the stock calls that reached the service
}

func (f *fakeCatalog) GetProduct(_ context.Context, id string, l model.Locale) (model.Product, error) {
	f.gotLocale = l
	p := f.product
	p.ID = id
	return p, f.err
}

func (f *fakeCatalog) GetProductBySlug(_ context.Context, slug string, l model.Locale) (model.Product, error) {
	f.gotLocale, f.gotSlug = l, slug
	return f.product, f.err
}

func (f *fakeCatalog) GetProducts(_ context.Context, _ []string, l model.Locale) ([]model.Product, error) {
	f.gotLocale = l
	return []model.Product{f.product}, f.err
}

func (f *fakeCatalog) ListProducts(_ context.Context, r model.ListRequest) (model.ProductPage, error) {
	f.gotLocale, f.gotToken, f.gotList = r.Locale, r.PageToken, r
	return f.page, f.err
}

func (f *fakeCatalog) SearchProducts(_ context.Context, l model.Locale, query string) ([]model.Product, error) {
	f.gotLocale, f.gotQuery = l, query
	return f.page.Products, f.err
}

func (f *fakeCatalog) GetCategories(_ context.Context, _ []string, l model.Locale) ([]model.Category, error) {
	f.gotLocale = l
	return f.categories, f.err
}

func (f *fakeCatalog) ListCategories(_ context.Context, l model.Locale) ([]model.Category, error) {
	f.gotLocale = l
	return f.categories, f.err
}

func (f *fakeCatalog) GetRatingSummary(context.Context) (model.RatingSummary, error) {
	return f.ratings, f.err
}

func (f *fakeCatalog) GetProductImages(context.Context, []string) (map[string][]string, error) {
	return map[string][]string{"p1": {"products/p1/a.jpg"}}, f.err
}

func (f *fakeCatalog) GetPrices(context.Context, []string) ([]model.SkuPrice, error) {
	return f.prices, f.err
}

func (f *fakeCatalog) GetAvailability(context.Context, []string) ([]model.StockLine, error) {
	return []model.StockLine{{SkuID: "s1", Qty: 7}}, f.err
}

// client serves the handler over a real HTTP server and returns a real connect client.
func client(t *testing.T, uc *fakeCatalog) (catalogv1connect.CatalogServiceClient, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	logger, err := logging.New(&logs, logging.Config{Service: "catalog", Env: "dev", Format: logging.FormatJSON})
	if err != nil {
		t.Fatal(err)
	}
	path, h := catalogv1connect.NewCatalogServiceHandler(handler.NewCatalogServer(uc, logger))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return catalogv1connect.NewCatalogServiceClient(srv.Client(), srv.URL), &logs
}

// A product without a vi translation comes back in en: the response must say en, not echo
// the requested locale, so the frontend can mark the fallback text (lang="en").
func TestGetProductReportsTheFallbackLocale(t *testing.T) {
	uc := &fakeCatalog{product: model.Product{Locale: model.LocaleEN, Name: "Baby lotion"}}
	c, _ := client(t, uc)

	resp, err := c.GetProduct(context.Background(), connect.NewRequest(&catalogv1.GetProductRequest{Id: "p1", Locale: catalogv1.Locale_LOCALE_VI}))

	if err != nil {
		t.Fatal(err)
	}
	if uc.gotLocale != model.LocaleVI || resp.Msg.GetProduct().GetLocale() != catalogv1.Locale_LOCALE_EN {
		t.Errorf("asked %q, answered %v", uc.gotLocale, resp.Msg.GetProduct().GetLocale())
	}
}

// The handler passes the requested slug through and answers with the product's current one:
// that difference is how the caller knows to redirect.
func TestGetProductBySlugReturnsTheCurrentSlug(t *testing.T) {
	uc := &fakeCatalog{product: model.Product{Locale: model.LocaleVI, Name: "Formula", Slug: "new-slug"}}
	c, _ := client(t, uc)

	resp, err := c.GetProductBySlug(context.Background(), connect.NewRequest(&catalogv1.GetProductBySlugRequest{Slug: "old-slug", Locale: catalogv1.Locale_LOCALE_VI}))

	if err != nil || resp.Msg.GetProduct().GetSlug() != "new-slug" || uc.gotSlug != "old-slug" || uc.gotLocale != model.LocaleVI {
		t.Fatalf("GetProductBySlug = %v, %v (locale %q)", resp, err, uc.gotLocale)
	}
}

func TestGetProductBySlugMapsNotFound(t *testing.T) {
	c, _ := client(t, &fakeCatalog{err: model.ErrNotFound})

	_, err := c.GetProductBySlug(context.Background(), connect.NewRequest(&catalogv1.GetProductBySlugRequest{Slug: "x", Locale: catalogv1.Locale_LOCALE_VI}))

	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("code = %v, want NotFound", connect.CodeOf(err))
	}
}

func TestGetProductMapsTheModelToTheContract(t *testing.T) {
	uc := &fakeCatalog{product: model.Product{
		Locale: model.LocaleEN, Name: "Formula", Slug: "formula", BrandID: "b", CategoryID: "c",
		ListingPrice: 589000, PromotionRestricted: true, Brand: model.Brand{ID: "b", Name: "Nhà Bé", Slug: "nha-be"},
		AgeMax: new(int32), IsBpaFree: true,
		Slugs: []model.LocalizedSlug{{Locale: model.LocaleVI, Slug: "sua"}, {Locale: model.LocaleEN, Slug: "formula"}},
		Skus:  []model.Sku{{ID: "s1", Code: "SUA-800", VariantLabel: "800g can", Active: true}},
	}}
	c, _ := client(t, uc)

	resp, err := c.GetProduct(context.Background(), connect.NewRequest(&catalogv1.GetProductRequest{Id: "p1", Locale: catalogv1.Locale_LOCALE_EN}))

	if err != nil {
		t.Fatal(err)
	}
	p := resp.Msg.GetProduct()
	if uc.gotLocale != model.LocaleEN || p.GetId() != "p1" || p.GetLocale() != catalogv1.Locale_LOCALE_EN ||
		p.GetListingPriceVnd() != 589000 || !p.GetPromotionRestricted() || p.GetBrandId() != "b" {
		t.Errorf("product = %v (locale passed %q)", p, uc.gotLocale)
	}
	if p.GetBrand().GetName() != "Nhà Bé" || p.AgeMaxMonths == nil || !p.GetIsBpaFree() || p.GetIsOrganic() {
		t.Errorf("brand, age, flags = %v", p)
	}
	if len(p.GetSlugs()) != 2 || p.GetSlugs()[0].GetLocale() != catalogv1.Locale_LOCALE_VI || p.GetSlugs()[0].GetSlug() != "sua" {
		t.Errorf("slugs = %v", p.GetSlugs())
	}
	if len(p.GetSkus()) != 1 || p.GetSkus()[0].GetSkuCode() != "SUA-800" || p.GetSkus()[0].GetVariantLabel() != "800g can" {
		t.Errorf("skus = %v", p.GetSkus())
	}
}

func TestUnspecifiedLocaleReachesTheServiceAsInvalid(t *testing.T) {
	uc := &fakeCatalog{err: fmt.Errorf("%w: locale", model.ErrInvalidArgument)}
	c, _ := client(t, uc)

	_, err := c.ListCategories(context.Background(), connect.NewRequest(&catalogv1.ListCategoriesRequest{}))

	if uc.gotLocale != "" || connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("locale %q, code %v; want the empty locale passed through and rejected", uc.gotLocale, connect.CodeOf(err))
	}
}

func TestDomainErrorsMapToConnectCodes(t *testing.T) {
	for _, tc := range []struct {
		err      error
		code     connect.Code
		hidden   string // must not reach the caller
		errorLog bool   // logged at ERROR
	}{
		{fmt.Errorf("%w: bad id", model.ErrInvalidArgument), connect.CodeInvalidArgument, "", false},
		// a draft and a missing product must look the same from outside (B1.6)
		{fmt.Errorf("product is DRAFT: %w", model.ErrNotFound), connect.CodeNotFound, "DRAFT", false},
		{errors.New("dial tcp 10.0.3.7:5432: connection refused"), connect.CodeInternal, "10.0.3.7", true},
		// Postgres cannot take the query: the gateway's circuit breaker needs UNAVAILABLE for this
		{&net.OpError{Op: "dial", Err: errors.New("10.0.3.7:5432: connection refused")}, connect.CodeUnavailable, "10.0.3.7", true},
		{fmt.Errorf("query: %w", &pgconn.PgError{Code: "57P01", Message: "terminating connection"}), connect.CodeUnavailable, "terminating", true},
		{&pgconn.PgError{Code: "08006", Message: "connection failure"}, connect.CodeUnavailable, "connection failure", true},
		{fmt.Errorf("search: %w", model.ErrBusy), connect.CodeResourceExhausted, "", false},
		// a rejected query is a bug in a query, not an outage
		{&pgconn.PgError{Code: "23505", Message: "duplicate key"}, connect.CodeInternal, "duplicate", true},
		// the client went away or ran out of time: not our failure, no ERROR line
		{fmt.Errorf("query: %w", context.Canceled), connect.CodeCanceled, "", false},
		{fmt.Errorf("query: %w", context.DeadlineExceeded), connect.CodeDeadlineExceeded, "", false},
	} {
		c, logs := client(t, &fakeCatalog{err: tc.err})

		_, err := c.GetProduct(context.Background(), connect.NewRequest(&catalogv1.GetProductRequest{Id: "x", Locale: catalogv1.Locale_LOCALE_VI}))

		if connect.CodeOf(err) != tc.code {
			t.Errorf("%v: code = %v, want %v", tc.err, connect.CodeOf(err), tc.code)
		}
		if tc.hidden != "" && strings.Contains(err.Error(), tc.hidden) {
			t.Errorf("%v: detail %q leaked to the caller: %v", tc.err, tc.hidden, err)
		}
		if got := strings.Contains(logs.String(), `"level":"ERROR"`); got != tc.errorLog {
			t.Errorf("%v: logged at ERROR = %v, want %v: %s", tc.err, got, tc.errorLog, logs)
		}
		if tc.errorLog && !strings.Contains(logs.String(), tc.hidden) {
			t.Errorf("%v: the detail was not logged for us: %s", tc.err, logs)
		}
	}
}

func TestListProductsPassesThePageTokenBothWays(t *testing.T) {
	uc := &fakeCatalog{page: model.ProductPage{Products: []model.Product{{ID: "p1"}}, NextPageToken: "next"}}
	c, _ := client(t, uc)

	resp, err := c.ListProducts(context.Background(), connect.NewRequest(&catalogv1.ListProductsRequest{
		Locale: catalogv1.Locale_LOCALE_VI, PageToken: "prev",
	}))

	if err != nil || uc.gotToken != "prev" || resp.Msg.GetNextPageToken() != "next" || len(resp.Msg.GetProducts()) != 1 {
		t.Errorf("resp = %v, err %v, token passed %q", resp, err, uc.gotToken)
	}
}

func TestListProductsMapsFiltersSortAndFacets(t *testing.T) {
	limit := int64(500000)
	uc := &fakeCatalog{page: model.ProductPage{PriceFacets: []model.PriceFacet{{Min: 0, Max: &limit, Count: 3}, {Min: 500000, Count: 1}}}}
	c, _ := client(t, uc)
	from, to, minP := int32(6), int32(12), int64(1000)

	resp, err := c.ListProducts(context.Background(), connect.NewRequest(&catalogv1.ListProductsRequest{
		Locale: catalogv1.Locale_LOCALE_VI, Sort: catalogv1.ProductSort_PRODUCT_SORT_BESTSELLER, Audience: catalogv1.Audience_AUDIENCE_PREGNANCY,
		MinPriceVnd: &minP, AgeFromMonths: &from, AgeToMonths: &to, IncludePriceFacets: true,
	}))

	got := uc.gotList
	if err != nil || got.Sort != model.SortBestseller || got.Filter.Audience != model.AudiencePregnancy || !got.PriceFacets ||
		*got.Filter.MinPrice != 1000 || got.Filter.MaxPrice != nil || *got.Filter.AgeFrom != 6 || *got.Filter.AgeTo != 12 {
		t.Errorf("request passed = %+v, err %v", got, err)
	}
	f := resp.Msg.GetPriceFacets()
	if len(f) != 2 || f[0].GetMaxVnd() != 500000 || f[0].GetCount() != 3 || f[1].MaxVnd != nil || f[1].GetMinVnd() != 500000 {
		t.Errorf("facets = %v", f)
	}
	if _, err := c.ListProducts(context.Background(), connect.NewRequest(&catalogv1.ListProductsRequest{Sort: 99})); err != nil || uc.gotList.Sort == model.SortPriceAsc {
		t.Errorf("an unknown sort must reach the service as one it refuses, got %q (err %v)", uc.gotList.Sort, err)
	}
}

func TestCategoriesMapParentAndPath(t *testing.T) {
	uc := &fakeCatalog{categories: []model.Category{{ID: "c2", ParentID: "c1", Path: []string{"c1", "c2"}, Locale: model.LocaleVI, Name: "Sữa", SortOrder: 3}}}
	c, _ := client(t, uc)

	resp, err := c.GetCategories(context.Background(), connect.NewRequest(&catalogv1.GetCategoriesRequest{Ids: []string{"c2"}, Locale: catalogv1.Locale_LOCALE_VI}))

	if err != nil {
		t.Fatal(err)
	}
	got := resp.Msg.GetCategories()[0]
	if got.GetParentId() != "c1" || len(got.GetPath()) != 2 || got.GetSortOrder() != 3 || got.GetName() != "Sữa" {
		t.Errorf("category = %v", got)
	}
}

func TestPricesMapSourceAndValidity(t *testing.T) {
	until := time.Date(2026, 11, 11, 17, 0, 0, 0, time.UTC)
	uc := &fakeCatalog{prices: []model.SkuPrice{
		{SkuID: "s1", ProductID: "p1", Price: 499000, RegularPrice: 589000, CompareAtPrice: 650000, Source: model.PriceFlashSale,
			SourceRef: "fs-1", ValidUntil: until, Active: true, PromotionRestricted: true},
		{SkuID: "s2", Price: 90000, RegularPrice: 90000, Source: model.PriceRegular, Active: true},
	}}
	c, _ := client(t, uc)

	resp, err := c.GetPrices(context.Background(), connect.NewRequest(&catalogv1.GetPricesRequest{SkuIds: []string{"s1", "s2"}}))

	if err != nil {
		t.Fatal(err)
	}
	flash, regular := resp.Msg.GetPrices()[0], resp.Msg.GetPrices()[1]
	if flash.GetPriceVnd() != 499000 || flash.GetSource() != catalogv1.PriceSource_PRICE_SOURCE_FLASH_SALE ||
		!flash.GetValidUntil().AsTime().Equal(until) || flash.GetCompareAtPriceVnd() != 650000 {
		t.Errorf("flash = %v", flash)
	}
	if regular.GetSource() != catalogv1.PriceSource_PRICE_SOURCE_REGULAR || regular.GetValidUntil() != nil {
		t.Errorf("regular = %v, want no valid_until when nothing is planned", regular)
	}
}

func TestGetRatingSummaryMapsTheTotals(t *testing.T) {
	c, _ := client(t, &fakeCatalog{ratings: model.RatingSummary{Sum: 14, Count: 3}})
	resp, err := c.GetRatingSummary(context.Background(), connect.NewRequest(&catalogv1.GetRatingSummaryRequest{}))
	if err != nil || resp.Msg.GetRatingSum() != 14 || resp.Msg.GetRatingCount() != 3 {
		t.Errorf("resp = %v, %v", resp, err)
	}
}

func TestGetProductImagesMapsTheKeys(t *testing.T) {
	c, _ := client(t, &fakeCatalog{})
	resp, err := c.GetProductImages(context.Background(), connect.NewRequest(&catalogv1.GetProductImagesRequest{ProductIds: []string{"p1"}}))
	if err != nil || len(resp.Msg.GetImages()) != 1 || resp.Msg.GetImages()[0].GetStorageKeys()[0] != "products/p1/a.jpg" {
		t.Errorf("resp = %v, %v", resp, err)
	}
}

func TestSearchProductsPassesTheQueryAndMapsInvalidArgument(t *testing.T) {
	uc := &fakeCatalog{page: model.ProductPage{Products: []model.Product{{ID: "p1", Name: "Sữa"}}}}
	c, _ := client(t, uc)

	resp, err := c.SearchProducts(context.Background(), connect.NewRequest(&catalogv1.SearchProductsRequest{Locale: catalogv1.Locale_LOCALE_VI, Query: "sua"}))

	if err != nil || uc.gotQuery != "sua" || uc.gotLocale != model.LocaleVI || len(resp.Msg.GetProducts()) != 1 || resp.Msg.GetProducts()[0].GetName() != "Sữa" {
		t.Errorf("resp %v, query %q, locale %q, err %v", resp, uc.gotQuery, uc.gotLocale, err)
	}

	uc.err = fmt.Errorf("%w: query", model.ErrInvalidArgument)
	_, err = c.SearchProducts(context.Background(), connect.NewRequest(&catalogv1.SearchProductsRequest{}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("code = %v, want INVALID_ARGUMENT", connect.CodeOf(err))
	}
}

func TestGetAvailabilityReturnsTheQuantities(t *testing.T) {
	c, _ := client(t, &fakeCatalog{})
	resp, err := c.GetAvailability(context.Background(), connect.NewRequest(&catalogv1.GetAvailabilityRequest{SkuIds: []string{"s1"}}))
	if err != nil || len(resp.Msg.GetAvailability()) != 1 || resp.Msg.GetAvailability()[0].GetAvailableQty() != 7 {
		t.Fatalf("got %v, %v", resp, err)
	}
}
