package handler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1/orderv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

// fakeUseCases records what the handler passed and answers with what the test set.
type fakeUseCases struct {
	user, token string
	in          model.Request
	res         model.Result
	err         error
}

func (f *fakeUseCases) Create(_ context.Context, user, token string, in model.Request) (model.Result, error) {
	f.user, f.token, f.in = user, token, in
	return f.res, f.err
}

func (f *fakeUseCases) MyOrder(_ context.Context, user, _ string) (*model.Order, error) {
	f.user = user
	return f.res.Order, f.err
}

func (f *fakeUseCases) MyOrders(_ context.Context, user string, _ int32, _ string) ([]model.Order, string, error) {
	f.user = user
	return []model.Order{*f.res.Order}, "next", f.err
}

func (f *fakeUseCases) MyLoyalty(_ context.Context, user string) (int64, error) {
	f.user = user
	return 70, f.err
}

func (f *fakeUseCases) CheckPurchase(_ context.Context, user, _, _ string) error {
	f.user = user
	return f.err
}

func (f *fakeUseCases) Notice(context.Context, string) (model.OrderNotice, error) {
	return model.OrderNotice{UserID: "u", Number: "NB-1", Status: "CONFIRMED", Locale: "en", TotalVND: 9}, f.err
}

type fakeVerifier struct{}

func (fakeVerifier) Verify(_ context.Context, raw string) (string, string, authn.Result) {
	if raw == "good" {
		return "user-1", "sid", authn.Valid
	}
	return "", "", authn.Invalid
}

func start(t *testing.T, uc handler.UseCases) orderv1connect.OrderServiceClient {
	t.Helper()
	path, h := orderv1connect.NewOrderServiceHandler(handler.NewServer(uc, slog.New(slog.NewTextHandler(io.Discard, nil))),
		connect.WithInterceptors(authn.ForwardedUser(fakeVerifier{})))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return orderv1connect.NewOrderServiceClient(srv.Client(), srv.URL)
}

func create(token string) *connect.Request[orderv1.CreateOrderRequest] {
	req := connect.NewRequest(&orderv1.CreateOrderRequest{
		IdempotencyKey: "0192f5a0-0000-7000-8000-000000000001", AddressId: "addr", PaymentMethod: orderv1.PaymentMethod_PAYMENT_METHOD_MOMO, CustomerNote: "n", Locale: "vi",
		Lines: []*orderv1.LineInput{{SkuId: "s", Qty: 2, ExpectedUnitPriceVnd: 100}},
	})
	if token != "" {
		req.Header().Set(authn.UserTokenHeader, token)
	}
	return req
}

func TestTheRequestReachesTheUseCaseForTheShopperOfTheToken(t *testing.T) {
	uc := &fakeUseCases{res: model.Result{Order: &model.Order{ID: "o", Number: "NB-1", Status: "PENDING_PAYMENT", Method: "MOMO", Subtotal: 200, Total: 200,
		Lines: []model.OrderLine{{SkuID: "s", Name: "Sữa", Variant: "800g", Price: 100, Qty: 2}}}, RedirectURL: "/pay/1"}}
	res, err := start(t, uc).CreateOrder(context.Background(), create("good"))
	if err != nil {
		t.Fatal(err)
	}
	want := model.Request{Key: "0192f5a0-0000-7000-8000-000000000001", AddressID: "addr", Method: "MOMO", Note: "n", Locale: "vi", Lines: []model.Line{{SkuID: "s", Qty: 2, ExpectedPrice: 100}}}
	if uc.user != "user-1" || uc.token != "good" || uc.in.Key != want.Key || uc.in.Method != "MOMO" || uc.in.Lines[0] != want.Lines[0] || uc.in.Note != "n" {
		t.Errorf("use case got user %q, token %q, %+v", uc.user, uc.token, uc.in)
	}
	o := res.Msg.GetOrder()
	if o.GetOrderNumber() != "NB-1" || o.GetPaymentMethod() != orderv1.PaymentMethod_PAYMENT_METHOD_MOMO || o.GetLines()[0].GetLineTotalVnd() != 200 || res.Msg.GetPaymentRedirectUrl() != "/pay/1" || res.Msg.GetRefusal() != orderv1.Refusal_REFUSAL_UNSPECIFIED {
		t.Errorf("response = %v", res.Msg)
	}
}

func TestARefusalIsDataAndAFailureIsACode(t *testing.T) {
	uc := &fakeUseCases{res: model.Result{Refusal: model.RefusalPriceChanged, SkuID: "s", Price: 150}}
	res, err := start(t, uc).CreateOrder(context.Background(), create("good"))
	if err != nil || res.Msg.GetOrder() != nil || res.Msg.GetRefusal() != orderv1.Refusal_REFUSAL_PRICE_CHANGED || res.Msg.GetSkuId() != "s" || res.Msg.GetCurrentPriceVnd() != 150 {
		t.Errorf("refusal: %v, %v", res, err)
	}
	for name, tc := range map[string]struct {
		err   error
		token string
		want  connect.Code
	}{
		"no token":        {nil, "", connect.CodeUnauthenticated},
		"a refused token": {nil, "bad", connect.CodeUnauthenticated},
		"user said so":    {model.ErrUnauthenticated, "good", connect.CodeUnauthenticated},
		"a bad request":   {model.ErrInvalidArgument, "good", connect.CodeInvalidArgument},
		"a service down":  {model.ErrUnavailable, "good", connect.CodeUnavailable},
		"too slow":        {context.DeadlineExceeded, "good", connect.CodeUnavailable},
		"anything else":   {errors.New("boom"), "good", connect.CodeInternal},
	} {
		_, err := start(t, &fakeUseCases{err: tc.err}).CreateOrder(context.Background(), create(tc.token))
		if connect.CodeOf(err) != tc.want {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

func TestEveryRefusalReachesTheGatewayAsItsOwnCode(t *testing.T) {
	seen := map[orderv1.Refusal]model.Refusal{}
	for _, ref := range []model.Refusal{model.RefusalPriceChanged, model.RefusalSkuUnavailable, model.RefusalOutOfStock, model.RefusalAddressNotFound,
		model.RefusalInProgress, model.RefusalKeyReused, model.RefusalVoucherNotFound, model.RefusalVoucherExpired, model.RefusalVoucherMinOrder,
		model.RefusalVoucherNotApplicable, model.RefusalVoucherLimitReached, model.RefusalPurchaseLimit, model.RefusalPointsInsufficient, model.RefusalPointsNotApplicable} {
		res, err := start(t, &fakeUseCases{res: model.Result{Refusal: ref}}).CreateOrder(context.Background(), create("good"))
		got := res.Msg.GetRefusal()
		if err != nil || got == orderv1.Refusal_REFUSAL_UNSPECIFIED || seen[got] != 0 {
			t.Errorf("refusal %v: %v, %v", ref, got, err)
		}
		seen[got] = ref
	}
}

func TestOnlyTheGatewayMayCallOrder(t *testing.T) {
	procs := append(authn.Procedures(orderv1.File_order_v1_order_proto.Services().ByName("OrderService")),
		authn.Procedures(orderv1.File_order_v1_admin_proto.Services().ByName("PromotionAdminService"))...)
	procs = append(procs, authn.Procedures(orderv1.File_order_v1_admin_proto.Services().ByName("OrderAdminService"))...)
	procs = append(procs, authn.Procedures(orderv1.File_order_v1_order_proto.Services().ByName("OrderNoticeService"))...)
	if len(procs) != 30 || len(handler.Allow) != len(procs) {
		t.Fatalf("%d procedures, %d entries: the descriptor walk is broken or an RPC was added without an entry", len(procs), len(handler.Allow))
	}
	for _, p := range procs {
		want := "gateway"
		switch p {
		case orderv1connect.OrderServiceCheckPurchaseProcedure:
			want = "catalog" // reviews: catalog asks whether the shopper bought the product
		case orderv1connect.OrderNoticeServiceGetOrderNoticeProcedure:
			want = "notification" // notification tells the shopper about an order when it sends
		}
		if got := handler.Allow[p]; len(got) != 1 || got[0] != want {
			t.Errorf("%s: %v, want %s only", p, got, want)
		}
	}
}

func TestTheShoppersOwnReadsAreForTheShopperOfTheTokenAndNotFoundIsNotInternal(t *testing.T) {
	at := time.Date(2026, 11, 6, 3, 0, 0, 0, time.UTC)
	uc := &fakeUseCases{res: model.Result{Order: &model.Order{ID: "o", Number: "NB-1", Status: "CANCELLED", Method: "COD", PlacedAt: at, CancelledAt: &at, CancelReason: "PAYMENT_EXPIRED", Carrier: "GHN", Tracking: "T1",
		Lines: []model.OrderLine{{SkuID: "s", Price: 100, Qty: 2}}}}}
	c, ctx := start(t, uc), context.Background()
	one := connect.NewRequest(&orderv1.GetMyOrderRequest{Id: "o"})
	one.Header().Set(authn.UserTokenHeader, "good")
	res, err := c.GetMyOrder(ctx, one)
	o := res.Msg.GetOrder()
	if err != nil || uc.user != "user-1" || o.GetCancelReason() != "PAYMENT_EXPIRED" || o.GetCarrier() != "GHN" || o.GetTrackingCode() != "T1" || !o.GetPlacedAt().AsTime().Equal(at) ||
		!o.GetCancelledAt().AsTime().Equal(at) || o.GetDeliveredAt() != nil || o.GetLines()[0].GetLineTotalVnd() != 200 {
		t.Errorf("GetMyOrder: %v, %v", res, err)
	}
	list := connect.NewRequest(&orderv1.ListMyOrdersRequest{})
	list.Header().Set(authn.UserTokenHeader, "good")
	if lr, err := c.ListMyOrders(ctx, list); err != nil || len(lr.Msg.GetOrders()) != 1 || lr.Msg.GetNextPageToken() != "next" {
		t.Errorf("ListMyOrders: %v, %v", lr, err)
	}
	pts := connect.NewRequest(&orderv1.GetMyLoyaltyRequest{})
	pts.Header().Set(authn.UserTokenHeader, "good")
	if pr, err := c.GetMyLoyalty(ctx, pts); err != nil || pr.Msg.GetPoints() != 70 {
		t.Errorf("GetMyLoyalty: %v, %v", pr, err)
	}
	if _, err := c.GetMyOrder(ctx, connect.NewRequest(&orderv1.GetMyOrderRequest{Id: "o"})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("no token: %v", err)
	}
	uc.err = model.ErrNotFound
	one = connect.NewRequest(&orderv1.GetMyOrderRequest{Id: "o"})
	one.Header().Set(authn.UserTokenHeader, "good")
	if _, err := c.GetMyOrder(ctx, one); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("unknown order: %v, want NOT_FOUND", err)
	}
}

func TestCheckPurchaseIsForTheShopperOfTheTokenAndNotFoundIsNotFound(t *testing.T) {
	uc := &fakeUseCases{}
	req := func() *connect.Request[orderv1.CheckPurchaseRequest] {
		r := connect.NewRequest(&orderv1.CheckPurchaseRequest{OrderId: "o", ProductId: "p"})
		r.Header().Set(authn.UserTokenHeader, "good")
		return r
	}
	c := start(t, uc)
	if _, err := c.CheckPurchase(context.Background(), req()); err != nil || uc.user != "user-1" {
		t.Errorf("%v, user %q", err, uc.user)
	}
	uc.err = model.ErrNotFound
	if _, err := c.CheckPurchase(context.Background(), req()); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("not bought: %v", err)
	}
	if _, err := c.CheckPurchase(context.Background(), connect.NewRequest(&orderv1.CheckPurchaseRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("no token: %v", err)
	}
}

// notification gets what it needs to write to the shopper, and an unknown order is NOT_FOUND.
func TestAnOrderNoticeIsMapped(t *testing.T) {
	uc := &fakeUseCases{}
	n, err := (handler.NewServer(uc, slog.New(slog.NewTextHandler(io.Discard, nil)))).GetOrderNotice(context.Background(), connect.NewRequest(&orderv1.GetOrderNoticeRequest{OrderId: "o"}))
	if m := n.Msg; err != nil || m.GetUserId() != "u" || m.GetOrderNumber() != "NB-1" || m.GetStatus() != "CONFIRMED" || m.GetLocale() != "en" || m.GetTotalVnd() != 9 {
		t.Fatalf("%v, %v", n, err)
	}
	uc.err = model.ErrNotFound
	if _, err := (handler.NewServer(uc, slog.New(slog.NewTextHandler(io.Discard, nil)))).GetOrderNotice(context.Background(), connect.NewRequest(&orderv1.GetOrderNoticeRequest{})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("%v, want NOT_FOUND", err)
	}
}
