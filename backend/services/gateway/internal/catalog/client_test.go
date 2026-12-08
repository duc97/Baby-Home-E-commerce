package catalog_test

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/catalog"
)

// fake is a catalog server that records what it was asked and answers from its fields.
type fake struct {
	catalogv1connect.UnimplementedCatalogServiceHandler
	product    *catalogv1.Product
	page       *catalogv1.ListProductsResponse
	categories []*catalogv1.Category
	ratings    *catalogv1.GetRatingSummaryResponse
	prices     []*catalogv1.SkuPrice
	err        error
	delay      time.Duration

	gotSlug, gotRequestID string
	gotLocale             catalogv1.Locale
	gotIDs                []string
	gotPage               *catalogv1.ListProductsRequest
	hadDeadline           bool
}

func (f *fake) enter(ctx context.Context, h http.Header) error {
	f.gotRequestID = h.Get(logging.RequestIDHeader)
	_, f.hadDeadline = ctx.Deadline()
	select {
	case <-time.After(f.delay):
	case <-ctx.Done():
	}
	return f.err
}

func (f *fake) GetProductBySlug(ctx context.Context, r *connect.Request[catalogv1.GetProductBySlugRequest]) (*connect.Response[catalogv1.GetProductBySlugResponse], error) {
	f.gotSlug, f.gotLocale = r.Msg.GetSlug(), r.Msg.GetLocale()
	if err := f.enter(ctx, r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.GetProductBySlugResponse{Product: f.product}), nil
}

func (f *fake) GetRatingSummary(ctx context.Context, r *connect.Request[catalogv1.GetRatingSummaryRequest]) (*connect.Response[catalogv1.GetRatingSummaryResponse], error) {
	if err := f.enter(ctx, r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(f.ratings), nil
}

func (f *fake) GetProducts(ctx context.Context, r *connect.Request[catalogv1.GetProductsRequest]) (*connect.Response[catalogv1.GetProductsResponse], error) {
	f.gotIDs, f.gotLocale = r.Msg.GetIds(), r.Msg.GetLocale()
	if err := f.enter(ctx, r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.GetProductsResponse{Products: []*catalogv1.Product{f.product}}), nil
}

func (f *fake) GetPrices(ctx context.Context, r *connect.Request[catalogv1.GetPricesRequest]) (*connect.Response[catalogv1.GetPricesResponse], error) {
	f.gotIDs = r.Msg.GetSkuIds()
	if err := f.enter(ctx, r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.GetPricesResponse{Prices: f.prices}), nil
}

func (f *fake) GetCategories(ctx context.Context, r *connect.Request[catalogv1.GetCategoriesRequest]) (*connect.Response[catalogv1.GetCategoriesResponse], error) {
	f.gotIDs, f.gotLocale = r.Msg.GetIds(), r.Msg.GetLocale()
	if err := f.enter(ctx, r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.GetCategoriesResponse{Categories: f.categories}), nil
}

func (f *fake) ListProducts(ctx context.Context, r *connect.Request[catalogv1.ListProductsRequest]) (*connect.Response[catalogv1.ListProductsResponse], error) {
	f.gotPage = r.Msg
	if err := f.enter(ctx, r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(f.page), nil
}

func (f *fake) ListCategories(ctx context.Context, r *connect.Request[catalogv1.ListCategoriesRequest]) (*connect.Response[catalogv1.ListCategoriesResponse], error) {
	if err := f.enter(ctx, r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.ListCategoriesResponse{Categories: f.categories}), nil
}

// client serves f over gRPC on cleartext HTTP/2, as catalog does, and returns a client of it.
func client(t *testing.T, f *fake, timeout time.Duration) *catalog.Client {
	t.Helper()
	path, h := catalogv1connect.NewCatalogServiceHandler(f)
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return catalog.New(catalog.HTTPClient(), srv.URL, timeout, catalog.Resilience{MaxInFlight: 100, OpenFor: 100 * time.Millisecond, Logger: slog.New(slog.DiscardHandler)})
}

var detail = &catalogv1.Product{
	Id: "p1", Locale: catalogv1.Locale_LOCALE_EN, Name: "Formula", Slug: "formula", Description: "d",
	BrandId: "b1", CategoryId: "c1", ListingPriceVnd: 589000, PromotionRestricted: true,
	Slugs: []*catalogv1.LocalizedSlug{{Locale: catalogv1.Locale_LOCALE_VI, Slug: "sua"}, {Locale: catalogv1.Locale_LOCALE_EN, Slug: "formula"}},
	Skus:  []*catalogv1.Sku{{Id: "s1", SkuCode: "SUA-800", VariantLabel: "800g can", IsActive: true}},
	Brand: &catalogv1.Brand{Id: "b1", Name: "Nhà Bé", Slug: "nha-be"}, AgeMaxMonths: proto.Int32(6), IsOrganic: true,
}

func TestProductBySlugMapsEveryFieldAndSendsTheRequestID(t *testing.T) {
	f := &fake{product: detail}
	c := client(t, f, time.Second)

	got, err := c.ProductBySlug(logging.WithRequestID(context.Background(), "req-7"), "sua", model.LocaleVi)

	if err != nil {
		t.Fatal(err)
	}
	if f.gotSlug != "sua" || f.gotLocale != catalogv1.Locale_LOCALE_VI || f.gotRequestID != "req-7" || !f.hadDeadline {
		t.Errorf("catalog saw slug %q locale %v request id %q deadline %v", f.gotSlug, f.gotLocale, f.gotRequestID, f.hadDeadline)
	}
	if got.ID != "p1" || got.Locale != model.LocaleEn || got.Name != "Formula" || got.ListingPrice != 589000 || !got.PromotionRestricted ||
		got.BrandID != "b1" || got.CategoryID != "c1" {
		t.Errorf("product = %+v", got)
	}
	if got.Brand.Name != "Nhà Bé" || got.Brand.Slug != "nha-be" || got.AgeMinMonths != 0 || *got.AgeMaxMonths != 6 || !got.IsOrganic || got.IsBpaFree {
		t.Errorf("brand, age, flags = %+v", got)
	}
	if len(got.Slugs) != 2 || got.Slugs[0].Locale != model.LocaleVi || got.Slugs[0].Slug != "sua" {
		t.Errorf("slugs = %+v", got.Slugs)
	}
	if len(got.Skus) != 1 || got.Skus[0].Code != "SUA-800" || !got.Skus[0].IsActive {
		t.Errorf("skus = %+v", got.Skus)
	}
}

func TestAnUnsetAgeLimitIsNullAndAMissingBrandDoesNotCrash(t *testing.T) {
	c := client(t, &fake{product: &catalogv1.Product{Id: "p1"}}, time.Second)
	got, err := c.ProductBySlug(context.Background(), "p", model.LocaleEn)
	if err != nil || got.AgeMaxMonths != nil || got.Brand == nil {
		t.Errorf("age max = %v, brand = %v, %v", got.AgeMaxMonths, got.Brand, err)
	}
}

func TestADetailWithoutSkusHasAnEmptyListNotNil(t *testing.T) {
	c := client(t, &fake{product: &catalogv1.Product{Id: "p1"}}, time.Second)

	got, err := c.ProductsByIDs(context.Background(), []string{"p1"}, model.LocaleEn)

	if err != nil || got["p1"].Skus == nil || got["p1"].Slugs == nil {
		t.Errorf("product %+v, %v: nil skus or slugs would tell the resolvers to fetch again", got["p1"], err)
	}
}

// The batch reads behind the DataLoaders: keyed by id, and a product keeps the locale asked
// for even when it came back in the EN fallback.
func TestBatchReadsAreByIDAndKeepTheLocaleAskedFor(t *testing.T) {
	f := &fake{product: detail, categories: []*catalogv1.Category{{Id: "c1", Name: "Milk"}}}
	c := client(t, f, time.Second)

	ps, err := c.ProductsByIDs(context.Background(), []string{"p1", "p9"}, model.LocaleVi)
	if err != nil || len(f.gotIDs) != 2 || f.gotLocale != catalogv1.Locale_LOCALE_VI || len(ps) != 1 {
		t.Fatalf("catalog asked %v %v; got %v, %v", f.gotIDs, f.gotLocale, ps, err)
	}
	if p := ps["p1"]; p.Locale != model.LocaleEn || p.RequestedLocale != model.LocaleVi || len(p.Skus) != 1 {
		t.Errorf("p1 = %+v", p)
	}

	cats, err := c.CategoriesByIDs(context.Background(), []string{"c1"}, model.LocaleEn)
	if err != nil || cats["c1"].Name != "Milk" || f.gotLocale != catalogv1.Locale_LOCALE_EN {
		t.Errorf("categories %v, %v (locale sent %v)", cats, err, f.gotLocale)
	}
}

func TestProductsKeepsListRowsLightAndMapsThePageToken(t *testing.T) {
	f := &fake{page: &catalogv1.ListProductsResponse{Products: []*catalogv1.Product{{Id: "p1", Name: "A"}}, NextPageToken: "tok"}}
	c := client(t, f, time.Second)

	got, err := c.Products(context.Background(), model.LocaleEn, "c1", 24, "prev", model.ProductSortPriceAsc, nil, false)

	if err != nil {
		t.Fatal(err)
	}
	if f.gotPage.GetPageSize() != 24 || f.gotPage.GetPageToken() != "prev" || f.gotPage.GetCategoryId() != "c1" {
		t.Errorf("catalog was asked %v", f.gotPage)
	}
	if len(got.Nodes) != 1 || got.Nodes[0].Skus != nil || got.Nodes[0].Slugs != nil {
		t.Errorf("list rows must leave slugs and skus nil: %+v", got.Nodes)
	}
	if !got.PageInfo.HasNextPage || got.PageInfo.EndCursor == nil || *got.PageInfo.EndCursor != "tok" {
		t.Errorf("pageInfo = %+v", got.PageInfo)
	}
}

func TestProductsSendsSortFiltersAndFacetsAndMapsThem(t *testing.T) {
	limit := int64(500000)
	f := &fake{page: &catalogv1.ListProductsResponse{PriceFacets: []*catalogv1.PriceFacet{{MinVnd: 0, MaxVnd: &limit, Count: 3}, {MinVnd: 500000, Count: 1}}}}
	c := client(t, f, time.Second)
	minP, from, to, huge := int64(1000), 6, 12, 1<<32+6
	aud := model.AudienceMother

	got, err := c.Products(context.Background(), model.LocaleEn, "", 24, "", model.ProductSortBestseller,
		&model.ProductFilter{MinPrice: &minP, AgeFromMonths: &from, AgeToMonths: &to, Audience: &aud}, true)
	_, _ = c.Products(context.Background(), model.LocaleEn, "", 24, "", model.ProductSortPriceDesc, &model.ProductFilter{AgeToMonths: &huge}, false)

	r := f.gotPage
	if err != nil || r.GetSort() != catalogv1.ProductSort_PRODUCT_SORT_PRICE_DESC || r.GetIncludePriceFacets() || r.GetAgeToMonths() != math.MaxInt32 {
		t.Errorf("second request %v (err %v): sort, no facets, and an age too big for int32 must saturate, not wrap to 6", r, err)
	}
	if len(got.PriceFacets) != 2 || got.PriceFacets[0].Max == nil || *got.PriceFacets[0].Max != 500000 || got.PriceFacets[0].Count != 3 || got.PriceFacets[1].Max != nil {
		t.Errorf("facets = %+v", got.PriceFacets)
	}
	if _, err := c.Products(context.Background(), model.LocaleEn, "", 24, "", model.ProductSortBestseller,
		&model.ProductFilter{MinPrice: &minP, AgeFromMonths: &from, AgeToMonths: &to, Audience: &aud}, true); err != nil {
		t.Fatal(err)
	}
	r = f.gotPage
	if r.GetSort() != catalogv1.ProductSort_PRODUCT_SORT_BESTSELLER || !r.GetIncludePriceFacets() || r.GetMinPriceVnd() != 1000 || r.MaxPriceVnd != nil ||
		r.GetAgeFromMonths() != 6 || r.GetAgeToMonths() != 12 || r.GetAudience() != catalogv1.Audience_AUDIENCE_MOTHER {
		t.Errorf("request %v", r)
	}
}

func TestTheLastPageHasNoCursor(t *testing.T) {
	c := client(t, &fake{page: &catalogv1.ListProductsResponse{}}, time.Second)

	got, err := c.Products(context.Background(), model.LocaleEn, "", 24, "", model.ProductSortPriceAsc, nil, false)

	if err != nil || got.PageInfo.HasNextPage || got.PageInfo.EndCursor != nil || got.Nodes == nil {
		t.Errorf("page = %+v, %v", got, err)
	}
}

func TestCategoriesMapParentSlugsAndPath(t *testing.T) {
	root := &catalogv1.Category{Id: "r", Path: []string{"r"}, Name: "Milk", Slug: "milk", SortOrder: 1}
	child := &catalogv1.Category{Id: "c", ParentId: "r", Path: []string{"r", "c"}, Locale: catalogv1.Locale_LOCALE_VI, Slugs: []*catalogv1.LocalizedSlug{{Slug: "x"}}}
	c := client(t, &fake{categories: []*catalogv1.Category{root, child}}, time.Second)

	got, err := c.Categories(context.Background(), model.LocaleVi)

	if err != nil || len(got) != 2 {
		t.Fatalf("categories = %+v, %v", got, err)
	}
	if got[0].ParentID != nil || got[0].SortOrder != 1 || got[0].Slugs == nil {
		t.Errorf("root = %+v", got[0])
	}
	if got[1].ParentID == nil || *got[1].ParentID != "r" || len(got[1].Path) != 2 || got[1].Locale != model.LocaleVi || len(got[1].Slugs) != 1 {
		t.Errorf("child = %+v", got[1])
	}
}

func TestGRPCCodesBecomeModelErrors(t *testing.T) {
	for _, tc := range []struct {
		code    connect.Code
		want    error
		message string
	}{
		{connect.CodeNotFound, model.ErrNotFound, ""},
		{connect.CodeInvalidArgument, model.ErrInvalidArgument, "page token is not valid"},
		{connect.CodeUnavailable, model.ErrUnavailable, ""},
		{connect.CodeResourceExhausted, model.ErrUnavailable, ""},
	} {
		c := client(t, &fake{err: connect.NewError(tc.code, errors.New("page token is not valid"))}, time.Second)

		_, err := c.ProductBySlug(context.Background(), "x", model.LocaleEn)

		if !errors.Is(err, tc.want) {
			t.Errorf("%v: err = %v, want %v", tc.code, err, tc.want)
		}
		if tc.message != "" && (err == nil || !strings.Contains(err.Error(), tc.message)) {
			t.Errorf("%v: err = %v, want catalog's message %q kept", tc.code, err, tc.message)
		}
	}
}

func TestAnUnexpectedFailureIsNotAModelError(t *testing.T) {
	c := client(t, &fake{err: connect.NewError(connect.CodeInternal, errors.New("sql: connection refused"))}, time.Second)

	_, err := c.ProductBySlug(context.Background(), "x", model.LocaleEn)

	if err == nil || errors.Is(err, model.ErrNotFound) || errors.Is(err, model.ErrInvalidArgument) || errors.Is(err, model.ErrUnavailable) {
		t.Errorf("err = %v, want an unclassified error", err)
	}
}

// The point of the timeout: a slow catalog costs one call at most the timeout, not the time
// catalog takes.
func TestASlowCatalogIsCutOffAtTheTimeout(t *testing.T) {
	c := client(t, &fake{product: detail, delay: 2 * time.Second}, 100*time.Millisecond)

	start := time.Now()
	_, err := c.ProductBySlug(context.Background(), "x", model.LocaleEn)

	if !errors.Is(err, model.ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("call took %v with a 100ms timeout", elapsed)
	}
}

func TestACallerThatGivesUpIsNotReportedAsUnavailable(t *testing.T) {
	c := client(t, &fake{product: detail, delay: 2 * time.Second}, 5*time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)

	_, err := c.ProductBySlug(ctx, "x", model.LocaleEn)

	if !errors.Is(err, context.Canceled) || errors.Is(err, model.ErrUnavailable) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestRatingSummaryIsRoundedToOneDecimalAndNilWhenNothingIsRated(t *testing.T) {
	f := &fake{ratings: &catalogv1.GetRatingSummaryResponse{RatingSum: 14, RatingCount: 3}}
	c := client(t, f, time.Second)

	got, err := c.RatingSummary(context.Background())
	if err != nil || got == nil || got.Average != 4.7 || got.Count != 3 {
		t.Errorf("summary = %+v, %v; want 14/3 as 4.7 over 3", got, err)
	}

	f.ratings = &catalogv1.GetRatingSummaryResponse{}
	if got, err := c.RatingSummary(context.Background()); err != nil || got != nil {
		t.Errorf("nothing rated = %+v, %v; want nil, so the storefront shows no figure", got, err)
	}
}

func TestPricesBySkuIDsShowsTheRegularPriceAsWasWhileAScheduleLowersTheCharge(t *testing.T) {
	f := &fake{prices: []*catalogv1.SkuPrice{
		{SkuId: "plain", PriceVnd: 500, RegularPriceVnd: 500, CompareAtPriceVnd: 600},
		{SkuId: "sale", PriceVnd: 400, RegularPriceVnd: 500, CompareAtPriceVnd: 600},
		{SkuId: "none", PriceVnd: 500, RegularPriceVnd: 500},
	}}

	got, err := client(t, f, time.Second).PricesBySkuIDs(context.Background(), []string{"plain", "sale", "none"})

	if err != nil || got["plain"].CompareAt != 600 || got["sale"].CompareAt != 500 || got["sale"].Price != 400 || got["none"].CompareAt != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}
