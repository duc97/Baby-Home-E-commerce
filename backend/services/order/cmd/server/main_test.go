package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1/orderv1connect"
	paymentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1/paymentv1connect"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/migrations"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func waitFor(t *testing.T, url string) *http.Response {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := http.Get(url) // #nosec G107 -- test URL
		if err == nil {
			return resp
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never answered: %v", url, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestEnvExampleListsEveryVariable(t *testing.T) {
	out, err := config.Example[Config](serviceName)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ORDER_ENV=\n", "ORDER_HTTP_ADDR=:8080\n", "ORDER_ADMIN_ADDR=:9090\n", "ORDER_DATABASE_URL_FILE=\n", "ORDER_TRUSTED_CALLERS_FILE=\n", "ORDER_SERVICE_KEY_FILE=\n",
		"ORDER_USER_JWKS_URL=\n", "ORDER_CATALOG_URL=\n", "ORDER_CATALOG_TIMEOUT=5s\n", "ORDER_USER_URL=\n", "ORDER_USER_TIMEOUT=3s\n", "ORDER_PAYMENT_URL=\n", "ORDER_PAYMENT_TIMEOUT=3s\n", "ORDER_NATS_URL=\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("example lacks %q:\n%s", want, out)
		}
	}
}

func TestProbeTargetUsesLoopbackForAWildcardAddress(t *testing.T) {
	for addr, want := range map[string]string{
		":9090":        "http://127.0.0.1:9090/readyz",
		"0.0.0.0:9090": "http://127.0.0.1:9090/readyz",
		"10.0.0.5:91":  "http://10.0.0.5:91/readyz",
	} {
		if got, err := readyzURL(addr); err != nil || got != want {
			t.Errorf("readyzURL(%q) = %q, %v; want %q", addr, got, err, want)
		}
	}
	if _, err := readyzURL("no-port"); err == nil {
		t.Error("readyzURL accepted an address without a port")
	}
}

const (
	skuA      = "00000000-0000-7000-8000-0000000000a1"
	productA  = "00000000-0000-7000-8000-0000000000e1"
	addressID = "00000000-0000-7000-8000-0000000000d1"
	userID    = "0192f5a0-0000-7000-9000-000000000001"
)

// fakeCatalog sells skuA at 100 and holds anything.
type fakeCatalog struct {
	catalogv1connect.UnimplementedCatalogServiceHandler
	reserved chan string
}

func (fakeCatalog) GetPrices(_ context.Context, req *connect.Request[catalogv1.GetPricesRequest]) (*connect.Response[catalogv1.GetPricesResponse], error) {
	var out []*catalogv1.SkuPrice
	for _, id := range req.Msg.GetSkuIds() {
		if id == skuA {
			out = append(out, &catalogv1.SkuPrice{SkuId: id, PriceVnd: 100, IsActive: true, ProductId: productA})
		}
	}
	return connect.NewResponse(&catalogv1.GetPricesResponse{Prices: out}), nil
}

// ScheduleFlashSale refuses a price of 1001 the way catalog does: FAILED_PRECONDITION with the reason in a header.
func (fakeCatalog) ScheduleFlashSale(_ context.Context, req *connect.Request[catalogv1.ScheduleFlashSaleRequest]) (*connect.Response[catalogv1.ScheduleFlashSaleResponse], error) {
	if req.Msg.GetItems()[0].GetPriceVnd() == 1001 {
		e := connect.NewError(connect.CodeFailedPrecondition, errors.New("SALE_PRICE_NOT_LOWER"))
		e.Meta().Set("Error-Reason", "SALE_PRICE_NOT_LOWER")
		return nil, e
	}
	return connect.NewResponse(&catalogv1.ScheduleFlashSaleResponse{}), nil
}

func (fakeCatalog) GetProducts(_ context.Context, _ *connect.Request[catalogv1.GetProductsRequest]) (*connect.Response[catalogv1.GetProductsResponse], error) {
	return connect.NewResponse(&catalogv1.GetProductsResponse{Products: []*catalogv1.Product{{Id: productA, Name: "Sữa", Skus: []*catalogv1.Sku{{Id: skuA, SkuCode: "SUA", VariantLabel: "800g"}}}}}), nil
}

func (f fakeCatalog) Reserve(_ context.Context, req *connect.Request[catalogv1.ReserveRequest]) (*connect.Response[catalogv1.ReserveResponse], error) {
	f.reserved <- req.Msg.GetOrderId()
	return connect.NewResponse(&catalogv1.ReserveResponse{}), nil
}

// fakePayment opens any payment as PENDING.
type fakePayment struct {
	paymentv1connect.UnimplementedPaymentServiceHandler
}

func (fakePayment) CreatePayment(_ context.Context, req *connect.Request[paymentv1.CreatePaymentRequest]) (*connect.Response[paymentv1.CreatePaymentResponse], error) {
	return connect.NewResponse(&paymentv1.CreatePaymentResponse{Payment: &paymentv1.Payment{Id: "p1", Status: "PENDING", AmountVnd: req.Msg.GetAmountVnd(), RedirectUrl: "/sandbox/pay/p1"}}), nil
}

// fakeUser knows one address, and only for the shopper whose token order passes on.
type fakeUser struct {
	userv1connect.UnimplementedUserServiceHandler
	token string
}

func (f fakeUser) GetCheckoutAddress(_ context.Context, req *connect.Request[userv1.GetCheckoutAddressRequest]) (*connect.Response[userv1.GetCheckoutAddressResponse], error) {
	if req.Header().Get(authn.UserTokenHeader) != f.token || req.Msg.GetAddressId() != addressID {
		return nil, connect.NewError(connect.CodeNotFound, nil)
	}
	return connect.NewResponse(&userv1.GetCheckoutAddressResponse{
		Address: &userv1.Address{Id: addressID, RecipientName: "Mẹ Bé", Phone: "+84912345678", ProvinceCode: "P1", WardCode: "W1", StreetLine: "18 Trần Duy Hưng"}, ProvinceName: "Hà Nội", WardName: "Phường B"}), nil
}

func secret(t *testing.T, text string) config.Secret {
	t.Helper()
	var s config.Secret
	if err := s.UnmarshalText([]byte(text)); err != nil {
		t.Fatal(err)
	}
	return s
}

// h2cServer serves h as order's clients speak to it: gRPC over cleartext HTTP/2.
func h2cServer(h http.Handler) *httptest.Server {
	srv := httptest.NewUnstartedServer(h)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	return srv
}

// TestServeEndToEnd wires order exactly as main does, against a real Postgres, a real JWKS, and a
// catalog and user that each only answer a caller holding order's service token.
func TestServeEndToEnd(t *testing.T) {
	gatewaySeed, orderSeed, userSeed, notificationSeed := strings.Repeat("01", 32), strings.Repeat("02", 32), strings.Repeat("03", 32), strings.Repeat("04", 32)
	pub := func(seed string) string {
		k, err := authn.PublicKeyHex(seed)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	issuer, err := authn.NewIssuer(userSeed)
	if err != nil {
		t.Fatal(err)
	}
	token, err := issuer.Issue(userID, "sid")
	if err != nil {
		t.Fatal(err)
	}

	catalogAuth, err := authn.NewServiceVerifier("catalog", "order:"+pub(orderSeed), authn.Allow{
		catalogv1connect.CatalogServiceGetPricesProcedure:         {"order"},
		catalogv1connect.CatalogServiceGetProductsProcedure:       {"order"},
		catalogv1connect.CatalogServiceReserveProcedure:           {"order"},
		catalogv1connect.CatalogServiceScheduleFlashSaleProcedure: {"order"},
	}, discard)
	if err != nil {
		t.Fatal(err)
	}
	reserved := make(chan string, 4)
	catalogMux := http.NewServeMux()
	catalogMux.Handle(catalogv1connect.NewCatalogServiceHandler(fakeCatalog{reserved: reserved}, connect.WithInterceptors(catalogAuth)))
	catalogSrv := h2cServer(catalogMux)
	defer catalogSrv.Close()

	userAuth, err := authn.NewServiceVerifier("user", "order:"+pub(orderSeed), authn.Allow{userv1connect.UserServiceGetCheckoutAddressProcedure: {"order"}}, discard)
	if err != nil {
		t.Fatal(err)
	}
	userMux := http.NewServeMux()
	userMux.Handle(userv1connect.NewUserServiceHandler(fakeUser{token: token}, connect.WithInterceptors(userAuth)))
	userSrv := h2cServer(userMux)
	defer userSrv.Close()

	paymentAuth, err := authn.NewServiceVerifier("payment", "order:"+pub(orderSeed), authn.Allow{paymentv1connect.PaymentServiceCreatePaymentProcedure: {"order"}}, discard)
	if err != nil {
		t.Fatal(err)
	}
	paymentMux := http.NewServeMux()
	paymentMux.Handle(paymentv1connect.NewPaymentServiceHandler(fakePayment{}, connect.WithInterceptors(paymentAuth)))
	paymentSrv := h2cServer(paymentMux)
	defer paymentSrv.Close()

	jwks := httptest.NewServer(issuer.JWKSHandler())
	defer jwks.Close()
	adminIssuer, err := authn.NewAdminIssuer(strings.Repeat("04", 32))
	if err != nil {
		t.Fatal(err)
	}
	adminJWKS := httptest.NewServer(adminIssuer.JWKSHandler())
	defer adminJWKS.Close()

	cfg := Config{
		Env: "dev", HTTPAddr: freeAddr(t), AdminAddr: freeAddr(t), DBMaxConns: 8,
		ReadyTimeout: time.Second, ShutdownTimeout: 5 * time.Second,
		DatabaseURL:    pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", serviceName, migrations.FS),
		TrustedCallers: secret(t, "gateway:"+pub(gatewaySeed)+"\nnotification:"+pub(notificationSeed)), ServiceKey: secret(t, orderSeed),
		NATSURL:     "nats://" + freeAddr(t), // nothing there: order serves, the events wait
		UserJWKSURL: jwks.URL, UserAdminJWKSURL: adminJWKS.URL, CatalogURL: catalogSrv.URL, CatalogTimeout: 2 * time.Second, UserURL: userSrv.URL, UserTimeout: 2 * time.Second,
		PaymentURL: paymentSrv.URL, PaymentTimeout: 2 * time.Second,
	}
	logger, err := logging.New(io.Discard, logging.Config{Service: serviceName, Env: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	var level slog.LevelVar
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, logger, &level, cfg) }()

	for url, want := range map[string]int{
		"http://" + cfg.AdminAddr + "/readyz": http.StatusOK,
		"http://" + cfg.HTTPAddr + "/readyz":  http.StatusNotFound, // probes are not on the API port
	} {
		resp := waitFor(t, url)
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s = %d, want %d", url, resp.StatusCode, want)
		}
	}

	h2c := new(http.Protocols)
	h2c.SetUnencryptedHTTP2(true)
	httpc := &http.Client{Transport: &http.Transport{Protocols: h2c}}
	gateway, _ := authn.NewServiceSigner("gateway", gatewaySeed)
	rpc := orderv1connect.NewOrderServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(gateway.To("order")))
	bare := orderv1connect.NewOrderServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC())
	create := func(key string, price int64, userToken string) *connect.Request[orderv1.CreateOrderRequest] {
		req := connect.NewRequest(&orderv1.CreateOrderRequest{IdempotencyKey: key, AddressId: addressID, PaymentMethod: orderv1.PaymentMethod_PAYMENT_METHOD_VNPAY, Locale: "vi",
			Lines: []*orderv1.LineInput{{SkuId: skuA, Qty: 2, ExpectedUnitPriceVnd: price}}})
		req.Header().Set(authn.UserTokenHeader, userToken)
		return req
	}
	const key = "0192f5a0-0000-7000-8000-00000000c0de"

	// notification acts for no shopper: it asks with its service token alone (B8.2). Nobody else may.
	notifier, _ := authn.NewServiceSigner("notification", notificationSeed)
	notice := func(s *authn.ServiceSigner) error {
		c := orderv1connect.NewOrderNoticeServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(s.To("order")))
		_, err := c.GetOrderNotice(ctx, connect.NewRequest(&orderv1.GetOrderNoticeRequest{OrderId: "0192f5a0-0000-7000-8000-0000000000aa"}))
		return err
	}
	if err := notice(notifier); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("GetOrderNotice from notification without a user token: %v, want NotFound (the order does not exist)", err)
	}
	if err := notice(gateway); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("GetOrderNotice from the gateway: %v, want PermissionDenied", err)
	}

	if _, err := bare.CreateOrder(ctx, create(key, 100, token)); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("a call without a service token: %v, want Unauthenticated", err)
	}
	if _, err := rpc.CreateOrder(ctx, create(key, 100, "")); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("a call without a user token: %v, want Unauthenticated", err)
	}
	// The keys are fetched in the background: until they are, the answer is Unavailable.
	var first *orderv1.Order
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		res, err := rpc.CreateOrder(ctx, create(key, 100, token))
		if connect.CodeOf(err) == connect.CodeUnavailable && time.Now().Before(deadline) {
			continue
		}
		if err != nil || res.Msg.GetOrder().GetTotalVnd() != 200 || res.Msg.GetOrder().GetStatus() != "PENDING_PAYMENT" || res.Msg.GetOrder().GetLines()[0].GetProductName() != "Sữa" {
			t.Fatalf("CreateOrder = %v, %v", res, err)
		}
		if res.Msg.GetPaymentRedirectUrl() != "/sandbox/pay/p1" {
			t.Errorf("redirect = %q, want the payment's", res.Msg.GetPaymentRedirectUrl())
		}
		first = res.Msg.GetOrder()
		break
	}
	if id := <-reserved; id != first.GetId() {
		t.Errorf("stock held for %s, order is %s", id, first.GetId())
	}
	if again, err := rpc.CreateOrder(ctx, create(key, 100, token)); err != nil || again.Msg.GetOrder().GetId() != first.GetId() || len(reserved) != 0 {
		t.Errorf("the same request again: %v, %v; want the same order and no second hold", again, err)
	}
	if res, err := rpc.CreateOrder(ctx, create(key, 90, token)); err != nil || res.Msg.GetRefusal() != orderv1.Refusal_REFUSAL_IDEMPOTENCY_KEY_REUSED {
		t.Errorf("the key for another request: %v, %v", res, err)
	}
	if res, err := rpc.CreateOrder(ctx, create("0192f5a0-0000-7000-8000-00000000c0df", 90, token)); err != nil || res.Msg.GetRefusal() != orderv1.Refusal_REFUSAL_PRICE_CHANGED || res.Msg.GetCurrentPriceVnd() != 100 {
		t.Errorf("a stale price: %v, %v", res, err)
	}
	if _, err := rpc.CreateOrder(ctx, create("short", 100, token)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a bad key: %v, want InvalidArgument", err)
	}

	// The staff API: the service token, then an admin token with the ADMIN role; no shopper is involved anywhere.
	staffToken := func(roles ...string) string {
		tok, _, err := adminIssuer.IssueRoles("0192f5a0-0000-7000-8000-0000000ad001", "sid", roles)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	promo := orderv1connect.NewPromotionAdminServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(gateway.To("order")))
	voucher := func(c orderv1connect.PromotionAdminServiceClient, tok string) (*connect.Response[orderv1.CreateVoucherResponse], error) {
		now := time.Now()
		req := connect.NewRequest(&orderv1.CreateVoucherRequest{Id: "0192f5a0-0000-7000-8000-0000000f0001", Code: "E2E-ONE", Kind: "FIXED", Value: 5000, UsageLimit: 100, PerUserLimit: 1, IsPublic: true,
			StartsAt: timestamppb.New(now), EndsAt: timestamppb.New(now.Add(time.Hour))})
		req.Header().Set(authn.StaffTokenHeader, tok)
		return c.CreateVoucher(ctx, req)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) { // the admin keys are fetched in the background
		res, err := voucher(promo, staffToken("ADMIN"))
		if connect.CodeOf(err) == connect.CodeUnavailable && time.Now().Before(deadline) {
			continue
		}
		if err != nil || res.Msg.GetVoucher().GetCode() != "E2E-ONE" {
			t.Fatalf("CreateVoucher as an admin = %v, %v", res, err)
		}
		break
	}
	if _, err := voucher(promo, staffToken("SUPPORT")); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("a staff token without ADMIN: %v, want PermissionDenied", err)
	}
	if _, err := voucher(promo, token); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("a shopper's token as the staff token: %v, want Unauthenticated", err)
	}
	if _, err := voucher(orderv1connect.NewPromotionAdminServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC()), staffToken("ADMIN")); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("no service token: %v, want Unauthenticated", err)
	}
	if _, err := rpc.CreateOrder(ctx, create(key, 100, staffToken("ADMIN"))); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("a staff token as the shopper's: %v, want Unauthenticated", err)
	}
	// A flash sale: catalog accepts one, and refuses another with a reason that reaches the admin over the wire, leaving nothing behind.
	flash := func(id string, price int64) error {
		now := time.Now()
		req := connect.NewRequest(&orderv1.CreateFlashSaleRequest{Id: id, Name: "E2E", StartsAt: timestamppb.New(now), EndsAt: timestamppb.New(now.Add(time.Hour)),
			Items: []*orderv1.FlashSaleItem{{SkuId: skuA, SalePriceVnd: price, Quota: 5, PerUserLimit: 1}}})
		req.Header().Set(authn.StaffTokenHeader, staffToken("ADMIN"))
		_, err := promo.CreateFlashSale(ctx, req)
		return err
	}
	const okSale, badSale = "0192f5a0-0000-7000-8000-0000000f0a01", "0192f5a0-0000-7000-8000-0000000f0a02"
	if err := flash(okSale, 2000); err != nil {
		t.Errorf("CreateFlashSale: %v", err)
	}
	err = flash(badSale, 1001)
	var ce *connect.Error
	if !errors.As(err, &ce) || connect.CodeOf(err) != connect.CodeFailedPrecondition || ce.Meta().Get("Error-Reason") != "SALE_PRICE_NOT_LOWER" {
		t.Errorf("a refused flash sale: %v, want FAILED_PRECONDITION / SALE_PRICE_NOT_LOWER", err)
	}
	getSale := connect.NewRequest(&orderv1.GetFlashSaleRequest{Id: badSale})
	getSale.Header().Set(authn.StaffTokenHeader, staffToken("ADMIN"))
	if _, err := promo.GetFlashSale(ctx, getSale); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("the refused sale is still there: %v", err)
	}
	get := connect.NewRequest(&orderv1.GetVoucherRequest{Code: "e2e-one"})
	get.Header().Set(authn.StaffTokenHeader, staffToken("ADMIN"))
	if res, err := promo.GetVoucher(ctx, get); err != nil || res.Msg.GetVoucher().GetId() == "" {
		t.Errorf("GetVoucher by code: %v, %v", res, err)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve returned %v after cancel", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not stop")
	}
}
