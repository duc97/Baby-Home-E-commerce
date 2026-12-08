package order_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1/orderv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/order"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

// stub is the order service: it records what the call carried and answers as the test set.
type stub struct {
	orderv1connect.UnimplementedOrderServiceHandler
	token string
	req   *orderv1.CreateOrderRequest
	res   *orderv1.CreateOrderResponse
	err   error
	order *orderv1.Order // answers GetMyOrder and ListMyOrders
	next  string
}

func (s *stub) GetMyOrder(_ context.Context, req *connect.Request[orderv1.GetMyOrderRequest]) (*connect.Response[orderv1.GetMyOrderResponse], error) {
	s.token = req.Header().Get(authn.UserTokenHeader)
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(&orderv1.GetMyOrderResponse{Order: s.order}), nil
}

func (s *stub) ListMyOrders(_ context.Context, req *connect.Request[orderv1.ListMyOrdersRequest]) (*connect.Response[orderv1.ListMyOrdersResponse], error) {
	s.token = req.Header().Get(authn.UserTokenHeader)
	return connect.NewResponse(&orderv1.ListMyOrdersResponse{Orders: []*orderv1.Order{s.order}, NextPageToken: s.next}), nil
}

func (s *stub) GetMyLoyalty(context.Context, *connect.Request[orderv1.GetMyLoyaltyRequest]) (*connect.Response[orderv1.GetMyLoyaltyResponse], error) {
	return connect.NewResponse(&orderv1.GetMyLoyaltyResponse{Points: 70}), nil
}

func (s *stub) CreateOrder(_ context.Context, req *connect.Request[orderv1.CreateOrderRequest]) (*connect.Response[orderv1.CreateOrderResponse], error) {
	s.token, s.req = req.Header().Get(authn.UserTokenHeader), req.Msg
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(s.res), nil
}

func client(t *testing.T, s *stub) *order.Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(orderv1connect.NewOrderServiceHandler(s))
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return order.New(srv.Client(), srv.URL, time.Second, order.Resilience{MaxInFlight: 4, Logger: slog.New(slog.DiscardHandler)})
}

func input(qty int) model.CreateOrderInput {
	note := "giao giờ hành chính"
	return model.CreateOrderInput{
		Lines:     []*model.OrderLineInput{{SkuID: "s1", Qty: qty, ExpectedUnitPrice: 150000}},
		AddressID: "a1", PaymentMethod: model.PaymentMethodMomo, CustomerNote: &note, Locale: model.LocaleEn,
	}
}

func signed() context.Context {
	return session.With(context.Background(), session.Identity{UserID: "u1", Token: "the-token"})
}

func TestTheRequestCarriesTheShoppersTokenAndTheInput(t *testing.T) {
	s := &stub{res: &orderv1.CreateOrderResponse{Order: &orderv1.Order{Id: "o1", OrderNumber: "NB-1", Status: "PENDING_PAYMENT", PaymentMethod: orderv1.PaymentMethod_PAYMENT_METHOD_MOMO,
		SubtotalVnd: 300000, TotalVnd: 300000, Lines: []*orderv1.OrderLine{{SkuId: "s1", ProductName: "Sữa", VariantLabel: "800g", UnitPriceVnd: 150000, Qty: 2, LineTotalVnd: 300000}}}, PaymentRedirectUrl: "/pay/1"}}
	got, err := client(t, s).CreateOrder(signed(), "key-0123456789abcdef", input(2))
	if err != nil {
		t.Fatal(err)
	}
	r, l := s.req, s.req.GetLines()[0]
	if s.token != "the-token" || r.GetIdempotencyKey() != "key-0123456789abcdef" || r.GetPaymentMethod() != orderv1.PaymentMethod_PAYMENT_METHOD_MOMO || r.GetLocale() != "en" ||
		r.GetAddressId() != "a1" || r.GetCustomerNote() != "giao giờ hành chính" || l.GetSkuId() != "s1" || l.GetQty() != 2 || l.GetExpectedUnitPriceVnd() != 150000 {
		t.Errorf("order service got token %q, %v", s.token, r)
	}
	o := got.Order
	if len(got.UserErrors) != 0 || o.ID != "o1" || o.OrderNumber != "NB-1" || o.PaymentMethod != model.PaymentMethodMomo || o.Total != 300000 || got.PaymentRedirectURL == nil || *got.PaymentRedirectURL != "/pay/1" || o.Lines[0].ProductName != "Sữa" || o.Lines[0].LineTotal != 300000 {
		t.Errorf("payload = %+v, %+v", got, o)
	}
}

func TestARefusalBecomesAUserError(t *testing.T) {
	for refusal, want := range map[orderv1.Refusal]model.OrderUserErrorCode{
		orderv1.Refusal_REFUSAL_PRICE_CHANGED:           model.OrderUserErrorCodePriceChanged,
		orderv1.Refusal_REFUSAL_SKU_UNAVAILABLE:         model.OrderUserErrorCodeSkuUnavailable,
		orderv1.Refusal_REFUSAL_OUT_OF_STOCK:            model.OrderUserErrorCodeOutOfStock,
		orderv1.Refusal_REFUSAL_ADDRESS_NOT_FOUND:       model.OrderUserErrorCodeAddressNotFound,
		orderv1.Refusal_REFUSAL_IDEMPOTENCY_IN_PROGRESS: model.OrderUserErrorCodeIdempotencyInProgress,
		orderv1.Refusal_REFUSAL_IDEMPOTENCY_KEY_REUSED:  model.OrderUserErrorCodeIdempotencyKeyReused,
		orderv1.Refusal_REFUSAL_VOUCHER_NOT_FOUND:       model.OrderUserErrorCodeVoucherNotFound,
		orderv1.Refusal_REFUSAL_VOUCHER_EXPIRED:         model.OrderUserErrorCodeVoucherExpired,
		orderv1.Refusal_REFUSAL_VOUCHER_MIN_ORDER:       model.OrderUserErrorCodeVoucherMinOrder,
		orderv1.Refusal_REFUSAL_VOUCHER_NOT_APPLICABLE:  model.OrderUserErrorCodeVoucherNotApplicable,
		orderv1.Refusal_REFUSAL_VOUCHER_LIMIT_REACHED:   model.OrderUserErrorCodeVoucherLimitReached,
		orderv1.Refusal_REFUSAL_PURCHASE_LIMIT_EXCEEDED: model.OrderUserErrorCodePurchaseLimitExceeded,
		orderv1.Refusal_REFUSAL_POINTS_INSUFFICIENT:     model.OrderUserErrorCodePointsInsufficient,
		orderv1.Refusal_REFUSAL_POINTS_NOT_APPLICABLE:   model.OrderUserErrorCodePointsNotApplicable,
	} {
		s := &stub{res: &orderv1.CreateOrderResponse{Refusal: refusal, SkuId: "s1", CurrentPriceVnd: 160000}}
		got, err := client(t, s).CreateOrder(signed(), "key-0123456789abcdef", input(1))
		if err != nil || got.Order != nil || len(got.UserErrors) != 1 || got.UserErrors[0].Code != want {
			t.Errorf("%v: %+v, %v", refusal, got, err)
		}
	}
	for _, r := range []orderv1.Refusal{orderv1.Refusal_REFUSAL_PRICE_CHANGED, orderv1.Refusal_REFUSAL_PURCHASE_LIMIT_EXCEEDED} {
		s := &stub{res: &orderv1.CreateOrderResponse{Refusal: r, SkuId: "s1", CurrentPriceVnd: 160000}}
		got, _ := client(t, s).CreateOrder(signed(), "key-0123456789abcdef", input(1))
		if e := got.UserErrors[0]; *e.CurrentPrice != 160000 || *e.SkuID != "s1" {
			t.Errorf("%v carries %+v", r, e)
		}
	}
}

func TestWhatCannotBeAnOrderNeverReachesTheOrderService(t *testing.T) {
	s := &stub{res: &orderv1.CreateOrderResponse{}}
	c := client(t, s)
	tooMany := input(1)
	tooMany.Lines = make([]*model.OrderLineInput, 101)
	for name, in := range map[string]model.CreateOrderInput{"quantity 0": input(0), "quantity 100": input(100), "an int that would wrap": input(1 << 32), "101 lines": tooMany} {
		if _, err := c.CreateOrder(signed(), "key-0123456789abcdef", in); !errors.Is(err, model.ErrInvalidArgument) || s.req != nil {
			t.Errorf("%s: %v, reached the service: %v", name, err, s.req != nil)
		}
	}
}

func TestFailuresAreTheModelsErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		err  *connect.Error
		want error
	}{
		"a refused token":   {connect.NewError(connect.CodeUnauthenticated, nil), model.ErrTokenExpired},
		"a bad request":     {connect.NewError(connect.CodeInvalidArgument, nil), model.ErrInvalidArgument},
		"a service down":    {connect.NewError(connect.CodeUnavailable, nil), model.ErrUnavailable},
		"an internal error": {connect.NewError(connect.CodeInternal, nil), model.ErrUnavailable},
	} {
		if _, err := client(t, &stub{err: tc.err}).CreateOrder(signed(), "key-0123456789abcdef", input(1)); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

func TestPointsGoInAndTheirDiscountsComeOut(t *testing.T) {
	s := &stub{res: &orderv1.CreateOrderResponse{Order: &orderv1.Order{Id: "o1", Status: "CONFIRMED", PointsDiscountVnd: 300,
		Lines: []*orderv1.OrderLine{{SkuId: "s1", UnitPriceVnd: 1000, Qty: 1, PointsDiscountVnd: 300}}}}}
	in := input(1)
	points := 30
	in.Points = &points
	got, err := client(t, s).CreateOrder(signed(), "key-0123456789abcdef", in)
	if err != nil || s.req.GetPoints() != 30 || got.Order.PointsDiscount != 300 || got.Order.Lines[0].PointsDiscount != 300 {
		t.Errorf("%v, sent %d, got %+v", err, s.req.GetPoints(), got)
	}
}

func TestAVoucherGoesInAndItsDiscountsComeOut(t *testing.T) {
	s := &stub{res: &orderv1.CreateOrderResponse{Order: &orderv1.Order{Id: "o1", Status: "CONFIRMED", PaymentMethod: orderv1.PaymentMethod_PAYMENT_METHOD_ZERO_TOTAL,
		SubtotalVnd: 1000, VoucherDiscountVnd: 1000, Lines: []*orderv1.OrderLine{
			{SkuId: "s1", UnitPriceVnd: 1000, Qty: 1, VoucherDiscountVnd: 1000},
			{SkuId: "g1", Qty: 1, IsGift: true}}}}}
	in := input(1)
	code := "SAVE10"
	in.VoucherCode = &code
	got, err := client(t, s).CreateOrder(signed(), "key-0123456789abcdef", in)
	if err != nil || s.req.GetVoucherCode() != "SAVE10" {
		t.Fatalf("%v, sent %q", err, s.req.GetVoucherCode())
	}
	o := got.Order
	if o.PaymentMethod != model.PaymentMethodZeroTotal || o.VoucherDiscount != 1000 || o.Lines[0].VoucherDiscount != 1000 || o.Lines[0].IsGift || !o.Lines[1].IsGift {
		t.Errorf("order = %+v, %+v, %+v", o, o.Lines[0], o.Lines[1])
	}
}

func TestAnOrderOfTheShopperComesOutWithOnlyWhatItHas(t *testing.T) {
	at := timestamppb.New(time.Date(2026, 11, 6, 10, 0, 0, 0, time.FixedZone("ICT", 7*3600)))
	full := &orderv1.Order{Id: "o1", OrderNumber: "NB-1", Status: "SHIPPED", PaymentMethod: orderv1.PaymentMethod_PAYMENT_METHOD_COD, PlacedAt: at, CancelReason: "STAFF_CANCELLED",
		RecipientName: "An", RecipientPhone: "+84900000000", Address: "1 Lê Lợi", Carrier: "GHN", TrackingCode: "T1", ShipmentStatus: "IN_TRANSIT", Lines: []*orderv1.OrderLine{{SkuId: "s1", ProductId: "p1", Qty: 2}}}
	s := &stub{order: full}
	o, err := client(t, s).MyOrder(signed(), "o1")
	if err != nil || s.token != "the-token" || *o.PlacedAt != "2026-11-06T03:00:00Z" || o.DeliveredAt != nil || *o.CancelReason != model.OrderCancelReasonStaffCancelled ||
		o.ShippingAddress.Phone != "+84900000000" || o.Shipment.TrackingCode != "T1" || o.Shipment.Status != "IN_TRANSIT" || o.PaymentMethod != model.PaymentMethodCod || o.Lines[0].Qty != 2 || o.Lines[0].ProductID != "p1" {
		t.Errorf("%+v, %v", o, err)
	}
	s.order = &orderv1.Order{Id: "o2", CancelReason: "A_REASON_FROM_THE_FUTURE"} // anonymised, no shipment, a reason this gateway does not know
	if o, err = client(t, s).MyOrder(signed(), "o2"); err != nil || o.CancelReason != nil || o.ShippingAddress != nil || o.Shipment != nil || o.PlacedAt != nil {
		t.Errorf("%+v, %v", o, err)
	}
	page, err := client(t, &stub{order: full, next: "n"}).MyOrders(signed(), 20, "")
	if err != nil || len(page.Nodes) != 1 || !page.PageInfo.HasNextPage || *page.PageInfo.EndCursor != "n" {
		t.Errorf("%+v, %v", page, err)
	}
	if page, err = client(t, &stub{order: full}).MyOrders(signed(), 20, ""); err != nil || page.PageInfo.HasNextPage || page.PageInfo.EndCursor != nil {
		t.Errorf("last page %+v, %v", page, err)
	}
	if l, err := client(t, s).MyLoyalty(signed()); err != nil || l.Points != 70 {
		t.Errorf("%+v, %v", l, err)
	}
}

func TestAnOrderThatIsNotTheShoppersIsNullAndAFailureIsAnError(t *testing.T) {
	if o, err := client(t, &stub{err: connect.NewError(connect.CodeNotFound, nil)}).MyOrder(signed(), "o1"); o != nil || err != nil {
		t.Errorf("not found: %+v, %v", o, err)
	}
	if _, err := client(t, &stub{err: connect.NewError(connect.CodeUnavailable, nil)}).MyOrder(signed(), "o1"); !errors.Is(err, model.ErrUnavailable) {
		t.Errorf("down: %v", err)
	}
}
