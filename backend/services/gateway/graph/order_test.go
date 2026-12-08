package graph_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

// fakeOrders counts calls, records what it was asked and answers with what the test set.
type fakeOrders struct {
	mu      sync.Mutex // the viewer's fields are resolved concurrently
	calls   int
	idemKey string
	in      model.CreateOrderInput
	payload *model.CreateOrderPayload
	// The shopper's own reads: what they were asked and what to answer.
	order    *model.Order
	list     *model.OrderConnection
	points   int64
	gotID    string
	gotFirst int
	gotAfter string
}

func (f *fakeOrders) MyOrder(_ context.Context, id string) (*model.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.gotID = f.calls+1, id
	return f.order, nil
}

func (f *fakeOrders) MyOrders(_ context.Context, first int, after string) (*model.OrderConnection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.gotFirst, f.gotAfter = f.calls+1, first, after
	return f.list, nil
}

func (f *fakeOrders) MyLoyalty(context.Context) (*model.Loyalty, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return &model.Loyalty{Points: f.points}, nil
}

func (f *fakeOrders) CreateOrder(_ context.Context, idemKey string, in model.CreateOrderInput) (*model.CreateOrderPayload, error) {
	f.calls, f.idemKey, f.in = f.calls+1, idemKey, in
	return f.payload, nil
}

const createOrder = `mutation { createOrder(input: {lines: [{skuId: "s1", qty: 2, expectedUnitPrice: 150000}], addressId: "a1", paymentMethod: COD, customerNote: "n", locale: VI}) {
  order { id orderNumber total lines { skuId lineTotal } } paymentRedirectUrl userErrors { code skuId currentPrice } } }`

func orderServer(f *fakeOrders, id session.Identity, idemKey string) response {
	return orderQuery(f, id, idemKey, createOrder)
}

func orderQuery(f *fakeOrders, id session.Identity, idemKey, query string) response {
	srv := handler.New(graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{Orders: f}, Complexity: graph.Complexity()}))
	srv.AddTransport(transport.POST{})
	srv.SetErrorPresenter(graph.PresentError(slog.New(slog.NewTextHandler(io.Discard, nil))))
	body, _ := json.Marshal(map[string]string{"query": query})
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body)).WithContext(session.With(context.Background(), id))
	req.Header.Set("Content-Type", "application/json")
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	raw, _ := io.ReadAll(rec.Result().Body)
	var r response
	if err := json.Unmarshal(raw, &r); err != nil {
		panic(string(raw))
	}
	return r
}

func TestCreateOrderNeedsASignedInShopperAndAnIdempotencyKey(t *testing.T) {
	placed := &model.CreateOrderPayload{UserErrors: []*model.OrderUserError{}, Order: &model.Order{ID: "o1", OrderNumber: "NB-1", Total: 300000, Lines: []*model.OrderLine{{SkuID: "s1", LineTotal: 300000}}}}
	for name, tc := range map[string]struct {
		id      session.Identity
		idemKey string
		want    any
	}{
		"anonymous":       {session.Identity{}, "0192f5a0-0000-7000-8000-000000000001", "UNAUTHENTICATED"},
		"no key":          {signedIn, "", "BAD_USER_INPUT"},
		"key and shopper": {signedIn, "0192f5a0-0000-7000-8000-000000000001", nil},
	} {
		f := &fakeOrders{payload: placed}
		r := orderServer(f, tc.id, tc.idemKey)
		if code(r) != tc.want || (f.calls == 1) != (tc.want == nil) {
			t.Errorf("%s: errors %+v, %d order calls", name, r.Errors, f.calls)
		}
	}
}

func TestTheOrderServiceGetsTheHeaderAndTheInputAsTheyWereSent(t *testing.T) {
	f := &fakeOrders{payload: &model.CreateOrderPayload{UserErrors: []*model.OrderUserError{}}}
	if r := orderServer(f, signedIn, "sent-in-the-header-0001"); len(r.Errors) != 0 {
		t.Fatal(r.Errors)
	}
	l := f.in.Lines[0]
	if f.idemKey != "sent-in-the-header-0001" || l.SkuID != "s1" || l.Qty != 2 || l.ExpectedUnitPrice != 150000 || f.in.AddressID != "a1" ||
		f.in.PaymentMethod != model.PaymentMethodCod || f.in.Locale != model.LocaleVi || *f.in.CustomerNote != "n" {
		t.Errorf("order got %q, %+v", f.idemKey, f.in)
	}
}

func TestARefusalToPlaceAnOrderIsDataNotAnError(t *testing.T) {
	sku, price := "s1", int64(160000)
	f := &fakeOrders{payload: &model.CreateOrderPayload{UserErrors: []*model.OrderUserError{{Code: model.OrderUserErrorCodePriceChanged, Message: "price changed", SkuID: &sku, CurrentPrice: &price}}}}
	r := orderServer(f, signedIn, "0192f5a0-0000-7000-8000-000000000001")
	if len(r.Errors) != 0 {
		t.Fatal(r.Errors)
	}
	var got struct {
		Order      *model.Order
		UserErrors []struct {
			Code         string
			SkuID        string
			CurrentPrice int64
		}
	}
	if err := json.Unmarshal(r.Data["createOrder"], &got); err != nil || got.Order != nil || len(got.UserErrors) != 1 || got.UserErrors[0].Code != "PRICE_CHANGED" || got.UserErrors[0].SkuID != "s1" || got.UserErrors[0].CurrentPrice != 160000 {
		t.Errorf("%s, %v", r.Data["createOrder"], err)
	}
}

func TestTheViewersOrdersAreReadForTheShopperAndAnUnknownOrderIsNull(t *testing.T) {
	placed := "2026-11-06T03:00:00Z"
	reason := model.OrderCancelReasonPaymentExpired
	f := &fakeOrders{order: &model.Order{ID: "o1", OrderNumber: "NB-1", PlacedAt: &placed, CancelReason: &reason, Shipment: &model.Shipment{Carrier: "GHN", TrackingCode: "T1", Status: "CREATED"}},
		list:   &model.OrderConnection{Nodes: []*model.Order{{ID: "o2"}}, PageInfo: &model.PageInfo{HasNextPage: true}},
		points: 70}
	r := orderQuery(f, signedIn, "", `{ viewer { order(id: "o1") { id placedAt cancelReason shipment { carrier trackingCode status } shippingAddress { phone } }
	  orders(after: "tok") { nodes { id } pageInfo { hasNextPage } } loyalty { points } } }`)
	if len(r.Errors) != 0 || f.gotID != "o1" || f.gotFirst != 20 || f.gotAfter != "tok" { // first defaults to 20
		t.Fatalf("errors %+v, asked %q, %d, %q", r.Errors, f.gotID, f.gotFirst, f.gotAfter)
	}
	var got struct {
		Order struct {
			ID, PlacedAt, CancelReason string
			Shipment                   struct{ Carrier, TrackingCode, Status string }
			ShippingAddress            *struct{ Phone string }
		}
		Orders struct {
			Nodes    []struct{ ID string }
			PageInfo struct{ HasNextPage bool }
		}
		Loyalty struct{ Points int64 }
	}
	if err := json.Unmarshal(r.Data["viewer"], &got); err != nil || got.Order.ID != "o1" || got.Order.PlacedAt != placed || got.Order.CancelReason != "PAYMENT_EXPIRED" || got.Order.Shipment.TrackingCode != "T1" ||
		got.Order.ShippingAddress != nil || len(got.Orders.Nodes) != 1 || !got.Orders.PageInfo.HasNextPage || got.Loyalty.Points != 70 {
		t.Errorf("%s, %v", r.Data["viewer"], err)
	}

	f = &fakeOrders{} // no such order
	if r := orderQuery(f, signedIn, "", `{ viewer { order(id: "x") { id } } }`); len(r.Errors) != 0 || string(r.Data["viewer"]) != `{"order":null}` {
		t.Errorf("unknown order: %s, %+v", r.Data["viewer"], r.Errors)
	}
}

func TestAnAnonymousViewerIsNullAndANoPageOfOrdersOutsideOneToFiftyIsRefused(t *testing.T) {
	f := &fakeOrders{}
	if r := orderQuery(f, session.Identity{}, "", `{ viewer { order(id: "o1") { id } orders { nodes { id } } loyalty { points } } }`); len(r.Errors) != 0 || string(r.Data["viewer"]) != "null" || f.calls != 0 {
		t.Errorf("anonymous: %s, %+v, %d calls", r.Data["viewer"], r.Errors, f.calls)
	}
	for _, first := range []string{"0", "-1", "51"} {
		if r := orderQuery(f, signedIn, "", `{ viewer { orders(first: `+first+`) { nodes { id } } } }`); code(r) != "BAD_USER_INPUT" || f.calls != 0 {
			t.Errorf("first %s: %+v, %d calls", first, r.Errors, f.calls)
		}
	}
	f.list = &model.OrderConnection{PageInfo: &model.PageInfo{}}
	if r := orderQuery(f, signedIn, "", `{ viewer { orders(first: 50) { nodes { id } } } }`); len(r.Errors) != 0 || f.gotFirst != 50 {
		t.Errorf("first 50: %+v", r.Errors)
	}
}
