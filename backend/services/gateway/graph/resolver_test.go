package graph_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
)

// fake is the catalog the resolvers see; it records how often each call happened.
type fake struct {
	bySlug, list, cats    int
	product               *model.Product // answer to ProductBySlug, and to ProductsByIDs for any id
	page                  *model.ProductConnection
	err                   error
	panics                bool
	gotFirst              int
	gotSort               model.ProductSort
	gotFilter             *model.ProductFilter
	gotFacets             bool
	gotAfter, gotCategory string
	searches              int
	gotQuery              string
	searchOff             bool   // the search_disabled kill switch is ON
	flagAsked             string // the flag the resolver asked for...
	flagDef               bool   // ...and the default it passed

	mu                 sync.Mutex // the loaders call the batch reads from their own goroutines
	productIDs, catIDs [][]string // the ids of each batch call
	batchLocales       []model.Locale
	gone               string // an id the batch reads leave out, as if hidden since it was listed
	batchErr           error
	prices             map[string]*model.SkuPrice // the SKUs catalog prices
	priceIDs           [][]string
	rating             *model.RatingSummary
	images             map[string][]string             // what ProductImages knows: storage keys by product id
	ratings            map[string]*model.RatingSummary // what ProductRatings knows, by product id
	ratingIDs          [][]string
	reviews            *model.ReviewConnection
	reviewsFor         string
	reviewsFirst       int
	reviewsAfter       string
	article            *model.Article // what ArticleBySlug answers; nil is not found
	articleLocale      model.Locale
	articleFirst       int
}

func (f *fake) Enabled(_ context.Context, name string, def bool) bool {
	f.flagAsked, f.flagDef = name, def
	return f.searchOff
}

func (f *fake) ProductBySlug(context.Context, string, model.Locale) (*model.Product, error) {
	f.bySlug++
	if f.panics {
		panic("boom")
	}
	return f.product, f.err
}

func (f *fake) ProductsByIDs(_ context.Context, ids []string, l model.Locale) (map[string]*model.Product, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.productIDs, f.batchLocales = append(f.productIDs, ids), append(f.batchLocales, l)
	return found(ids, f.gone, func(string) *model.Product { return f.product }), f.batchErr
}

func (f *fake) CategoriesByIDs(_ context.Context, ids []string, _ model.Locale) (map[string]*model.Category, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.catIDs = append(f.catIDs, ids)
	return found(ids, f.gone, func(id string) *model.Category {
		return &model.Category{ID: id, Path: []string{id}, Name: "Cat " + id, Slugs: []*model.LocalizedSlug{}}
	}), f.batchErr
}

func (f *fake) PricesBySkuIDs(_ context.Context, ids []string) (map[string]*model.SkuPrice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.priceIDs = append(f.priceIDs, ids)
	out := map[string]*model.SkuPrice{}
	for _, id := range ids {
		if p, ok := f.prices[id]; ok {
			out[id] = p
		}
	}
	return out, f.batchErr
}

func (f *fake) ProductImages(context.Context, []string) (map[string][]string, error) {
	return f.images, f.batchErr
}

func (f *fake) ProductRatings(_ context.Context, ids []string) (map[string]*model.RatingSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ratingIDs = append(f.ratingIDs, ids)
	return f.ratings, f.batchErr
}

func (f *fake) ProductReviews(_ context.Context, productID string, first int, after string) (*model.ReviewConnection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reviewsFor, f.reviewsFirst, f.reviewsAfter = productID, first, after
	return f.reviews, f.batchErr
}

func (f *fake) ArticleBySlug(_ context.Context, _ string, l model.Locale) (*model.Article, error) {
	f.articleLocale = l
	if f.article == nil {
		return nil, model.ErrNotFound
	}
	return f.article, nil
}

func (f *fake) Articles(_ context.Context, _ model.Locale, first int, _ string) (*model.ArticleConnection, error) {
	f.articleFirst = first
	return &model.ArticleConnection{Nodes: []*model.Article{f.article}, PageInfo: &model.PageInfo{}}, nil
}

func found[V any](ids []string, gone string, v func(string) V) map[string]V {
	out := map[string]V{}
	for _, id := range ids {
		if id != gone {
			out[id] = v(id)
		}
	}
	return out
}

func (f *fake) Products(_ context.Context, _ model.Locale, category string, first int, after string, sort model.ProductSort, filter *model.ProductFilter, facets bool) (*model.ProductConnection, error) {
	f.list++
	f.gotFirst, f.gotAfter, f.gotCategory = first, after, category
	f.gotSort, f.gotFilter, f.gotFacets = sort, filter, facets
	return f.page, f.err
}

func (f *fake) SearchProducts(_ context.Context, _ model.Locale, query string) ([]*model.Product, error) {
	f.searches++
	f.gotQuery = query
	return f.page.Nodes, f.err
}

func (f *fake) RatingSummary(context.Context) (*model.RatingSummary, error) {
	return f.rating, f.err
}

func (f *fake) Categories(context.Context, model.Locale) ([]*model.Category, error) {
	f.cats++
	return []*model.Category{{ID: "c1", Path: []string{"c1"}, Name: "Milk", Slug: "milk", Slugs: []*model.LocalizedSlug{}}}, f.err
}

type response struct {
	Data   map[string]json.RawMessage `json:"data"`
	Errors []struct {
		Message    string         `json:"message"`
		Extensions map[string]any `json:"extensions"`
	} `json:"errors"`
}

// run executes a GraphQL query through the real handler, the way cmd/server assembles it.
func run(t *testing.T, f *fake, query string) (response, string) {
	t.Helper()
	return server(f)(t, query)
}

// server is one handler, for tests that send it several requests.
func server(f *fake) func(t *testing.T, query string) (response, string) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	srv := handler.New(graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{MediaBaseURL: "/media", Catalog: f, Content: f, Flags: f}, Complexity: graph.Complexity()}))
	srv.AddTransport(transport.POST{})
	graph.Limit(srv)
	srv.AroundOperations(graph.Loaders(f))
	srv.SetErrorPresenter(graph.PresentError(logger))
	srv.SetRecoverFunc(graph.Recover)
	return func(t *testing.T, query string) (response, string) {
		t.Helper()
		logs.Reset()
		body, _ := json.Marshal(map[string]string{"query": query})
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		raw, _ := io.ReadAll(rec.Result().Body)
		var resp response
		if err := json.Unmarshal(raw, &resp); err != nil {
			t.Fatalf("response %q: %v", raw, err)
		}
		return resp, logs.String()
	}
}

func code(r response) any {
	if len(r.Errors) == 0 {
		return nil
	}
	return r.Errors[0].Extensions["code"]
}

var formula = &model.Product{
	ID: "p1", Locale: model.LocaleEn, Name: "Formula", Slug: "formula", ListingPrice: 589000,
	Slugs: []*model.LocalizedSlug{{Locale: model.LocaleVi, Slug: "sua"}},
	Skus:  []*model.Sku{{ID: "s1", Code: "SUA-800", IsActive: true}},
}

func TestProductDetailNeedsNoExtraCalls(t *testing.T) {
	f := &fake{product: formula}

	resp, _ := run(t, f, `{ product(slug: "formula", locale: EN) { name listingPrice slugs { slug } skus { code } } }`)

	if len(resp.Errors) != 0 || !strings.Contains(string(resp.Data["product"]), `"listingPrice":589000`) ||
		!strings.Contains(string(resp.Data["product"]), `"code":"SUA-800"`) {
		t.Errorf("response = %+v", resp)
	}
	if len(f.productIDs) != 0 || len(f.catIDs) != 0 {
		t.Errorf("batch calls %v %v for data the detail already had", f.productIDs, f.catIDs)
	}
}

func TestAMissingProductIsNullNotAnError(t *testing.T) {
	resp, _ := run(t, &fake{err: model.ErrNotFound}, `{ product(slug: "gone", locale: VI) { name } }`)

	if len(resp.Errors) != 0 || string(resp.Data["product"]) != "null" {
		t.Errorf("response = %+v", resp)
	}
}

func TestProductsAsksForTheDefaultPageAndPassesTheCursor(t *testing.T) {
	end := "tok2"
	f := &fake{page: &model.ProductConnection{Nodes: []*model.Product{{ID: "p1", Name: "A"}}, PageInfo: &model.PageInfo{HasNextPage: true, EndCursor: &end}}}

	resp, _ := run(t, f, `{ products(locale: EN, after: "tok1", categoryId: "c1") { nodes { name } pageInfo { hasNextPage endCursor } } }`)

	if len(resp.Errors) != 0 || f.gotFirst != 24 || f.gotAfter != "tok1" || f.gotCategory != "c1" {
		t.Errorf("errors %v, catalog asked first=%d after=%q category=%q", resp.Errors, f.gotFirst, f.gotAfter, f.gotCategory)
	}
	if !strings.Contains(string(resp.Data["products"]), `"endCursor":"tok2"`) {
		t.Errorf("products = %s", resp.Data["products"])
	}
}

func TestPageSizesOutsideOneToAHundredNeverReachCatalog(t *testing.T) {
	for _, first := range []string{"0", "-1", "101"} {
		f := &fake{}

		resp, _ := run(t, f, `{ products(locale: EN, first: `+first+`) { nodes { id } } }`)

		if code(resp) != "BAD_USER_INPUT" || f.list != 0 {
			t.Errorf("first %s: code %v, catalog called %d times", first, code(resp), f.list)
		}
	}
}

// page is a list of n rows asked for in VI, every other one in the EN fallback, spread over
// two categories, the way internal/catalog returns them.
func page(n int) *model.ProductConnection {
	rows := make([]*model.Product, n)
	for i := range rows {
		rows[i] = &model.Product{ID: fmt.Sprint("p", i), Locale: model.LocaleVi, RequestedLocale: model.LocaleVi, CategoryID: fmt.Sprint("c", i%2)}
		if i%2 == 1 {
			rows[i].Locale = model.LocaleEn
		}
	}
	return &model.ProductConnection{Nodes: rows, PageInfo: &model.PageInfo{}}
}

func TestProductsPassesSortAndFiltersAndAsksForFacetsOnlyWhenSelected(t *testing.T) {
	f := &fake{page: &model.ProductConnection{PageInfo: &model.PageInfo{}, PriceFacets: []*model.PriceFacet{{Min: 0, Count: 2}}}}

	resp, _ := run(t, f, `{ products(locale: EN, sort: BESTSELLER, filter: {minPrice: 1000, ageFromMonths: 6, ageToMonths: 12, audience: MOTHER}) { nodes { id } } }`)
	if len(resp.Errors) != 0 || f.gotSort != model.ProductSortBestseller || f.gotFacets {
		t.Fatalf("without priceFacets: %+v, sort %q, facets %v", resp.Errors, f.gotSort, f.gotFacets)
	}
	if g := f.gotFilter; g == nil || *g.MinPrice != 1000 || g.MaxPrice != nil || *g.AgeFromMonths != 6 || *g.AgeToMonths != 12 || *g.Audience != model.AudienceMother {
		t.Errorf("filter = %+v", g)
	}

	// Home's shape: no sort, no filter, no facets.
	run(t, f, `{ products(locale: EN, first: 12) { nodes { id } } }`)
	if f.gotSort != model.ProductSortPriceAsc || f.gotFilter != nil || f.gotFacets {
		t.Errorf("defaults: sort %q filter %+v facets %v", f.gotSort, f.gotFilter, f.gotFacets)
	}

	resp, _ = run(t, f, `query Q { products(locale: EN) { ...F } } fragment F on ProductConnection { priceFacets { min max count } }`)
	if !f.gotFacets || !strings.Contains(string(resp.Data["products"]), `"priceFacets":[{"min":0,"max":null,"count":2}]`) {
		t.Errorf("with priceFacets (through a fragment): facets %v, %s", f.gotFacets, resp.Data["products"])
	}

	resp, _ = run(t, f, `{ search(locale: EN, query: "sua") { nodes { id } priceFacets { count } } }`)
	if len(resp.Errors) != 0 || !strings.Contains(string(resp.Data["search"]), `"priceFacets":[]`) {
		t.Errorf("search has no facets: %+v %s", resp.Errors, resp.Data["search"])
	}
}

// B3.3's done-when: a page of 20 with category, slugs and SKUs is 3 catalog calls, not 41.
func TestListRowsAreBatchedIntoOneCallPerKind(t *testing.T) {
	defer graph.SetBatchWait(250 * time.Millisecond)() // all 20 keys arrive before the batch fires, however slow the machine
	f := &fake{product: formula, page: page(20)}

	resp, _ := run(t, f, `{ products(locale: VI, first: 20) { nodes { category { name } skus { code } slugs { slug } } } }`)

	if len(resp.Errors) != 0 || !strings.Contains(string(resp.Data["products"]), `"code":"SUA-800"`) ||
		!strings.Contains(string(resp.Data["products"]), `"name":"Cat c1"`) {
		t.Fatalf("response = %+v", resp)
	}
	if f.list != 1 || len(f.productIDs) != 1 || len(f.productIDs[0]) != 20 || len(f.catIDs) != 1 || len(f.catIDs[0]) != 2 {
		t.Errorf("calls: list %d, product batches %v, category batches %v; want 1, one of 20, one of 2", f.list, f.productIDs, f.catIDs)
	}
	if f.batchLocales[0] != model.LocaleVi {
		t.Errorf("batch locale %s: rows in the EN fallback must still load in the locale asked for", f.batchLocales[0])
	}
}

func TestAQueryThatDoesNotAskCostsNoBatch(t *testing.T) {
	f := &fake{page: page(5)}

	run(t, f, `{ products(locale: VI) { nodes { name categoryId } } }`)

	if len(f.productIDs) != 0 || len(f.catIDs) != 0 {
		t.Errorf("batches %v %v for fields the query did not ask for", f.productIDs, f.catIDs)
	}
}

func TestEachLocaleIsItsOwnBatch(t *testing.T) {
	f := &fake{product: formula, page: page(3)}
	f.page.Nodes[2].RequestedLocale = model.LocaleEn

	run(t, f, `{ products(locale: VI) { nodes { skus { code } } } }`)

	if len(f.productIDs) != 2 {
		t.Errorf("product batches %v, want one per locale", f.productIDs)
	}
}

func TestLoadersDoNotOutliveAnOperation(t *testing.T) {
	f := &fake{product: formula, page: page(2)}
	query := server(f)

	query(t, `{ products(locale: VI) { nodes { skus { code } } } }`)
	query(t, `{ products(locale: VI) { nodes { skus { code } } } }`)

	if len(f.productIDs) != 2 {
		t.Errorf("product batches %v: the second request must not be served from the first one's cache", f.productIDs)
	}
}

// A row hidden between the list and the batch read loses its SKUs and category, not the page.
func TestARowGoneSinceListedIsEmptyNotAnError(t *testing.T) {
	f := &fake{product: formula, page: page(2), gone: "p1"}

	resp, _ := run(t, f, `{ products(locale: VI) { nodes { id skus { code } } } }`)
	if len(resp.Errors) != 0 || !strings.Contains(string(resp.Data["products"]), `{"id":"p1","skus":[]}`) {
		t.Errorf("response = %+v", resp)
	}

	f.gone = "c1"
	resp, _ = run(t, f, `{ products(locale: VI) { nodes { id category { name } } } }`)
	if len(resp.Errors) != 0 || !strings.Contains(string(resp.Data["products"]), `{"id":"p1","category":null}`) {
		t.Errorf("response = %+v", resp)
	}
}

func TestSkuPricesAreOneBatchAndAnUnpricedSkuIsNull(t *testing.T) {
	defer graph.SetBatchWait(250 * time.Millisecond)()
	p := *formula
	p.Skus = []*model.Sku{{ID: "s1"}, {ID: "s2"}, {ID: "s3"}}
	f := &fake{product: &p, prices: map[string]*model.SkuPrice{"s1": {Price: 500000, CompareAt: 589000}, "s3": {Price: 589000}}}

	resp, _ := run(t, f, `{ product(slug: "formula", locale: EN) { skus { id price compareAtPrice } } }`)

	want := `{"skus":[{"id":"s1","price":500000,"compareAtPrice":589000},{"id":"s2","price":null,"compareAtPrice":null},{"id":"s3","price":589000,"compareAtPrice":null}]}`
	if len(resp.Errors) != 0 || string(resp.Data["product"]) != want {
		t.Errorf("response = %s %+v\nwant %s", resp.Data["product"], resp.Errors, want)
	}
	if len(f.priceIDs) != 1 || len(f.priceIDs[0]) != 3 {
		t.Errorf("price batches %v, want one of 3", f.priceIDs)
	}
}

func TestAPriceFailureKeepsTheProduct(t *testing.T) {
	f := &fake{product: formula, batchErr: model.ErrUnavailable}

	resp, _ := run(t, f, `{ product(slug: "formula", locale: EN) { name skus { price } } }`)

	if code(resp) != "SERVICE_UNAVAILABLE" || !strings.Contains(string(resp.Data["product"]), `"name":"Formula"`) {
		t.Errorf("code %v, data %s: the product must survive a price failure", code(resp), resp.Data["product"])
	}
}

func TestAFailedBatchIsOneCallAndKeepsItsCode(t *testing.T) {
	defer graph.SetBatchWait(250 * time.Millisecond)() // all 20 keys arrive before the batch fires, however slow the machine
	f := &fake{page: page(20), batchErr: errors.Join(model.ErrUnavailable, errors.New("dial tcp"))}

	resp, _ := run(t, f, `{ products(locale: VI) { nodes { skus { code } } } }`)

	if code(resp) != "SERVICE_UNAVAILABLE" || len(f.productIDs) != 1 {
		t.Errorf("code %v, product batches %d; want SERVICE_UNAVAILABLE from one call", code(resp), len(f.productIDs))
	}
}

func TestCategories(t *testing.T) {
	resp, _ := run(t, &fake{}, `{ categories(locale: VI) { name path slugs { slug } } }`)

	if len(resp.Errors) != 0 || !strings.Contains(string(resp.Data["categories"]), `"name":"Milk"`) {
		t.Errorf("response = %+v", resp)
	}
}

func TestRatingSummaryIsNullUntilThereAreRatings(t *testing.T) {
	resp, _ := run(t, &fake{}, `{ ratingSummary { average count } }`)
	if len(resp.Errors) != 0 || string(resp.Data["ratingSummary"]) != "null" {
		t.Errorf("none rated = %+v", resp)
	}
	resp, _ = run(t, &fake{rating: &model.RatingSummary{Average: 4.7, Count: 3}}, `{ ratingSummary { average count } }`)
	if len(resp.Errors) != 0 || string(resp.Data["ratingSummary"]) != `{"average":4.7,"count":3}` {
		t.Errorf("rated = %+v", resp)
	}
}

func TestErrorsGetACodeAndNeverLeakTheCause(t *testing.T) {
	for _, tc := range []struct {
		name     string
		err      error
		wantCode string
		wantLog  string
	}{
		{"unavailable", errors.Join(model.ErrUnavailable, errors.New("dial tcp 10.0.0.5:8080")), "SERVICE_UNAVAILABLE", "WARN"},
		// refused by the breaker or the bulkhead: same code for the client, no line per request
		{"shed", model.ErrShed, "SERVICE_UNAVAILABLE", ""},
		{"unexpected", errors.New("sql: password authentication failed for user v-approle"), "INTERNAL", "ERROR"},
		{"canceled", context.Canceled, "CANCELED", ""},
		{"invalid", errors.Join(model.ErrInvalidArgument, errors.New("page token is not valid")), "BAD_USER_INPUT", ""},
	} {
		resp, logs := run(t, &fake{err: tc.err}, `{ categories(locale: EN) { name } }`)

		if code(resp) != tc.wantCode {
			t.Errorf("%s: code %v, want %s", tc.name, code(resp), tc.wantCode)
		}
		leaked := strings.Contains(resp.Errors[0].Message, "10.0.0.5") || strings.Contains(resp.Errors[0].Message, "password")
		if leaked {
			t.Errorf("%s: the cause reached the client: %q", tc.name, resp.Errors[0].Message)
		}
		if tc.wantLog == "" && logs != "" || tc.wantLog != "" && !strings.Contains(logs, "level="+tc.wantLog) {
			t.Errorf("%s: logs = %q, want level %q", tc.name, logs, tc.wantLog)
		}
	}
}

func TestAPanicInAResolverIsAnInternalErrorNotACrash(t *testing.T) {
	resp, logs := run(t, &fake{panics: true}, `{ product(slug: "x", locale: EN) { name } }`)

	if code(resp) != "INTERNAL" || strings.Contains(resp.Errors[0].Message, "boom") || !strings.Contains(logs, "boom") {
		t.Errorf("code %v, message %q, logs %q", code(resp), resp.Errors[0].Message, logs)
	}
}

func TestMalformedQueriesKeepTheirOwnGraphQLCode(t *testing.T) {
	resp, _ := run(t, &fake{}, `{ product(slug: "x") { nope } }`)

	if code(resp) != "GRAPHQL_VALIDATION_FAILED" {
		t.Errorf("code = %v", code(resp))
	}
}

func TestSearchTrimsTheQueryAndNeverHasANextPage(t *testing.T) {
	f := &fake{page: &model.ProductConnection{Nodes: []*model.Product{{ID: "p1", Name: "Sữa"}}}}

	resp, _ := run(t, f, `{ search(locale: VI, query: "  sua  ") { nodes { name } pageInfo { hasNextPage } } }`)

	if len(resp.Errors) != 0 || f.gotQuery != "sua" || string(resp.Data["search"]) != `{"nodes":[{"name":"Sữa"}],"pageInfo":{"hasNextPage":false}}` {
		t.Errorf("errors %v, catalog asked %q, search = %s", resp.Errors, f.gotQuery, resp.Data["search"])
	}
}

func TestSearchQueryLengthIsCountedInCharactersAndBadOnesNeverReachCatalog(t *testing.T) {
	for _, tc := range []struct {
		query string
		ok    bool
	}{
		{"a", true}, {"", false}, {"ab", true}, {strings.Repeat("a", 100), true}, {strings.Repeat("a", 101), false},
		{"   ", false}, {"ứa", true}, {strings.Repeat("ệ", 100), true}, {strings.Repeat("ệ", 101), false},
	} {
		f := &fake{page: &model.ProductConnection{}}

		resp, _ := run(t, f, `{ search(locale: VI, query: "`+tc.query+`") { nodes { id } } }`)

		if tc.ok != (len(resp.Errors) == 0) || (!tc.ok && (code(resp) != "BAD_USER_INPUT" || f.searches != 0)) {
			t.Errorf("%.12q (%d chars): code %v, catalog called %d times", tc.query, len([]rune(tc.query)), code(resp), f.searches)
		}
	}
}

func TestASearchOfFullRowsIsWithinTheComplexityLimit(t *testing.T) {
	f := &fake{page: page(24)}
	r, logs := run(t, f, `{ search(locale: VI, query: "sua") { nodes { id name slug locale description brandId categoryId listingPrice
		promotionRestricted ageMinMonths ageMaxMonths isVietnamese isOrganic isBpaFree } pageInfo { hasNextPage } } }`)
	if len(r.Errors) != 0 {
		t.Errorf("errors %v, logs %s", r.Errors, logs)
	}
}

func TestASearchQueryWithNULNeverReachesCatalog(t *testing.T) {
	f := &fake{page: &model.ProductConnection{}}

	resp, _ := run(t, f, `{ search(locale: VI, query: "su\u0000a") { nodes { id } } }`)

	if code(resp) != "BAD_USER_INPUT" || f.searches != 0 {
		t.Errorf("code %v, catalog called %d times", code(resp), f.searches)
	}
}

func TestSearchKillSwitchOffIsServiceUnavailableAndNeverReachesCatalog(t *testing.T) {
	f := &fake{page: &model.ProductConnection{}, searchOff: true}

	resp, logs := run(t, f, `{ search(locale: VI, query: "sua") { nodes { id } } }`)

	if code(resp) != "SERVICE_UNAVAILABLE" || f.searches != 0 || logs != "" {
		t.Errorf("code %v, catalog called %d times, logs %q", code(resp), f.searches, logs)
	}
	// Default false: with the flag server unreachable search must keep working.
	if f.flagAsked != "search_disabled" || f.flagDef {
		t.Errorf("asked %q with default %v", f.flagAsked, f.flagDef)
	}
}

func TestSearchKillSwitchOnChangesNothing(t *testing.T) {
	f := &fake{page: &model.ProductConnection{Nodes: []*model.Product{{ID: "p1"}}}}

	resp, _ := run(t, f, `{ search(locale: VI, query: "sua") { nodes { id } } }`)

	if len(resp.Errors) != 0 || f.searches != 1 {
		t.Errorf("errors %v, catalog called %d times", resp.Errors, f.searches)
	}
}
