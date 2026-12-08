package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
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

// TestServeEndToEnd wires catalog exactly as main does, against a real Postgres.
func TestServeEndToEnd(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	schema, err := filepath.Glob("../../schema/*.sql")
	if err != nil || len(schema) == 0 {
		t.Fatalf("no schema files: %v", err)
	}
	pg, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.WithDatabase("catalog"),
		tcpostgres.WithUsername("catalog_app"), tcpostgres.WithPassword("pw"),
		tcpostgres.WithInitScripts(schema...), tcpostgres.BasicWaitStrategies())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(pg) })
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "database_url")
	if err := os.WriteFile(path, []byte(dsn), 0o600); err != nil {
		t.Fatal(err)
	}
	var dbURL config.SecretFile
	if err := dbURL.UnmarshalText([]byte(path)); err != nil {
		t.Fatal(err)
	}

	// gateway (seed 1) and order (seed 2) are the trusted callers; the test signs with both.
	seeds := map[string]string{"gateway": strings.Repeat("01", 32), "order": strings.Repeat("02", 32)}
	var lines []string
	for name, seed := range seeds {
		pub, err := authn.PublicKeyHex(seed)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, name+":"+pub)
	}
	var trusted config.Secret
	if err := trusted.UnmarshalText([]byte(strings.Join(lines, "\n"))); err != nil {
		t.Fatal(err)
	}
	gateway, _ := authn.NewServiceSigner("gateway", seeds["gateway"])
	order, _ := authn.NewServiceSigner("order", seeds["order"])

	// user's admin keys, not served until the test says so: the admin RPCs must wait for them, nothing else may.
	adminIss, err := authn.NewAdminIssuer(strings.Repeat("07", 32))
	if err != nil {
		t.Fatal(err)
	}
	var keysUp atomic.Bool
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !keysUp.Load() {
			http.Error(w, "not yet", http.StatusServiceUnavailable)
			return
		}
		adminIss.JWKSHandler().ServeHTTP(w, r)
	}))
	defer jwks.Close()

	var serviceKey config.Secret // catalog's own seed: it signs the call to order
	if err := serviceKey.UnmarshalText([]byte(strings.Repeat("03", 32))); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		TrustedCallers: trusted, UserAdminJWKSURL: jwks.URL, ServiceKey: serviceKey, UserJWKSURL: jwks.URL, OrderURL: "http://" + freeAddr(t), OrderTimeout: time.Second,
		Env: "dev", HTTPAddr: freeAddr(t), AdminAddr: freeAddr(t), DatabaseURL: dbURL,
		NATSURL:    "nats://" + freeAddr(t),                   // nothing there: catalog serves, the outbox waits
		CacheURL:   cachetest.File(t, "redis://"+freeAddr(t)), // nothing there: catalog serves without its cache
		DBMaxConns: 2, ReadyTimeout: time.Second, ShutdownTimeout: 5 * time.Second,
	}
	pool, err := postgres.Open(ctx, dbURL, dbOptions(cfg))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var mode string
	if err := pool.QueryRow(ctx, "SHOW plan_cache_mode").Scan(&mode); err != nil || mode != "force_custom_plan" {
		t.Errorf("catalog pool plan_cache_mode = %q, %v; want force_custom_plan", mode, err)
	}

	var level slog.LevelVar
	logger, err := logging.New(io.Discard, logging.Config{Service: serviceName, Env: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- serve(runCtx, logger, &level, cfg) }()

	for url, want := range map[string]int{
		"http://" + cfg.HTTPAddr + "/v1/ping":  http.StatusOK,
		"http://" + cfg.AdminAddr + "/readyz":  http.StatusOK,
		"http://" + cfg.AdminAddr + "/livez":   http.StatusOK,
		"http://" + cfg.HTTPAddr + "/readyz":   http.StatusNotFound, // probes are not on the public port
		"http://" + cfg.AdminAddr + "/v1/ping": http.StatusNotFound, // and the API is not on the admin port
	} {
		resp := waitFor(t, url)
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s = %d, want %d", url, resp.StatusCode, want)
		}
	}

	// Full stack over real gRPC (HTTP/2 without TLS): handler → service → repository → Postgres.
	h2c := new(http.Protocols)
	h2c.SetUnencryptedHTTP2(true)
	httpc := &http.Client{Transport: &http.Transport{Protocols: h2c}}
	rpc := catalogv1connect.NewCatalogServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(gateway.To("catalog")))

	// B4.2: a container with no service token is refused, and so is gateway on order's stock calls.
	bare := catalogv1connect.NewCatalogServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC())
	if _, err := bare.ListCategories(ctx, connect.NewRequest(&catalogv1.ListCategoriesRequest{Locale: catalogv1.Locale_LOCALE_EN})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("a read without a service token: %v, want Unauthenticated", err)
	}
	orderID := "0192f5a0-0000-7000-8000-0000000000aa"
	if _, err := rpc.Release(ctx, connect.NewRequest(&catalogv1.ReleaseRequest{OrderId: orderID})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("Release with gateway's token: %v, want PermissionDenied", err)
	}
	asOrder := catalogv1connect.NewCatalogServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(order.To("catalog")))
	if _, err := asOrder.Release(ctx, connect.NewRequest(&catalogv1.ReleaseRequest{OrderId: orderID})); err != nil {
		t.Errorf("Release with order's token: %v, want it to reach the service and do nothing", err)
	}
	// Reviews: the gateway's alone, and for a signed-in shopper.
	if _, err := catalogv1connect.NewReviewServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(order.To("catalog"))).CreateReview(ctx, connect.NewRequest(&catalogv1.CreateReviewRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("CreateReview with order's token: %v, want PermissionDenied", err)
	}
	if _, err := catalogv1connect.NewReviewServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(gateway.To("catalog"))).CreateReview(ctx, connect.NewRequest(&catalogv1.CreateReviewRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("CreateReview without a shopper's token: %v, want Unauthenticated", err)
	}
	// The storefront reads reviews without a shopper's token, and moderation needs the admin's.
	if _, err := catalogv1connect.NewReviewReadServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(gateway.To("catalog"))).GetProductRatings(ctx, connect.NewRequest(&catalogv1.GetProductRatingsRequest{})); err != nil {
		t.Errorf("GetProductRatings with the gateway's token alone: %v", err)
	}
	if _, err := catalogv1connect.NewReviewReadServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(order.To("catalog"))).GetProductRatings(ctx, connect.NewRequest(&catalogv1.GetProductRatingsRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("GetProductRatings with order's token: %v, want PermissionDenied", err)
	}
	if _, err := catalogv1connect.NewReviewAdminServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(gateway.To("catalog"))).ListPendingReviews(ctx, connect.NewRequest(&catalogv1.ListPendingReviewsRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated && connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("ListPendingReviews without an admin token: %v, want Unauthenticated", err)
	}
	_, err = rpc.GetProduct(ctx, connect.NewRequest(&catalogv1.GetProductRequest{Id: "0192f5a0-0000-7000-8000-0000000000ff", Locale: catalogv1.Locale_LOCALE_VI}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("unknown product over gRPC: %v, want NotFound", err)
	}
	_, err = rpc.GetProduct(ctx, connect.NewRequest(&catalogv1.GetProductRequest{Id: "not-a-uuid", Locale: catalogv1.Locale_LOCALE_VI}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("bad id over gRPC: %v, want InvalidArgument", err)
	}
	if _, err := rpc.ListProducts(ctx, connect.NewRequest(&catalogv1.ListProductsRequest{Locale: catalogv1.Locale_LOCALE_EN})); err != nil {
		t.Errorf("ListProducts over gRPC: %v", err)
	}

	// A product renamed in vi: its old slug still finds it, and the answer carries the new slug.
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, `
		INSERT INTO brands (id, name, slug) VALUES ('0192f5a0-0000-7000-8000-000000000001', 'b', 'b');
		INSERT INTO categories (id, path) VALUES ('0192f5a0-0000-7000-8000-000000000002', ARRAY['0192f5a0-0000-7000-8000-000000000002']::uuid[]);
		INSERT INTO products (id, brand_id, category_id, category_path, status, listing_price)
		  VALUES ('0192f5a0-0000-7000-8000-000000000003', '0192f5a0-0000-7000-8000-000000000001', '0192f5a0-0000-7000-8000-000000000002',
		          ARRAY['0192f5a0-0000-7000-8000-000000000002']::uuid[], 'ACTIVE', 1000);
		INSERT INTO product_translations (product_id, locale, name, slug) VALUES
		  ('0192f5a0-0000-7000-8000-000000000003', 'vi', 'Tên mới', 'ten-moi'),
		  ('0192f5a0-0000-7000-8000-000000000003', 'en', 'New name', 'new-name');
		INSERT INTO product_slug_history (locale, old_slug, product_id) VALUES ('vi', 'ten-cu', '0192f5a0-0000-7000-8000-000000000003');`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ slug, want string }{{"ten-cu", "ten-moi"}, {"ten-moi", "ten-moi"}, {"new-name", "ten-moi"}} {
		resp, err := rpc.GetProductBySlug(ctx, connect.NewRequest(&catalogv1.GetProductBySlugRequest{Slug: tc.slug, Locale: catalogv1.Locale_LOCALE_VI}))
		if err != nil || resp.Msg.GetProduct().GetSlug() != tc.want {
			t.Errorf("GetProductBySlug(%q, vi) = %v, %v; want slug %q", tc.slug, resp, err, tc.want)
		}
	}
	for slug, code := range map[string]connect.Code{"no-such-slug": connect.CodeNotFound, "": connect.CodeInvalidArgument} {
		_, err := rpc.GetProductBySlug(ctx, connect.NewRequest(&catalogv1.GetProductBySlugRequest{Slug: slug, Locale: catalogv1.Locale_LOCALE_VI}))
		if connect.CodeOf(err) != code {
			t.Errorf("GetProductBySlug(%q) over gRPC: %v, want %v", slug, err, code)
		}
	}

	// B4.7a: the staff writes, with the service token (gateway only) and the admin's own token, over the real server.
	adminRPC := func(opts ...connect.Interceptor) catalogv1connect.CatalogAdminServiceClient {
		return catalogv1connect.NewCatalogAdminServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(opts...))
	}
	staff := uuid.NewString()
	adminTok, _, _ := adminIss.IssueRoles(staff, "sid", []string{"ADMIN"})
	supportTok, _, _ := adminIss.IssueRoles(staff, "sid", []string{"SUPPORT"})
	get := func(c catalogv1connect.CatalogAdminServiceClient, tok string) (*catalogv1.AdminProduct, error) {
		r := connect.NewRequest(&catalogv1.GetAdminProductRequest{Id: "0192f5a0-0000-7000-8000-000000000003"})
		if tok != "" {
			r.Header().Set(authn.StaffTokenHeader, tok)
		}
		resp, err := c.GetAdminProduct(ctx, r)
		if err != nil {
			return nil, err
		}
		return resp.Msg.GetProduct(), nil
	}
	asGateway := adminRPC(gateway.To("catalog"))
	if _, err := get(asGateway, adminTok); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("an admin call before the keys are served: %v, want Unavailable", err)
	}
	if _, err := rpc.ListCategories(ctx, connect.NewRequest(&catalogv1.ListCategoriesRequest{Locale: catalogv1.Locale_LOCALE_EN})); err != nil {
		t.Errorf("the public path while the admin keys are missing: %v", err)
	}
	keysUp.Store(true)
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if _, err := get(asGateway, adminTok); connect.CodeOf(err) != connect.CodeUnavailable {
			break
		} else if time.Now().After(deadline) {
			t.Fatal("the admin keys were never fetched")
		}
	}
	if p, err := get(asGateway, adminTok); err != nil || p.GetTranslations()["en"].GetSlug() != "new-name" || p.GetStatus() != "ACTIVE" {
		t.Errorf("GetAdminProduct as an admin: %v, %v", p, err)
	}
	for name, tc := range map[string]struct {
		c    catalogv1connect.CatalogAdminServiceClient
		tok  string
		want connect.Code
	}{
		"no staff token":             {asGateway, "", connect.CodeUnauthenticated},
		"a token without ADMIN":      {asGateway, supportTok, connect.CodePermissionDenied},
		"order, with an admin token": {adminRPC(order.To("catalog")), adminTok, connect.CodePermissionDenied},
		"no service token":           {adminRPC(), adminTok, connect.CodeUnauthenticated},
	} {
		if _, err := get(tc.c, tc.tok); connect.CodeOf(err) != tc.want {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	created, err := asGateway.CreateProduct(ctx, func() *connect.Request[catalogv1.CreateProductRequest] {
		r := connect.NewRequest(&catalogv1.CreateProductRequest{
			Product:      &catalogv1.ProductFields{BrandId: new("0192f5a0-0000-7000-8000-000000000001"), CategoryId: new("0192f5a0-0000-7000-8000-000000000002")},
			Translations: map[string]*catalogv1.TranslationInput{"en": {Name: new("Admin made")}},
			Options:      []*catalogv1.OptionInput{{Names: map[string]string{"en": "Size"}, Values: []*catalogv1.ValueInput{{Labels: map[string]string{"en": "S"}}, {Labels: map[string]string{"en": "L"}}}}},
			SkuDefaults:  &catalogv1.SkuDefaults{PriceVnd: 5000, WeightGrams: 100, SkuCodePrefix: "AM"},
		})
		r.Header().Set(authn.StaffTokenHeader, adminTok)
		return r
	}())
	if err != nil || created.Msg.GetProduct().GetStatus() != "DRAFT" || len(created.Msg.GetProduct().GetSkus()) != 2 || created.Msg.GetProduct().GetTranslations()["en"].GetSlug() != "admin-made" {
		t.Fatalf("CreateProduct over gRPC: %v, %v", created, err)
	}
	var actor string
	if err := conn.QueryRow(ctx, `SELECT actor_user_id::text FROM admin_audit_log WHERE action = 'product.create' AND entity_id = $1`, created.Msg.GetProduct().GetId()).Scan(&actor); err != nil || actor != staff {
		t.Errorf("audit actor %q (%v), want the staff token's account %s", actor, err, staff)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve returned %v after a clean shutdown", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not stop")
	}
}
