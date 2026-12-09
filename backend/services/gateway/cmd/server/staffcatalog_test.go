package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
)

const (
	catRoute  = "/admin/api/v1/catalog/"
	productID = "0192f5a0-0000-7000-8000-000000000003"
)

// adminStub is catalog's admin service: it answers one product (or err) and keeps what each call carried.
type adminStub struct {
	catalogv1connect.UnimplementedCatalogAdminServiceHandler
	mu      sync.Mutex
	err     error
	hold    chan struct{} // when set, every call waits for it to close
	entered chan struct{}
	calls   int
	got     map[string]proto.Message
	token   map[string]string
}

func (a *adminStub) setErr(err error) { a.mu.Lock(); a.err = err; a.mu.Unlock() }
func (a *adminStub) seen() int        { a.mu.Lock(); defer a.mu.Unlock(); return a.calls }

func (a *adminStub) enter(ctx context.Context, proc string, h http.Header, m proto.Message) (*catalogv1.AdminProduct, error) {
	a.mu.Lock()
	a.calls++
	if a.got == nil {
		a.got, a.token = map[string]proto.Message{}, map[string]string{}
	}
	a.got[proc], a.token[proc] = m, h.Get(authn.StaffTokenHeader)
	err, hold, entered := a.err, a.hold, a.entered
	a.mu.Unlock()
	if entered != nil {
		entered <- struct{}{}
	}
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
		}
	}
	if err != nil {
		return nil, err
	}
	return &catalogv1.AdminProduct{Id: productID, Version: 4, Status: "DRAFT", Skus: []*catalogv1.AdminSku{{Id: "s1", SkuCode: "F-1", PriceVnd: 100000}}}, nil
}

func (a *adminStub) GetAdminProduct(ctx context.Context, r *connect.Request[catalogv1.GetAdminProductRequest]) (*connect.Response[catalogv1.GetAdminProductResponse], error) {
	p, err := a.enter(ctx, "get", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.GetAdminProductResponse{Product: p}), err
}

func (a *adminStub) ListPendingReviews(ctx context.Context, r *connect.Request[catalogv1.ListPendingReviewsRequest]) (*connect.Response[catalogv1.ListPendingReviewsResponse], error) {
	_, err := a.enter(ctx, "pending", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.ListPendingReviewsResponse{Reviews: []*catalogv1.PendingReview{{Id: "r1", OrderId: "o1", Rating: 2}}, NextPageToken: "n"}), err
}

func (a *adminStub) SetReviewStatus(ctx context.Context, r *connect.Request[catalogv1.SetReviewStatusRequest]) (*connect.Response[catalogv1.SetReviewStatusResponse], error) {
	_, err := a.enter(ctx, "setreview", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.SetReviewStatusResponse{Changed: true}), err
}

func (a *adminStub) CreateProduct(ctx context.Context, r *connect.Request[catalogv1.CreateProductRequest]) (*connect.Response[catalogv1.CreateProductResponse], error) {
	p, err := a.enter(ctx, "create", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.CreateProductResponse{Product: p}), err
}

func (a *adminStub) UpdateProduct(ctx context.Context, r *connect.Request[catalogv1.UpdateProductRequest]) (*connect.Response[catalogv1.UpdateProductResponse], error) {
	p, err := a.enter(ctx, "update", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.UpdateProductResponse{Product: p}), err
}

func (a *adminStub) SetProductStatus(ctx context.Context, r *connect.Request[catalogv1.SetProductStatusRequest]) (*connect.Response[catalogv1.SetProductStatusResponse], error) {
	p, err := a.enter(ctx, "status", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.SetProductStatusResponse{Product: p}), err
}

func (a *adminStub) AddOptionValue(ctx context.Context, r *connect.Request[catalogv1.AddOptionValueRequest]) (*connect.Response[catalogv1.AddOptionValueResponse], error) {
	p, err := a.enter(ctx, "value", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.AddOptionValueResponse{Product: p}), err
}

func (a *adminStub) AddSku(ctx context.Context, r *connect.Request[catalogv1.AddSkuRequest]) (*connect.Response[catalogv1.AddSkuResponse], error) {
	p, err := a.enter(ctx, "addsku", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.AddSkuResponse{Product: p}), err
}

func (a *adminStub) UpdateSku(ctx context.Context, r *connect.Request[catalogv1.UpdateSkuRequest]) (*connect.Response[catalogv1.UpdateSkuResponse], error) {
	p, err := a.enter(ctx, "updsku", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.UpdateSkuResponse{Product: p}), err
}

// serveCatalog serves both of catalog's services behind the gateway-only service token check.
func (a *adminStub) SetSkuPrice(ctx context.Context, r *connect.Request[catalogv1.SetSkuPriceRequest]) (*connect.Response[catalogv1.SetSkuPriceResponse], error) {
	p, err := a.enter(ctx, "price", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.SetSkuPriceResponse{Product: p}), err
}

func (a *adminStub) CreatePriceSchedule(ctx context.Context, r *connect.Request[catalogv1.CreatePriceScheduleRequest]) (*connect.Response[catalogv1.CreatePriceScheduleResponse], error) {
	p, err := a.enter(ctx, "schedule", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.CreatePriceScheduleResponse{Product: p}), err
}

func (a *adminStub) EndPriceSchedule(ctx context.Context, r *connect.Request[catalogv1.EndPriceScheduleRequest]) (*connect.Response[catalogv1.EndPriceScheduleResponse], error) {
	p, err := a.enter(ctx, "endschedule", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.EndPriceScheduleResponse{Product: p}), err
}

func (a *adminStub) CreateBundle(ctx context.Context, r *connect.Request[catalogv1.CreateBundleRequest]) (*connect.Response[catalogv1.CreateBundleResponse], error) {
	p, err := a.enter(ctx, "bundle", r.Header(), r.Msg)
	return connect.NewResponse(&catalogv1.CreateBundleResponse{Product: p}), err
}

func (a *adminStub) GetProductStock(ctx context.Context, r *connect.Request[catalogv1.GetProductStockRequest]) (*connect.Response[catalogv1.GetProductStockResponse], error) {
	if _, err := a.enter(ctx, "stock", r.Header(), r.Msg); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.GetProductStockResponse{Skus: []*catalogv1.SkuStock{{SkuId: "s1", OnHand: 9, Lots: []*catalogv1.StockLot{{Id: "l1", LotCode: "A", ExpiresOn: "2030-01-01", OnHand: 9}}}}}), nil
}

func (a *adminStub) ListAdminProducts(ctx context.Context, r *connect.Request[catalogv1.ListAdminProductsRequest]) (*connect.Response[catalogv1.ListAdminProductsResponse], error) {
	if _, err := a.enter(ctx, "list", r.Header(), r.Msg); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.ListAdminProductsResponse{Products: []*catalogv1.AdminProductRow{{Id: "p1", Name: "Sữa", Available: 7}}, NextPageToken: "next"}), nil
}

func (a *adminStub) ListAdminTaxonomy(ctx context.Context, r *connect.Request[catalogv1.ListAdminTaxonomyRequest]) (*connect.Response[catalogv1.ListAdminTaxonomyResponse], error) {
	if _, err := a.enter(ctx, "taxonomy", r.Header(), r.Msg); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.ListAdminTaxonomyResponse{Brands: []*catalogv1.AdminBrand{{Id: "b1", Name: "Hipp"}}, Categories: []*catalogv1.AdminCategory{{Id: "c1", Name: "Sữa", Depth: 1}}}), nil
}

func (a *adminStub) ListAdminSkus(ctx context.Context, r *connect.Request[catalogv1.ListAdminSkusRequest]) (*connect.Response[catalogv1.ListAdminSkusResponse], error) {
	if _, err := a.enter(ctx, "findskus", r.Header(), r.Msg); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.ListAdminSkusResponse{Skus: []*catalogv1.AdminSkuRow{{Id: "s1", SkuCode: "HIPP-2"}}}), nil
}

func (a *adminStub) ReceiveStock(ctx context.Context, r *connect.Request[catalogv1.ReceiveStockRequest]) (*connect.Response[catalogv1.ReceiveStockResponse], error) {
	if _, err := a.enter(ctx, "receive", r.Header(), r.Msg); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.ReceiveStockResponse{Skus: []*catalogv1.SkuStock{{SkuId: "s1", OnHand: 9}}}), nil
}

func (a *adminStub) AdjustStock(ctx context.Context, r *connect.Request[catalogv1.AdjustStockRequest]) (*connect.Response[catalogv1.AdjustStockResponse], error) {
	if _, err := a.enter(ctx, "adjust", r.Header(), r.Msg); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.AdjustStockResponse{Skus: []*catalogv1.SkuStock{{SkuId: "s1", OnHand: 4}}}), nil
}

func serveCatalog(t *testing.T, s *stub, a *adminStub) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	path, h := catalogv1connect.NewCatalogServiceHandler(s, connect.WithInterceptors(gatewayOnly(t, "catalog", catalogv1.File_catalog_v1_catalog_proto.Services().ByName("CatalogService"))))
	mux.Handle(path, h)
	path, h = catalogv1connect.NewCatalogAdminServiceHandler(a, connect.WithInterceptors(gatewayOnly(t, "catalog", catalogv1.File_catalog_v1_admin_proto.Services().ByName("CatalogAdminService"))))
	mux.Handle(path, h)
	path, h = catalogv1connect.NewReviewAdminServiceHandler(a, connect.WithInterceptors(gatewayOnly(t, "catalog", catalogv1.File_catalog_v1_review_proto.Services().ByName("ReviewAdminService"))))
	mux.Handle(path, h)
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

func startCatalogAdmin(t *testing.T) (mgmtGW, *adminStub) {
	t.Helper()
	a := &adminStub{}
	g := startMgmtWith(t, io.Discard, false, serveCatalog(t, &stub{}, a).URL)
	g.ready(t)
	return g, a
}

type catRequest struct{ method, route, body string }

// allCatalogRoutes is one valid request per route, each with a body the proto accepts.
var allCatalogRoutes = map[string]catRequest{
	"get":         {http.MethodGet, "products/" + productID, ""},
	"create":      {http.MethodPost, "products", `{"product":{"brandId":"b","categoryId":"c"},"translations":{"en":{"name":"Formula"}},"options":[{"names":{"en":"Size"},"values":[{"labels":{"en":"S"}}]}],"skuDefaults":{"priceVnd":"100000","weightGrams":800,"skuCodePrefix":"F"}}`},
	"update":      {http.MethodPatch, "products/" + productID, `{"id":"ignored","version":3,"product":{"isOrganic":true},"translations":{"vi":{"slug":"moi"}}}`},
	"status":      {http.MethodPost, "products/" + productID + "/status", `{"version":3,"status":"ACTIVE"}`},
	"value":       {http.MethodPost, "products/" + productID + "/options/opt-1/values", `{"version":3,"labels":{"en":"XL"}}`},
	"addsku":      {http.MethodPost, "products/" + productID + "/skus", `{"version":3,"valueIds":["v1"],"skuCode":"F-9","priceVnd":"90000","compareAtPriceVnd":"99000","weightGrams":500}`},
	"updsku":      {http.MethodPatch, "products/" + productID + "/skus/sku-7", `{"version":3,"barcode":"","isActive":false}`},
	"price":       {http.MethodPost, "products/" + productID + "/skus/sku-7/price", `{"version":3,"priceVnd":"90000","compareAtPriceVnd":"99000","confirmLargeChange":true}`},
	"schedule":    {http.MethodPost, "products/" + productID + "/skus/sku-7/schedules", `{"version":3,"priceVnd":"80000","startsAt":"2030-01-01T00:00:00Z","endsAt":"2030-01-02T00:00:00Z"}`},
	"endschedule": {http.MethodPost, "products/" + productID + "/skus/sku-7/schedules/sch-1/end", `{"version":3}`},
	"bundle":      {http.MethodPost, "products/" + productID + "/bundles", `{"version":3,"skuCode":"COMBO","priceVnd":"150000","weightGrams":900,"components":[{"skuId":"a","qty":2},{"skuId":"b","qty":1}]}`},
}

func TestCatalogAdminRoutesAskUserThenForwardTheTokenAndTheArguments(t *testing.T) {
	g, a := startCatalogAdmin(t)
	tok, before := g.token(t), g.u.seen()
	for name, r := range allCatalogRoutes {
		resp, raw := g.do(t, r.method, catRoute+r.route, r.body, tok)
		if resp.StatusCode != 200 || !strings.Contains(raw, `"version":4`) || !strings.Contains(raw, `"priceVnd":"100000"`) || !strings.Contains(raw, `"success":true`) {
			t.Errorf("%s: %d %s", name, resp.StatusCode, raw)
		}
		if got := a.token[name]; got != tok {
			t.Errorf("%s reached catalog with X-Staff-Token %q, want the cookie's", name, got)
		}
	}
	if g.u.token["authorize"] != tok {
		t.Errorf("AuthorizeStaff carried %q, want the cookie's token", g.u.token["authorize"])
	}
	// One AuthorizeStaff per request, before the catalog call, and a ConsumeStepUp more for each of the 4 dangerous writes.
	if n := g.u.seen() - before; n != len(allCatalogRoutes)+4 || a.seen() != len(allCatalogRoutes) {
		t.Errorf("user was called %d times and catalog %d, want %d and %d", n, a.seen(), len(allCatalogRoutes)+4, len(allCatalogRoutes))
	}
	// The path names the product, the SKU and the axis: it wins over the body.
	if m := a.got["update"].(*catalogv1.UpdateProductRequest); m.GetId() != productID || m.GetVersion() != 3 || !m.GetProduct().GetIsOrganic() || m.GetTranslations()["vi"].GetSlug() != "moi" {
		t.Errorf("update request %v", m)
	}
	if m := a.got["updsku"].(*catalogv1.UpdateSkuRequest); m.GetProductId() != productID || m.GetSkuId() != "sku-7" || m.Barcode == nil || m.GetBarcode() != "" || m.IsActive == nil || m.GetIsActive() {
		t.Errorf("update sku request %v", m)
	}
	if m := a.got["price"].(*catalogv1.SetSkuPriceRequest); m.GetProductId() != productID || m.GetSkuId() != "sku-7" || m.GetPriceVnd() != 90000 || m.GetCompareAtPriceVnd() != 99000 || !m.GetConfirmLargeChange() {
		t.Errorf("set price request %v", m)
	}
	if m := a.got["schedule"].(*catalogv1.CreatePriceScheduleRequest); m.GetProductId() != productID || m.GetSkuId() != "sku-7" || m.GetPriceVnd() != 80000 || m.GetStartsAt().AsTime().Year() != 2030 || m.GetEndsAt() == nil {
		t.Errorf("create schedule request %v", m)
	}
	if m := a.got["endschedule"].(*catalogv1.EndPriceScheduleRequest); m.GetProductId() != productID || m.GetSkuId() != "sku-7" || m.GetScheduleId() != "sch-1" {
		t.Errorf("end schedule request %v", m)
	}
	if m := a.got["bundle"].(*catalogv1.CreateBundleRequest); m.GetProductId() != productID || m.GetSkuCode() != "COMBO" || len(m.GetComponents()) != 2 || m.GetComponents()[0].GetQty() != 2 {
		t.Errorf("create bundle request %v", m)
	}
	if m := a.got["value"].(*catalogv1.AddOptionValueRequest); m.GetProductId() != productID || m.GetOptionId() != "opt-1" {
		t.Errorf("add value request %v", m)
	}
	if m := a.got["addsku"].(*catalogv1.AddSkuRequest); m.GetProductId() != productID || m.GetPriceVnd() != 90000 || m.GetCompareAtPriceVnd() != 99000 || m.GetValueIds()[0] != "v1" {
		t.Errorf("add sku request %v", m)
	}
	if m := a.got["create"].(*catalogv1.CreateProductRequest); m.GetSkuDefaults().GetPriceVnd() != 100000 || m.GetTranslations()["en"].GetName() != "Formula" || len(m.GetOptions()) != 1 {
		t.Errorf("create request %v", m)
	}
	if m := a.got["get"].(*catalogv1.GetAdminProductRequest); m.GetId() != productID {
		t.Errorf("get request %v", m)
	}
}

// The token alone is not enough: a role revoked or a session ended since it was issued stops the call at once.
func TestCatalogAdminNeedsUserToAuthorizeEveryCall(t *testing.T) {
	g, a := startCatalogAdmin(t)
	tok := g.token(t)
	with := func(code connect.Code) error { return connect.NewError(code, nil) }
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"a revoked role":       {with(connect.CodePermissionDenied), 403, "FORBIDDEN"},
		"a session that ended": {with(connect.CodeUnauthenticated), 401, "UNAUTHENTICATED"},
		"user is down":         {with(connect.CodeUnavailable), 503, "UNAVAILABLE"},
		"user failed":          {with(connect.CodeInternal), 503, "UNAVAILABLE"},
	} {
		g.u.setErr(tc.err)
		for rname, r := range allCatalogRoutes {
			if resp, raw := g.do(t, r.method, catRoute+r.route, r.body, tok); resp.StatusCode != tc.status || !strings.Contains(raw, `"code":"`+tc.code+`"`) {
				t.Errorf("%s on %s: %d %s, want %d %s", name, rname, resp.StatusCode, raw, tc.status, tc.code)
			}
			if tc.err != nil && connect.CodeOf(tc.err) == connect.CodeUnavailable {
				break // the breaker counts these
			}
		}
	}
	if a.seen() != 0 {
		t.Errorf("catalog was called %d times for calls user refused", a.seen())
	}
}

func TestCatalogAdminNeedsAValidAdminCookieAndCallsNobodyWithout(t *testing.T) {
	g, a := startCatalogAdmin(t)
	before := g.u.seen()
	shopper, _ := authn.NewIssuer(jwtSeed)
	shopperTok, _ := shopper.Issue(adminUserID, "sid-1")
	expired, _ := g.admin.IssueAt(adminUserID, "sid-1", time.Now().Add(-time.Hour))
	for name, cookie := range map[string]string{"no cookie": "", "an expired token": expired, "the shopper's token": shopperTok, "garbage": "x.y.z"} {
		for rname, r := range allCatalogRoutes {
			if resp, raw := g.do(t, r.method, catRoute+r.route, r.body, cookie); resp.StatusCode != 401 {
				t.Errorf("%s on %s: %d %s, want 401", name, rname, resp.StatusCode, raw)
			}
		}
	}
	if g.u.seen() != before || a.seen() != 0 {
		t.Errorf("a refused request reached user (%d) or catalog (%d)", g.u.seen()-before, a.seen())
	}
	// The routes are on the staff listener only.
	for rname, r := range allCatalogRoutes {
		req, _ := http.NewRequest(r.method, g.public+catRoute+r.route, strings.NewReader(r.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", sameOrigin)
		req.AddCookie(&http.Cookie{Name: "__Host-admin-access", Value: g.token(t)}) // #nosec G124 -- a request cookie, not one we set
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Errorf("%s on the public listener: %d", rname, resp.StatusCode)
		}
	}
}

func TestCatalogAdminErrorsAreMappedFromCatalogsCodesAndReasons(t *testing.T) {
	g, a := startCatalogAdmin(t)
	tok := g.token(t)
	with := func(code connect.Code, reason string) error {
		e := connect.NewError(code, nil)
		if reason != "" {
			e.Meta().Set("Error-Reason", reason)
		}
		return e
	}
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"slug taken":                       {with(connect.CodeAlreadyExists, "SLUG_TAKEN"), 409, "SLUG_TAKEN"},
		"sku code taken":                   {with(connect.CodeAlreadyExists, "SKU_CODE_TAKEN"), 409, "SKU_CODE_TAKEN"},
		"barcode taken":                    {with(connect.CodeAlreadyExists, "BARCODE_TAKEN"), 409, "BARCODE_TAKEN"},
		"duplicate combination":            {with(connect.CodeAlreadyExists, "DUPLICATE_COMBINATION"), 409, "DUPLICATE_COMBINATION"},
		"version conflict":                 {with(connect.CodeFailedPrecondition, "VERSION_CONFLICT"), 409, "VERSION_CONFLICT"},
		"last active sku":                  {with(connect.CodeFailedPrecondition, "LAST_ACTIVE_SKU"), 409, "LAST_ACTIVE_SKU"},
		"activation requirements":          {with(connect.CodeFailedPrecondition, "ACTIVATION_REQUIREMENTS"), 409, "ACTIVATION_REQUIREMENTS"},
		"schedule overlap":                 {with(connect.CodeAlreadyExists, "SCHEDULE_OVERLAP"), 409, "SCHEDULE_OVERLAP"},
		"stock ref reused":                 {with(connect.CodeFailedPrecondition, "STOCK_REF_REUSED"), 409, "STOCK_REF_REUSED"},
		"lot expiry mismatch":              {with(connect.CodeFailedPrecondition, "LOT_EXPIRY_MISMATCH"), 409, "LOT_EXPIRY_MISMATCH"},
		"stock changed":                    {with(connect.CodeFailedPrecondition, "STOCK_CHANGED"), 409, "STOCK_CHANGED"},
		"below reserved":                   {with(connect.CodeFailedPrecondition, "BELOW_RESERVED"), 409, "BELOW_RESERVED"},
		"schedule above price":             {with(connect.CodeFailedPrecondition, "SCHEDULE_ABOVE_PRICE"), 409, "SCHEDULE_ABOVE_PRICE"},
		"large price change":               {with(connect.CodeFailedPrecondition, "LARGE_PRICE_CHANGE"), 409, "LARGE_PRICE_CHANGE"},
		"promotion restricted":             {with(connect.CodeFailedPrecondition, "PROMOTION_RESTRICTED"), 409, "PROMOTION_RESTRICTED"},
		"active schedules":                 {with(connect.CodeFailedPrecondition, "ACTIVE_SCHEDULES"), 409, "ACTIVE_SCHEDULES"},
		"bundle restricted":                {with(connect.CodeFailedPrecondition, "BUNDLE_RESTRICTED"), 409, "BUNDLE_RESTRICTED"},
		"in active bundle":                 {with(connect.CodeFailedPrecondition, "IN_ACTIVE_BUNDLE"), 409, "IN_ACTIVE_BUNDLE"},
		"invalid transition":               {with(connect.CodeInvalidArgument, "INVALID_TRANSITION"), 400, "INVALID_TRANSITION"},
		"slug required":                    {with(connect.CodeInvalidArgument, "SLUG_REQUIRED"), 400, "SLUG_REQUIRED"},
		"invalid":                          {with(connect.CodeInvalidArgument, ""), 400, "INVALID_REQUEST"},
		"not found":                        {with(connect.CodeNotFound, ""), 404, "NOT_FOUND"},
		"a reason it does not know":        {with(connect.CodeAlreadyExists, "SOMETHING_NEW"), 409, "ALREADY_EXISTS"},
		"a known reason on the wrong code": {with(connect.CodeNotFound, "SLUG_TAKEN"), 404, "NOT_FOUND"},
		"not an admin":                     {with(connect.CodePermissionDenied, ""), 403, "FORBIDDEN"},
		"no staff token":                   {with(connect.CodeUnauthenticated, ""), 401, "UNAUTHENTICATED"},
		"keys not loaded":                  {with(connect.CodeUnavailable, ""), 503, "UNAVAILABLE"},
		"internal":                         {with(connect.CodeInternal, ""), 503, "UNAVAILABLE"},
	} {
		a.setErr(tc.err)
		r := allCatalogRoutes["update"]
		if resp, raw := g.do(t, r.method, catRoute+r.route, r.body, tok); resp.StatusCode != tc.status || !strings.Contains(raw, `"code":"`+tc.code+`"`) {
			t.Errorf("%s: %d %s, want %d %s", name, resp.StatusCode, raw, tc.status, tc.code)
		}
	}
}

func TestCatalogAdminRequestRefusals(t *testing.T) {
	g, a := startCatalogAdmin(t)
	tok := g.token(t)
	big := strings.Repeat("x", 100<<10)
	for name, tc := range map[string]struct {
		r      catRequest
		header []string
		status int
	}{
		"POST without Sec-Fetch-Site":  {allCatalogRoutes["status"], []string{"Sec-Fetch-Site", ""}, 403},
		"POST cross-site":              {allCatalogRoutes["status"], []string{"Sec-Fetch-Site", "cross-site"}, 403},
		"PATCH without Sec-Fetch-Site": {allCatalogRoutes["update"], []string{"Sec-Fetch-Site", ""}, 403},
		"PATCH cross-site":             {allCatalogRoutes["updsku"], []string{"Sec-Fetch-Site", "same-site"}, 403},
		"not JSON":                     {allCatalogRoutes["status"], []string{"Content-Type", "text/plain"}, 415},
		"an unknown field":             {catRequest{http.MethodPost, "products/" + productID + "/status", `{"version":1,"status":"ACTIVE","admin":true}`}, nil, 400},
		"a wrong type":                 {catRequest{http.MethodPost, "products/" + productID + "/status", `{"version":"x"}`}, nil, 400},
		"trailing data":                {catRequest{http.MethodPost, "products/" + productID + "/status", `{"version":1} {}`}, nil, 400},
		"an empty body":                {catRequest{http.MethodPatch, "products/" + productID, ``}, nil, 400},
		"100 KB to a small route":      {catRequest{http.MethodPost, "products/" + productID + "/status", `{"status":"` + big + `"}`}, nil, 413},
		"over 512 KB to a product":     {catRequest{http.MethodPost, "products", `{"translations":{"en":{"description":"` + strings.Repeat("x", 600<<10) + `"}}}`}, nil, 413},
	} {
		users := g.u.seen()
		if resp, raw := g.do(t, tc.r.method, catRoute+tc.r.route, tc.r.body, tok, tc.header...); resp.StatusCode != tc.status {
			t.Errorf("%s: %d %s, want %d", name, resp.StatusCode, raw, tc.status)
		}
		if (tc.status == 403 || tc.status == 415) && g.u.seen() != users { // a cross-site or wrong-type request never spends a user call
			t.Errorf("%s: user was asked to authorize a request that was refused on its face", name)
		}
	}
	if a.seen() != 0 {
		t.Errorf("catalog was called %d times for refused requests", a.seen())
	}
	// A product body of 100 KB is fine on the product routes (the 64 KB staff limit would refuse it).
	desc := strings.Repeat("d", 100<<10)
	if resp, raw := g.do(t, http.MethodPatch, catRoute+"products/"+productID, `{"version":1,"translations":{"en":{"description":"`+desc+`"}}}`, tok); resp.StatusCode != 200 {
		t.Errorf("a 100 KB product update: %d %s", resp.StatusCode, raw)
	}
}

// Staff calls have a bulkhead of their own: five slow ones in flight shed the sixth at once, and the
// shoppers' reads, which have another client, are not touched.
func TestCatalogAdminHasItsOwnBulkhead(t *testing.T) {
	a := &adminStub{hold: make(chan struct{}), entered: make(chan struct{}, 10)}
	g := startMgmtWith(t, io.Discard, false, serveCatalog(t, &stub{}, a).URL)
	g.ready(t)
	tok := g.token(t)
	var wg sync.WaitGroup
	statuses := make(chan int, 5)
	for range 5 {
		wg.Go(func() {
			resp, _ := g.do(t, http.MethodGet, catRoute+"products/"+productID, "", tok)
			statuses <- resp.StatusCode
		})
	}
	for range 5 {
		select {
		case <-a.entered:
		case <-time.After(5 * time.Second):
			t.Fatal("five staff calls never reached catalog")
		}
	}
	start := time.Now()
	if resp, raw := g.do(t, http.MethodGet, catRoute+"products/"+productID, "", tok); resp.StatusCode != 503 || time.Since(start) > time.Second {
		t.Errorf("the sixth staff call: %d %s after %v, want a prompt 503", resp.StatusCode, raw, time.Since(start))
	}
	if _, r := post(t, g.public, productQuery, ""); !strings.Contains(string(r.Data["product"]), `"name":"Formula"`) {
		t.Errorf("a shopper's read while the staff bulkhead is full: %+v", r)
	}
	close(a.hold)
	wg.Wait()
	close(statuses)
	for s := range statuses {
		if s != 200 {
			t.Errorf("a held staff call ended with %d", s)
		}
	}
}

// AuthorizeStaff has a user client of its own: a flood of anonymous passkey sign-ins that fills the staff
// client's bulkhead must not make the admin catalog calls 503.
func TestAuthorizeStaffIsNotStarvedByAnonymousSignIns(t *testing.T) {
	g, a := startCatalogAdmin(t)
	g.u.hold, g.u.entered = make(chan struct{}), make(chan struct{}, 10)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() { g.do(t, http.MethodPost, "/admin/api/v1/auth/login/begin", `{}`, "") })
	}
	for range 5 {
		select {
		case <-g.u.entered:
		case <-time.After(5 * time.Second):
			t.Fatal("five sign-ins never reached user")
		}
	}
	if resp, raw := g.do(t, http.MethodGet, catRoute+"products/"+productID, "", g.token(t)); resp.StatusCode != 200 {
		t.Errorf("an admin catalog call while the sign-in client is full: %d %s", resp.StatusCode, raw)
	}
	_ = a
	close(g.u.hold)
	wg.Wait()
}

func TestCatalogAdminListRoutesForwardTheTokenAndTheSearch(t *testing.T) {
	g, a := startCatalogAdmin(t)
	tok := g.token(t)
	resp, raw := g.do(t, http.MethodGet, catRoute+"products?status=DRAFT&status=ACTIVE&q=sua%20hipp&pageToken=t1&brandId=b1&categoryId=c1&outOfStock=true", "", tok)
	if resp.StatusCode != 200 || !strings.Contains(raw, `"available":7`) || !strings.Contains(raw, `"nextPageToken":"next"`) || a.token["list"] != tok {
		t.Errorf("list: %d %s", resp.StatusCode, raw)
	}
	if m := a.got["list"].(*catalogv1.ListAdminProductsRequest); len(m.GetStatuses()) != 2 || m.GetQ() != "sua hipp" || m.GetPageToken() != "t1" || m.GetBrandId() != "b1" || m.GetCategoryId() != "c1" || !m.GetOnlyOutOfStock() {
		t.Errorf("list request %v", m)
	}
	if resp, raw = g.do(t, http.MethodGet, catRoute+"taxonomy", "", tok); resp.StatusCode != 200 || !strings.Contains(raw, `"depth":1`) || a.token["taxonomy"] != tok {
		t.Errorf("taxonomy: %d %s", resp.StatusCode, raw)
	}
	resp, raw = g.do(t, http.MethodGet, catRoute+"skus?q=hipp", "", tok)
	if resp.StatusCode != 200 || !strings.Contains(raw, `"skuCode":"HIPP-2"`) || a.got["findskus"].(*catalogv1.ListAdminSkusRequest).GetQ() != "hipp" {
		t.Errorf("skus: %d %s", resp.StatusCode, raw)
	}
}

func TestCatalogAdminStockRoutes(t *testing.T) {
	g, a := startCatalogAdmin(t)
	tok := g.token(t)
	resp, raw := g.do(t, http.MethodGet, catRoute+"products/"+productID+"/inventory", "", tok)
	if resp.StatusCode != 200 || !strings.Contains(raw, `"onHand":9`) || !strings.Contains(raw, `"lotCode":"A"`) || a.token["stock"] != tok {
		t.Errorf("stock view: %d %s", resp.StatusCode, raw)
	}
	if m := a.got["stock"].(*catalogv1.GetProductStockRequest); m.GetProductId() != productID {
		t.Errorf("stock request %v", m)
	}
	resp, raw = g.do(t, http.MethodPost, catRoute+"inventory/receipts", `{"receiptId":"r1","note":"n","lines":[{"skuId":"s1","lotCode":"A","expiresOn":"2030-01-01","qty":5}]}`, tok)
	if resp.StatusCode != 200 || !strings.Contains(raw, `"onHand":9`) || a.token["receive"] != tok {
		t.Errorf("receipt: %d %s", resp.StatusCode, raw)
	}
	if m := a.got["receive"].(*catalogv1.ReceiveStockRequest); m.GetReceiptId() != "r1" || len(m.GetLines()) != 1 || m.GetLines()[0].GetQty() != 5 || m.GetLines()[0].GetExpiresOn() != "2030-01-01" {
		t.Errorf("receipt request %v", m)
	}
	resp, raw = g.do(t, http.MethodPost, catRoute+"inventory/adjustments", `{"adjustmentId":"a1","lines":[{"lotId":"l1","countedQty":3,"expectedOnHand":9}]}`, tok)
	if resp.StatusCode != 200 || !strings.Contains(raw, `"onHand":4`) {
		t.Errorf("adjustment: %d %s", resp.StatusCode, raw)
	}
	if m := a.got["adjust"].(*catalogv1.AdjustStockRequest); m.GetAdjustmentId() != "a1" || m.GetLines()[0].GetCountedQty() != 3 || m.GetLines()[0].GetExpectedOnHand() != 9 {
		t.Errorf("adjustment request %v", m)
	}
	// Same rules as the other writes: strict same-origin and JSON, and an admin cookie.
	before := a.seen()
	if resp, _ = g.do(t, http.MethodPost, catRoute+"inventory/receipts", `{"lines":[]}`, ""); resp.StatusCode != 401 || a.seen() != before {
		t.Errorf("without a cookie: %d", resp.StatusCode)
	}
	if resp, _ = g.do(t, http.MethodPost, catRoute+"inventory/receipts", `{"unknown":1}`, tok); resp.StatusCode != 400 || a.seen() != before {
		t.Errorf("an unknown field: %d", resp.StatusCode)
	}
}

func TestReviewModerationRoutesCarryTheAdminsTokenAndTheArguments(t *testing.T) {
	g, a := startCatalogAdmin(t)
	tok := g.token(t)
	resp, raw := g.do(t, http.MethodGet, catRoute+"reviews/pending?pageToken=t1", "", tok)
	if resp.StatusCode != 200 || !strings.Contains(raw, `"orderId":"o1"`) || !strings.Contains(raw, `"nextPageToken":"n"`) || a.token["pending"] != tok || a.got["pending"].(*catalogv1.ListPendingReviewsRequest).GetPageToken() != "t1" {
		t.Errorf("queue: %d %s (token %q)", resp.StatusCode, raw, a.token["pending"])
	}
	resp, raw = g.do(t, http.MethodPost, catRoute+"reviews/r1/status", `{"id":"x","status":"REJECTED"}`, tok) // the path names the review
	if m := a.got["setreview"].(*catalogv1.SetReviewStatusRequest); resp.StatusCode != 200 || !strings.Contains(raw, `"changed":true`) || a.token["setreview"] != tok || m.GetId() != "r1" || m.GetStatus() != "REJECTED" {
		t.Errorf("decision: %d %s %v", resp.StatusCode, raw, m)
	}
	before := a.seen()
	if resp, _ = g.do(t, http.MethodPost, catRoute+"reviews/r1/status", `{"status":"PUBLISHED"}`, ""); resp.StatusCode != 401 || a.seen() != before {
		t.Errorf("without a cookie: %d", resp.StatusCode)
	}
	if resp, _ = g.do(t, http.MethodGet, catRoute+"reviews/pending", "", ""); resp.StatusCode != 401 || a.seen() != before {
		t.Errorf("the queue without a cookie: %d", resp.StatusCode)
	}
}
