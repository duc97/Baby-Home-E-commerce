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
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1/orderv1connect"
)

const (
	promoPath = "/admin/api/v1/promotions/"
	voucherID = "0192f5a0-0000-7000-8000-0000000000a1"
)

// promoStub is order's promotion service: it keeps the request and the X-Staff-Token of each call and answers err or a voucher.
type promoStub struct {
	orderv1connect.UnimplementedPromotionAdminServiceHandler
	mu    sync.Mutex
	err   error
	calls int
	got   map[string]proto.Message
	token map[string]string
}

func (p *promoStub) setErr(err error) { p.mu.Lock(); p.err = err; p.mu.Unlock() }
func (p *promoStub) seen() int        { p.mu.Lock(); defer p.mu.Unlock(); return p.calls }

func (p *promoStub) enter(proc string, h http.Header, m proto.Message) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.got[proc], p.token[proc] = m, h.Get(authn.StaffTokenHeader)
	return p.err
}

func (p *promoStub) voucher() *orderv1.Voucher {
	return &orderv1.Voucher{Id: voucherID, Code: "NHABE50", Kind: "FIXED", Value: 50000, UsageLimit: 100}
}

func (p *promoStub) CreateVoucher(_ context.Context, r *connect.Request[orderv1.CreateVoucherRequest]) (*connect.Response[orderv1.CreateVoucherResponse], error) {
	return connect.NewResponse(&orderv1.CreateVoucherResponse{Voucher: p.voucher()}), p.enter("create", r.Header(), r.Msg)
}

func (p *promoStub) EndVoucher(_ context.Context, r *connect.Request[orderv1.EndVoucherRequest]) (*connect.Response[orderv1.EndVoucherResponse], error) {
	return connect.NewResponse(&orderv1.EndVoucherResponse{Voucher: p.voucher()}), p.enter("end", r.Header(), r.Msg)
}

func (p *promoStub) SetVoucherUsageLimit(_ context.Context, r *connect.Request[orderv1.SetVoucherUsageLimitRequest]) (*connect.Response[orderv1.SetVoucherUsageLimitResponse], error) {
	return connect.NewResponse(&orderv1.SetVoucherUsageLimitResponse{Voucher: p.voucher()}), p.enter("limit", r.Header(), r.Msg)
}

func (p *promoStub) GetVoucher(_ context.Context, r *connect.Request[orderv1.GetVoucherRequest]) (*connect.Response[orderv1.GetVoucherResponse], error) {
	return connect.NewResponse(&orderv1.GetVoucherResponse{Voucher: p.voucher()}), p.enter("get", r.Header(), r.Msg)
}

func (p *promoStub) ListVouchers(_ context.Context, r *connect.Request[orderv1.ListVouchersRequest]) (*connect.Response[orderv1.ListVouchersResponse], error) {
	return connect.NewResponse(&orderv1.ListVouchersResponse{Vouchers: []*orderv1.Voucher{p.voucher()}, NextPageToken: "next"}), p.enter("list", r.Header(), r.Msg)
}

func (p *promoStub) AssignVoucher(_ context.Context, r *connect.Request[orderv1.AssignVoucherRequest]) (*connect.Response[orderv1.AssignVoucherResponse], error) {
	return connect.NewResponse(&orderv1.AssignVoucherResponse{Changed: int32(len(r.Msg.GetUserIds()))}), p.enter("assign", r.Header(), r.Msg) // #nosec G115 -- a test
}

func (p *promoStub) UnassignVoucher(_ context.Context, r *connect.Request[orderv1.UnassignVoucherRequest]) (*connect.Response[orderv1.UnassignVoucherResponse], error) {
	return connect.NewResponse(&orderv1.UnassignVoucherResponse{Changed: 1}), p.enter("unassign", r.Header(), r.Msg)
}

func (p *promoStub) CreateGiftRule(_ context.Context, r *connect.Request[orderv1.CreateGiftRuleRequest]) (*connect.Response[orderv1.CreateGiftRuleResponse], error) {
	return connect.NewResponse(&orderv1.CreateGiftRuleResponse{Rule: &orderv1.GiftRule{Id: voucherID, Name: "khan"}}), p.enter("rule", r.Header(), r.Msg)
}

func (p *promoStub) EndGiftRule(_ context.Context, r *connect.Request[orderv1.EndGiftRuleRequest]) (*connect.Response[orderv1.EndGiftRuleResponse], error) {
	return connect.NewResponse(&orderv1.EndGiftRuleResponse{Rule: &orderv1.GiftRule{Id: voucherID}}), p.enter("endrule", r.Header(), r.Msg)
}

func (p *promoStub) ListGiftRules(_ context.Context, r *connect.Request[orderv1.ListGiftRulesRequest]) (*connect.Response[orderv1.ListGiftRulesResponse], error) {
	return connect.NewResponse(&orderv1.ListGiftRulesResponse{Rules: []*orderv1.GiftRule{{Id: voucherID}}}), p.enter("rules", r.Header(), r.Msg)
}

func (p *promoStub) CreateFlashSale(_ context.Context, r *connect.Request[orderv1.CreateFlashSaleRequest]) (*connect.Response[orderv1.CreateFlashSaleResponse], error) {
	return connect.NewResponse(&orderv1.CreateFlashSaleResponse{Sale: &orderv1.FlashSale{Id: voucherID}}), p.enter("flash", r.Header(), r.Msg)
}

func (p *promoStub) EndFlashSale(_ context.Context, r *connect.Request[orderv1.EndFlashSaleRequest]) (*connect.Response[orderv1.EndFlashSaleResponse], error) {
	return connect.NewResponse(&orderv1.EndFlashSaleResponse{Sale: &orderv1.FlashSale{Id: voucherID}}), p.enter("endflash", r.Header(), r.Msg)
}

func (p *promoStub) GetFlashSale(_ context.Context, r *connect.Request[orderv1.GetFlashSaleRequest]) (*connect.Response[orderv1.GetFlashSaleResponse], error) {
	return connect.NewResponse(&orderv1.GetFlashSaleResponse{Sale: &orderv1.FlashSale{Id: voucherID}}), p.enter("getflash", r.Header(), r.Msg)
}

func (p *promoStub) ListFlashSales(_ context.Context, r *connect.Request[orderv1.ListFlashSalesRequest]) (*connect.Response[orderv1.ListFlashSalesResponse], error) {
	return connect.NewResponse(&orderv1.ListFlashSalesResponse{Sales: []*orderv1.FlashSale{{Id: voucherID}}}), p.enter("flashes", r.Header(), r.Msg)
}

func startPromotions(t *testing.T) (mgmtGW, *promoStub) {
	t.Helper()
	p := &promoStub{got: map[string]proto.Message{}, token: map[string]string{}}
	mux := http.NewServeMux()
	path, h := orderv1connect.NewPromotionAdminServiceHandler(p, connect.WithInterceptors(gatewayOnly(t, "order", orderv1.File_order_v1_admin_proto.Services().ByName("PromotionAdminService"))))
	mux.Handle(path, h)
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	g := startMgmtWith(t, io.Discard, false, serveStub(t, &stub{}).URL, func(c *Config) { c.OrderURL, c.OrderAdminTimeout, c.OrderMaxInFlight = srv.URL, 2*time.Second, 10 })
	g.ready(t)
	return g, p
}

type promoRequest struct{ method, route, body string }

// allPromoRoutes is one valid request per route.
var allPromoRoutes = map[string]promoRequest{
	"create":   {http.MethodPost, "vouchers", `{"id":"` + voucherID + `","code":"NHABE50","kind":"FIXED","value":"50000","perUserLimit":1,"isPublic":true,"startsAt":"2030-01-01T00:00:00Z","endsAt":"2030-02-01T00:00:00Z"}`},
	"list":     {http.MethodGet, "vouchers?status=active&pageToken=abc", ""},
	"get":      {http.MethodGet, "vouchers/" + voucherID, ""},
	"end":      {http.MethodPost, "vouchers/" + voucherID + "/end", `{"id":"ignored"}`},
	"limit":    {http.MethodPost, "vouchers/" + voucherID + "/usage-limit", `{"usageLimit":200}`},
	"assign":   {http.MethodPost, "vouchers/" + voucherID + "/assignments", `{"phones":["0912345678","0000111222"]}`},
	"unassign": {http.MethodPost, "vouchers/" + voucherID + "/assignments/remove", `{"phones":["0912345678"]}`},
	"rule":     {http.MethodPost, "gift-rules", `{"id":"` + voucherID + `","name":"khan","minOrderTotalVnd":"300000","giftSkuId":"g1","giftQty":1,"startsAt":"2030-01-01T00:00:00Z","endsAt":"2030-02-01T00:00:00Z"}`},
	"endrule":  {http.MethodPost, "gift-rules/" + voucherID + "/end", `{}`},
	"rules":    {http.MethodGet, "gift-rules?status=active", ""},
	"flash":    {http.MethodPost, "flash-sales", `{"id":"` + voucherID + `","name":"sale","items":[{"skuId":"s1","salePriceVnd":"700","quota":10,"perUserLimit":2}],"startsAt":"2030-01-01T00:00:00Z","endsAt":"2030-01-02T00:00:00Z"}`},
	"endflash": {http.MethodPost, "flash-sales/" + voucherID + "/end", `{"id":"ignored"}`},
	"getflash": {http.MethodGet, "flash-sales/" + voucherID, ""},
	"flashes":  {http.MethodGet, "flash-sales", ""},
}

func TestPromotionRoutesAskUserThenForwardTheTokenAndTheArguments(t *testing.T) {
	g, p := startPromotions(t)
	tok, before := g.token(t), g.u.seen()
	for name, r := range allPromoRoutes {
		if resp, raw := g.do(t, r.method, promoPath+r.route, r.body, tok); resp.StatusCode != 200 || !strings.Contains(raw, `"success":true`) {
			t.Errorf("%s: %d %s", name, resp.StatusCode, raw)
		}
		if p.token[name] != tok {
			t.Errorf("%s reached order with X-Staff-Token %q, want the cookie's", name, p.token[name])
		}
	}
	// One AuthorizeStaff per request; assign and unassign also ask user to resolve the phones; 6 writes spend a step-up.
	if n := g.u.seen() - before; n != len(allPromoRoutes)+2+6 || p.seen() != len(allPromoRoutes) {
		t.Errorf("user was called %d times and order %d", n, p.seen())
	}
	if m := p.got["end"].(*orderv1.EndVoucherRequest); m.GetId() != voucherID { // the path names the voucher: it wins over the body
		t.Errorf("end request %v", m)
	}
	if m := p.got["endflash"].(*orderv1.EndFlashSaleRequest); m.GetId() != voucherID {
		t.Errorf("end flash sale request %v", m)
	}
	if m := p.got["flash"].(*orderv1.CreateFlashSaleRequest); len(m.GetItems()) != 1 || m.GetItems()[0].GetSalePriceVnd() != 700 || m.GetEndsAt().AsTime().Day() != 2 {
		t.Errorf("create flash sale request %v", m)
	}
	if m := p.got["get"].(*orderv1.GetVoucherRequest); m.GetId() != voucherID {
		t.Errorf("get request %v", m)
	}
	if m := p.got["list"].(*orderv1.ListVouchersRequest); m.GetStatus() != "active" || m.GetPageToken() != "abc" {
		t.Errorf("list request %v", m)
	}
	if m := p.got["limit"].(*orderv1.SetVoucherUsageLimitRequest); m.GetId() != voucherID || m.GetUsageLimit() != 200 {
		t.Errorf("limit request %v", m)
	}
	if m := p.got["create"].(*orderv1.CreateVoucherRequest); m.GetValue() != 50000 || m.GetStartsAt().AsTime().Year() != 2030 || !m.GetIsPublic() {
		t.Errorf("create request %v", m)
	}
	// The phones go to user; order gets account ids only, and the phone that matched nothing comes back to the admin.
	if m := p.got["assign"].(*orderv1.AssignVoucherRequest); m.GetVoucherId() != voucherID || strings.Join(m.GetUserIds(), ",") != "c-0912345678" {
		t.Errorf("assign request %v", m)
	}
	if _, raw := g.do(t, http.MethodPost, promoPath+allPromoRoutes["assign"].route, allPromoRoutes["assign"].body, tok); !strings.Contains(raw, `"unmatched":1`) || !strings.Contains(raw, `"changed":1`) {
		t.Errorf("assign answer %s", raw)
	}
	// Nothing matched: order is only asked whether the voucher exists, and nothing is assigned.
	calls, assigned := p.seen(), p.got["assign"]
	if _, raw := g.do(t, http.MethodPost, promoPath+allPromoRoutes["assign"].route, `{"phones":["0000111222"]}`, tok); p.seen() != calls+1 || p.got["assign"] != assigned || !strings.Contains(raw, `"changed":0`) {
		t.Errorf("no match: %d calls, %s", p.seen()-calls, raw)
	}
	p.setErr(connect.NewError(connect.CodeNotFound, nil)) // a voucher that is not there
	if resp, _ := g.do(t, http.MethodPost, promoPath+allPromoRoutes["assign"].route, `{"phones":["0000111222"]}`, tok); resp.StatusCode != 404 {
		t.Errorf("no match on a missing voucher: %d, want 404", resp.StatusCode)
	}
	p.setErr(nil)
	// By code: customer support has the code the shopper typed.
	if resp, _ := g.do(t, http.MethodGet, promoPath+"vouchers?code=NHABE50", "", tok); resp.StatusCode != 200 || p.got["get"].(*orderv1.GetVoucherRequest).GetCode() != "NHABE50" {
		t.Errorf("get by code: %v", p.got["get"])
	}
}

func TestPromotionRoutesCallNobodyWhenUserOrTheCookieSaysNo(t *testing.T) {
	g, p := startPromotions(t)
	tok := g.token(t)
	g.u.setErr(connect.NewError(connect.CodePermissionDenied, nil)) // a revoked role
	for name, r := range allPromoRoutes {
		if resp, raw := g.do(t, r.method, promoPath+r.route, r.body, tok); resp.StatusCode != 403 {
			t.Errorf("%s with a revoked role: %d %s", name, resp.StatusCode, raw)
		}
	}
	g.u.setErr(nil)
	for name, r := range allPromoRoutes {
		if resp, raw := g.do(t, r.method, promoPath+r.route, r.body, ""); resp.StatusCode != 401 {
			t.Errorf("%s without a cookie: %d %s", name, resp.StatusCode, raw)
		}
		req, _ := http.NewRequest(r.method, g.public+promoPath+r.route, strings.NewReader(r.body)) // the public listener has no such route
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "__Host-admin-access", Value: tok}) // #nosec G124 -- a request cookie, not one we set
		if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 404 {
			t.Errorf("%s on the public listener: %v", name, err)
		} else {
			_ = resp.Body.Close()
		}
	}
	if p.seen() != 0 {
		t.Errorf("order was called %d times", p.seen())
	}
}

func TestPromotionErrorsAreMappedFromOrdersCodesAndReasons(t *testing.T) {
	g, p := startPromotions(t)
	tok := g.token(t)
	refuse := func(code connect.Code, reason string) error {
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
		"a taken code":                {refuse(connect.CodeAlreadyExists, "CODE_TAKEN"), 409, "CODE_TAKEN"},
		"a limit that went down":      {refuse(connect.CodeFailedPrecondition, "USAGE_LIMIT_DECREASE"), 409, "USAGE_LIMIT_DECREASE"},
		"a restricted gift":           {refuse(connect.CodeFailedPrecondition, "PROMOTION_RESTRICTED"), 409, "PROMOTION_RESTRICTED"},
		"a sale price not lower":      {refuse(connect.CodeFailedPrecondition, "SALE_PRICE_NOT_LOWER"), 409, "SALE_PRICE_NOT_LOWER"},
		"a flash sale id reused":      {refuse(connect.CodeAlreadyExists, "FLASH_SALE_ID_REUSED"), 409, "FLASH_SALE_ID_REUSED"},
		"a reason this gateway lacks": {refuse(connect.CodeFailedPrecondition, "SOMETHING_NEW"), 503, "UNAVAILABLE"},
		"a reason on the wrong code":  {refuse(connect.CodeInternal, "CODE_TAKEN"), 503, "UNAVAILABLE"},
		"no such voucher":             {refuse(connect.CodeNotFound, ""), 404, "NOT_FOUND"},
		"a bad value":                 {refuse(connect.CodeInvalidArgument, ""), 400, "INVALID_REQUEST"},
		"not an admin":                {refuse(connect.CodePermissionDenied, ""), 403, "FORBIDDEN"},
	} {
		p.setErr(tc.err)
		r := allPromoRoutes["create"]
		if resp, raw := g.do(t, r.method, promoPath+r.route, r.body, tok); resp.StatusCode != tc.status || !strings.Contains(raw, `"code":"`+tc.code+`"`) {
			t.Errorf("%s: %d %s, want %d %s", name, resp.StatusCode, raw, tc.status, tc.code)
		}
		if tc.status == 503 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	p.setErr(nil)
	if resp, _ := g.do(t, http.MethodPost, promoPath+"vouchers", strings.Repeat(" ", 70<<10), tok); resp.StatusCode != 413 {
		t.Errorf("a body over 64 KB: %d", resp.StatusCode)
	}
}

// orderAdminStub is order's staff order service: it keeps the request and the X-Staff-Token of the call.
type orderAdminStub struct {
	orderv1connect.UnimplementedOrderAdminServiceHandler
	got   *orderv1.CancelOrderRequest
	ship  *orderv1.CreateShipmentRequest
	event *orderv1.RecordShipmentEventRequest
	list  *orderv1.ListOrdersRequest
	read  *orderv1.GetOrderRequest
	cod   *orderv1.ImportCODStatementRequest
	token string
	err   error
}

func (o *orderAdminStub) CreateShipment(_ context.Context, r *connect.Request[orderv1.CreateShipmentRequest]) (*connect.Response[orderv1.CreateShipmentResponse], error) {
	o.ship, o.token = r.Msg, r.Header().Get(authn.StaffTokenHeader)
	return connect.NewResponse(&orderv1.CreateShipmentResponse{ShipmentId: "s1", CodAmount: 42}), o.err
}

func (o *orderAdminStub) RecordShipmentEvent(_ context.Context, r *connect.Request[orderv1.RecordShipmentEventRequest]) (*connect.Response[orderv1.RecordShipmentEventResponse], error) {
	o.event = r.Msg
	return connect.NewResponse(&orderv1.RecordShipmentEventResponse{OrderStatus: "SHIPPED", ShipmentStatus: "PICKED_UP", Applied: true}), o.err
}

func (o *orderAdminStub) ListOrders(_ context.Context, r *connect.Request[orderv1.ListOrdersRequest]) (*connect.Response[orderv1.ListOrdersResponse], error) {
	o.list = r.Msg
	return connect.NewResponse(&orderv1.ListOrdersResponse{Orders: []*orderv1.OrderSummary{{OrderNumber: "NB-1"}}, NextPageToken: "n"}), o.err
}

func (o *orderAdminStub) GetOrder(_ context.Context, r *connect.Request[orderv1.GetOrderRequest]) (*connect.Response[orderv1.GetOrderResponse], error) {
	o.read = r.Msg
	return connect.NewResponse(&orderv1.GetOrderResponse{Phone: "+8490"}), o.err
}

func (o *orderAdminStub) GetOrderContact(_ context.Context, r *connect.Request[orderv1.GetOrderContactRequest]) (*connect.Response[orderv1.GetOrderContactResponse], error) {
	return connect.NewResponse(&orderv1.GetOrderContactResponse{Phone: "+84901234567", Address: "full address for " + r.Msg.GetId()}), o.err
}

func (o *orderAdminStub) ImportCODStatement(_ context.Context, r *connect.Request[orderv1.ImportCODStatementRequest]) (*connect.Response[orderv1.ImportCODStatementResponse], error) {
	o.cod = r.Msg
	return connect.NewResponse(&orderv1.ImportCODStatementResponse{StatementId: "s1", Collected: []string{"NB-1"}}), o.err
}

func (o *orderAdminStub) CancelOrder(_ context.Context, r *connect.Request[orderv1.CancelOrderRequest]) (*connect.Response[orderv1.CancelOrderResponse], error) {
	o.got, o.token = r.Msg, r.Header().Get(authn.StaffTokenHeader)
	return connect.NewResponse(&orderv1.CancelOrderResponse{Status: "CANCELLED"}), o.err
}

func TestCancelOrderRouteForwardsTheOrderAndTheToken(t *testing.T) {
	o := &orderAdminStub{}
	mux := http.NewServeMux()
	path, h := orderv1connect.NewOrderAdminServiceHandler(o, connect.WithInterceptors(gatewayOnly(t, "order", orderv1.File_order_v1_admin_proto.Services().ByName("OrderAdminService"))))
	mux.Handle(path, h)
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	g := startMgmtWith(t, io.Discard, false, serveStub(t, &stub{}).URL, func(c *Config) { c.OrderURL, c.OrderAdminTimeout, c.OrderMaxInFlight = srv.URL, 2*time.Second, 10 })
	g.ready(t)
	tok := g.token(t)
	if resp, raw := g.do(t, http.MethodPost, "/admin/api/v1/orders/"+voucherID+"/cancel", `{"id":"ignored"}`, tok); resp.StatusCode != 200 || !strings.Contains(raw, `"CANCELLED"`) || o.got.GetId() != voucherID || o.token != tok {
		t.Errorf("cancel: %d %s, order got %v with token %q", resp.StatusCode, raw, o.got, o.token)
	}
	refused := connect.NewError(connect.CodeFailedPrecondition, nil)
	refused.Meta().Set("Error-Reason", "ORDER_NOT_CANCELLABLE")
	o.err = refused
	if resp, raw := g.do(t, http.MethodPost, "/admin/api/v1/orders/"+voucherID+"/cancel", `{}`, tok); resp.StatusCode != http.StatusConflict || !strings.Contains(raw, "ORDER_NOT_CANCELLABLE") {
		t.Errorf("a refusal answered %d %s, want 409 with its reason", resp.StatusCode, raw)
	}
	if resp, _ := g.do(t, http.MethodPost, "/admin/api/v1/orders/"+voucherID+"/cancel", `{}`, ""); resp.StatusCode != 401 {
		t.Errorf("no cookie: %d, want 401", resp.StatusCode)
	}
	o.err = nil
	if resp, raw := g.do(t, http.MethodPost, "/admin/api/v1/orders/"+voucherID+"/shipments", `{"orderId":"ignored","carrier":"GHN","trackingCode":"T1","weightGrams":500}`, tok); resp.StatusCode != 200 || !strings.Contains(raw, `"s1"`) || o.ship.GetOrderId() != voucherID || o.ship.GetTrackingCode() != "T1" || o.token != tok {
		t.Errorf("create shipment: %d %s, order got %v", resp.StatusCode, raw, o.ship)
	}
	if resp, raw := g.do(t, http.MethodPost, "/admin/api/v1/shipment-events", `{"carrier":"GHN","trackingCode":"T1","status":"PICKED_UP","occurredAt":"2026-11-06T01:00:00Z"}`, tok); resp.StatusCode != 200 || !strings.Contains(raw, `"applied":true`) || o.event.GetOccurredAt().AsTime().Year() != 2026 {
		t.Errorf("record event: %d %s, order got %v", resp.StatusCode, raw, o.event)
	}
	if resp, raw := g.do(t, http.MethodGet, "/admin/api/v1/orders?status=CONFIRMED&pageToken=p", "", tok); resp.StatusCode != 200 || !strings.Contains(raw, "NB-1") || o.list.GetStatus() != "CONFIRMED" || o.list.GetPageToken() != "p" {
		t.Errorf("list orders: %d %s, order got %v", resp.StatusCode, raw, o.list)
	}
	if resp, raw := g.do(t, http.MethodGet, "/admin/api/v1/orders/"+voucherID, "", tok); resp.StatusCode != 200 || !strings.Contains(raw, "+8490") || o.read.GetId() != voucherID {
		t.Errorf("get order: %d %s, order got %v", resp.StatusCode, raw, o.read)
	}
	if resp, _ := g.do(t, http.MethodGet, "/admin/api/v1/orders/"+voucherID, "", ""); resp.StatusCode != 401 {
		t.Errorf("get order without a cookie: %d, want 401", resp.StatusCode)
	}
	if resp, raw := g.do(t, http.MethodPost, "/admin/api/v1/cod-statements", `{"carrier":"GHN","statementRef":"BK1","periodStart":"2026-10-01","periodEnd":"2026-10-31","totalAmount":9,"lines":[{"trackingCode":"T1","amount":9}]}`, tok); resp.StatusCode != 200 || !strings.Contains(raw, "NB-1") || o.cod.GetStatementRef() != "BK1" || o.cod.GetLines()[0].GetAmount() != 9 {
		t.Errorf("cod statement: %d %s, order got %v", resp.StatusCode, raw, o.cod)
	}
	big := `{"carrier":"GHN","statementRef":"` + strings.Repeat("x", 129<<10) + `"}`
	if resp, _ := g.do(t, http.MethodPost, "/admin/api/v1/cod-statements", big, tok); resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("a statement over 128 KiB: %d, want 413", resp.StatusCode)
	}
	clash := connect.NewError(connect.CodeFailedPrecondition, nil)
	clash.Meta().Set("Error-Reason", "STATEMENT_CONFLICT")
	o.err = clash
	if resp, raw := g.do(t, http.MethodPost, "/admin/api/v1/cod-statements", `{"carrier":"GHN"}`, tok); resp.StatusCode != http.StatusConflict || !strings.Contains(raw, "STATEMENT_CONFLICT") {
		t.Errorf("a statement conflict: %d %s, want 409", resp.StatusCode, raw)
	}
	o.err = connect.NewError(connect.CodeUnavailable, nil)
	if resp, _ := g.do(t, http.MethodPost, "/admin/api/v1/cod-statements", `{"carrier":"GHN"}`, tok); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("payment down: %d, want 503", resp.StatusCode)
	}
	if resp, _ := g.do(t, http.MethodPost, "/admin/api/v1/cod-statements", `{}`, ""); resp.StatusCode != 401 {
		t.Errorf("no cookie: %d, want 401", resp.StatusCode)
	}
	o.err = connect.NewError(connect.CodeNotFound, nil)
	if resp, raw := g.do(t, http.MethodGet, "/admin/api/v1/orders/"+voucherID, "", tok); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown order: %d %s, want 404", resp.StatusCode, raw)
	}
	o.err = connect.NewError(connect.CodeInvalidArgument, nil)
	if resp, raw := g.do(t, http.MethodGet, "/admin/api/v1/orders?status=NOPE", "", tok); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad status: %d %s, want 400", resp.StatusCode, raw)
	}
	o.err = nil
	taken := connect.NewError(connect.CodeAlreadyExists, nil)
	taken.Meta().Set("Error-Reason", "TRACKING_TAKEN")
	o.err = taken
	if resp, raw := g.do(t, http.MethodPost, "/admin/api/v1/orders/"+voucherID+"/shipments", `{"carrier":"GHN","trackingCode":"T1","weightGrams":500}`, tok); resp.StatusCode != http.StatusConflict || !strings.Contains(raw, "TRACKING_TAKEN") {
		t.Errorf("a refusal answered %d %s, want 409 with its reason", resp.StatusCode, raw)
	}
}
