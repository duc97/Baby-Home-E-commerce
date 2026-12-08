package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	cartv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1/cartv1connect"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/migrations"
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
	for _, want := range []string{"CART_ENV=\n", "CART_HTTP_ADDR=:8080\n", "CART_ADMIN_ADDR=:9090\n", "CART_DATABASE_URL_FILE=\n", "CART_TRUSTED_CALLERS_FILE=\n", "CART_SERVICE_KEY_FILE=\n", "CART_USER_JWKS_URL=\n", "CART_CATALOG_URL=\n", "CART_CATALOG_TIMEOUT=2s\n"} {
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
	skuA     = "00000000-0000-7000-8000-0000000000a1"
	skuB     = "00000000-0000-7000-8000-0000000000b2"
	productA = "00000000-0000-7000-8000-0000000000e1"
)

// fakeCatalog sells skuA at 100 with 5 in stock; skuB is not for sale.
type fakeCatalog struct {
	catalogv1connect.UnimplementedCatalogServiceHandler
}

func (fakeCatalog) GetPrices(_ context.Context, req *connect.Request[catalogv1.GetPricesRequest]) (*connect.Response[catalogv1.GetPricesResponse], error) {
	var out []*catalogv1.SkuPrice
	for _, id := range req.Msg.GetSkuIds() {
		out = append(out, &catalogv1.SkuPrice{SkuId: id, PriceVnd: 100, IsActive: id == skuA})
	}
	return connect.NewResponse(&catalogv1.GetPricesResponse{Prices: out}), nil
}

func (fakeCatalog) GetProducts(_ context.Context, req *connect.Request[catalogv1.GetProductsRequest]) (*connect.Response[catalogv1.GetProductsResponse], error) {
	var out []*catalogv1.Product
	for _, id := range req.Msg.GetIds() {
		if id == productA {
			out = append(out, &catalogv1.Product{Id: id})
		}
	}
	return connect.NewResponse(&catalogv1.GetProductsResponse{Products: out}), nil
}

func (fakeCatalog) GetAvailability(_ context.Context, req *connect.Request[catalogv1.GetAvailabilityRequest]) (*connect.Response[catalogv1.GetAvailabilityResponse], error) {
	var out []*catalogv1.SkuAvailability
	for _, id := range req.Msg.GetSkuIds() {
		out = append(out, &catalogv1.SkuAvailability{SkuId: id, AvailableQty: 5})
	}
	return connect.NewResponse(&catalogv1.GetAvailabilityResponse{Availability: out}), nil
}

func secret(t *testing.T, text string) config.Secret {
	t.Helper()
	var s config.Secret
	if err := s.UnmarshalText([]byte(text)); err != nil {
		t.Fatal(err)
	}
	return s
}

// TestServeEndToEnd wires cart exactly as main does, against a real Postgres, a real JWKS and a
// catalog that only answers a caller holding cart's service token.
func TestServeEndToEnd(t *testing.T) {
	gatewaySeed, cartSeed, userSeed := strings.Repeat("01", 32), strings.Repeat("02", 32), strings.Repeat("03", 32)
	pub := func(seed string) string {
		k, err := authn.PublicKeyHex(seed)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))

	// catalog: only cart may call the three reads, as in catalog's own allow-list.
	catalogAuth, err := authn.NewServiceVerifier("catalog", "cart:"+pub(cartSeed), authn.Allow{
		catalogv1connect.CatalogServiceGetPricesProcedure:       {"cart"},
		catalogv1connect.CatalogServiceGetAvailabilityProcedure: {"cart"},
		catalogv1connect.CatalogServiceGetProductsProcedure:     {"cart"},
	}, discard)
	if err != nil {
		t.Fatal(err)
	}
	catalogMux := http.NewServeMux()
	catalogMux.Handle(catalogv1connect.NewCatalogServiceHandler(fakeCatalog{}, connect.WithInterceptors(catalogAuth)))
	catalogSrv := httptest.NewUnstartedServer(catalogMux)
	catalogSrv.Config.Protocols = new(http.Protocols) // what cart's client speaks: gRPC over cleartext HTTP/2
	catalogSrv.Config.Protocols.SetHTTP1(true)
	catalogSrv.Config.Protocols.SetUnencryptedHTTP2(true)
	catalogSrv.Start()
	defer catalogSrv.Close()

	issuer, err := authn.NewIssuer(userSeed)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(issuer.JWKSHandler())
	defer jwks.Close()

	cfg := Config{
		Env: "dev", HTTPAddr: freeAddr(t), AdminAddr: freeAddr(t), DBMaxConns: 4,
		ReadyTimeout: time.Second, ShutdownTimeout: 5 * time.Second, DrainDelay: 0,
		DatabaseURL:    pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", serviceName, migrations.FS),
		TrustedCallers: secret(t, "gateway:"+pub(gatewaySeed)), ServiceKey: secret(t, cartSeed),
		NATSURL:     "nats://" + freeAddr(t), // nothing there: the cart serves, the events wait
		UserJWKSURL: jwks.URL, CatalogURL: catalogSrv.URL, CatalogTimeout: 2 * time.Second,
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
		"http://" + cfg.AdminAddr + "/livez":  http.StatusOK,
		"http://" + cfg.HTTPAddr + "/readyz":  http.StatusNotFound, // probes are not on the API port
	} {
		resp := waitFor(t, url)
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s = %d, want %d", url, resp.StatusCode, want)
		}
	}

	// gRPC over HTTP/2 without TLS, as the gateway calls it.
	h2c := new(http.Protocols)
	h2c.SetUnencryptedHTTP2(true)
	httpc := &http.Client{Transport: &http.Transport{Protocols: h2c}}
	gateway, _ := authn.NewServiceSigner("gateway", gatewaySeed)
	rpc := cartv1connect.NewCartServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(gateway.To("cart")))
	bare := cartv1connect.NewCartServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC())
	token, err := issuer.Issue("0192f5a0-0000-7000-9000-000000000001", "sid")
	if err != nil {
		t.Fatal(err)
	}
	withUser := func(req interface{ Header() http.Header }) { req.Header().Set(authn.UserTokenHeader, token) }

	if _, err := bare.GetCart(ctx, connect.NewRequest(&cartv1.GetCartRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("a call without a service token: %v, want Unauthenticated", err)
	}
	if _, err := rpc.GetCart(ctx, connect.NewRequest(&cartv1.GetCartRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("a call without a user token: %v, want Unauthenticated", err)
	}
	// The keys are fetched in the background: until they are, the answer is Unavailable.
	get := func() (*connect.Response[cartv1.GetCartResponse], error) {
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			req := connect.NewRequest(&cartv1.GetCartRequest{})
			withUser(req)
			res, err := rpc.GetCart(ctx, req)
			if connect.CodeOf(err) != connect.CodeUnavailable || time.Now().After(deadline) {
				return res, err
			}
		}
	}
	if res, err := get(); err != nil || len(res.Msg.GetCart().GetLines()) != 0 {
		t.Fatalf("a new shopper's cart: %v, %v; want empty", res, err)
	}

	add := connect.NewRequest(&cartv1.AddItemRequest{SkuId: skuA, Qty: 2, ExpectedUnitPriceVnd: 100})
	withUser(add)
	res, err := rpc.AddItem(ctx, add)
	if err != nil {
		t.Fatal(err)
	}
	if ch := res.Msg.GetChange(); ch.GetRefusal() != cartv1.Refusal_REFUSAL_UNSPECIFIED || len(ch.GetCart().GetLines()) != 1 ||
		ch.GetCart().GetLines()[0].GetQty() != 2 || ch.GetCart().GetLines()[0].GetUnitPriceVnd() != 100 || ch.GetCart().GetLines()[0].GetAvailableQty() != 5 {
		t.Errorf("AddItem = %v", ch)
	}
	for name, tc := range map[string]struct {
		req  *cartv1.SetItemQtyRequest
		want cartv1.Refusal
	}{
		"a stale price": {&cartv1.SetItemQtyRequest{SkuId: skuA, Qty: 1, ExpectedUnitPriceVnd: 90}, cartv1.Refusal_REFUSAL_PRICE_CHANGED},
		"too many":      {&cartv1.SetItemQtyRequest{SkuId: skuA, Qty: 6, ExpectedUnitPriceVnd: 100}, cartv1.Refusal_REFUSAL_OUT_OF_STOCK},
		"not for sale":  {&cartv1.SetItemQtyRequest{SkuId: skuB, Qty: 1, ExpectedUnitPriceVnd: 100}, cartv1.Refusal_REFUSAL_SKU_UNAVAILABLE},
	} {
		req := connect.NewRequest(tc.req)
		withUser(req)
		res, err := rpc.SetItemQty(ctx, req)
		if err != nil || res.Msg.GetChange().GetRefusal() != tc.want || len(res.Msg.GetChange().GetCart().GetLines()) != 1 {
			t.Errorf("%s: %v, %v; want refusal %v and the cart still there", name, res, err, tc.want)
		}
	}
	rm := connect.NewRequest(&cartv1.RemoveItemRequest{SkuId: skuA})
	withUser(rm)
	if res, err := rpc.RemoveItem(ctx, rm); err != nil || len(res.Msg.GetChange().GetCart().GetLines()) != 0 {
		t.Errorf("RemoveItem = %v, %v; want an empty cart", res, err)
	}

	// B5.2 through the real stack: a guest cart merges once, and sending it again adds nothing.
	for i, again := range []bool{false, true} {
		mg := connect.NewRequest(&cartv1.MergeCartRequest{GuestCartId: "0192f5a0-0000-7000-8000-00000000c0de",
			Lines: []*cartv1.GuestLine{{SkuId: skuA, Qty: 2, UnitPriceSeenVnd: 100}, {SkuId: skuB, Qty: 1, UnitPriceSeenVnd: 100}}})
		withUser(mg)
		res, err := rpc.MergeCart(ctx, mg)
		lines := res.Msg.GetCart().GetLines()
		if err != nil || res.Msg.GetAlreadyMerged() != again || len(lines) != 1 || lines[0].GetQty() != 2 {
			t.Errorf("merge %d = %v, %v; want already_merged %v and one line of 2", i, res, err, again)
		}
		if i == 0 && (len(res.Msg.GetNotes()) != 1 || res.Msg.GetNotes()[0].GetOutcome() != cartv1.MergeOutcome_MERGE_OUTCOME_UNAVAILABLE) {
			t.Errorf("notes = %v, want skuB dropped as unavailable", res.Msg.GetNotes())
		}
	}

	// B5.3: a wishlist keeps a product once, and only one catalog has.
	for range 2 {
		wl := connect.NewRequest(&cartv1.AddWishlistRequest{ProductId: productA})
		withUser(wl)
		if _, err := rpc.AddWishlist(ctx, wl); err != nil {
			t.Fatal(err)
		}
	}
	unknown := connect.NewRequest(&cartv1.AddWishlistRequest{ProductId: "00000000-0000-7000-8000-0000000000e2"})
	withUser(unknown)
	if _, err := rpc.AddWishlist(ctx, unknown); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("an unknown product: %v, want NotFound", err)
	}
	list := connect.NewRequest(&cartv1.ListWishlistRequest{})
	withUser(list)
	if res, err := rpc.ListWishlist(ctx, list); err != nil || len(res.Msg.GetProductIds()) != 1 || res.Msg.GetProductIds()[0] != productA {
		t.Errorf("ListWishlist = %v, %v; want the one product", res, err)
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
