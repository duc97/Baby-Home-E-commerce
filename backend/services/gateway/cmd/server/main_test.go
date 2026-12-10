package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/trusted"
)

// stub is a catalog that answers every product lookup with one product after delay.
type stub struct {
	catalogv1connect.UnimplementedCatalogServiceHandler
	delay time.Duration

	mu           sync.Mutex
	calls        int
	batches      int // GetProducts calls
	gotRequestID string
}

func (s *stub) GetProductBySlug(ctx context.Context, r *connect.Request[catalogv1.GetProductBySlugRequest]) (*connect.Response[catalogv1.GetProductBySlugResponse], error) {
	s.mu.Lock()
	s.calls++
	s.gotRequestID = r.Header().Get(logging.RequestIDHeader)
	s.mu.Unlock()
	select {
	case <-time.After(s.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return connect.NewResponse(&catalogv1.GetProductBySlugResponse{Product: &catalogv1.Product{
		Id: "p1", Locale: catalogv1.Locale_LOCALE_EN, Name: "Formula", Slug: "formula", CategoryId: "c1",
	}}), nil
}

// ListProducts answers a page of two rows, GetProducts their details.
func (s *stub) ListProducts(context.Context, *connect.Request[catalogv1.ListProductsRequest]) (*connect.Response[catalogv1.ListProductsResponse], error) {
	return connect.NewResponse(&catalogv1.ListProductsResponse{Products: []*catalogv1.Product{{Id: "p1"}, {Id: "p2"}}}), nil
}

func (s *stub) GetProducts(_ context.Context, r *connect.Request[catalogv1.GetProductsRequest]) (*connect.Response[catalogv1.GetProductsResponse], error) {
	s.mu.Lock()
	s.batches++
	s.mu.Unlock()
	out := make([]*catalogv1.Product, len(r.Msg.GetIds()))
	for i, id := range r.Msg.GetIds() {
		out[i] = &catalogv1.Product{Id: id, Skus: []*catalogv1.Sku{{Id: "s-" + id, SkuCode: "SKU-" + id}}}
	}
	return connect.NewResponse(&catalogv1.GetProductsResponse{Products: out}), nil
}

// GetPrices prices every SKU asked for at 1000, which the Sku.price resolver of a registered document needs.
func (s *stub) GetPrices(_ context.Context, r *connect.Request[catalogv1.GetPricesRequest]) (*connect.Response[catalogv1.GetPricesResponse], error) {
	out := make([]*catalogv1.SkuPrice, len(r.Msg.GetSkuIds()))
	for i, id := range r.Msg.GetSkuIds() {
		out[i] = &catalogv1.SkuPrice{SkuId: id, PriceVnd: 1000, RegularPriceVnd: 1000}
	}
	return connect.NewResponse(&catalogv1.GetPricesResponse{Prices: out}), nil
}

func (s *stub) SearchProducts(context.Context, *connect.Request[catalogv1.SearchProductsRequest]) (*connect.Response[catalogv1.SearchProductsResponse], error) {
	return connect.NewResponse(&catalogv1.SearchProductsResponse{Products: []*catalogv1.Product{{Id: "p1"}}}), nil
}

// Both category RPCs answer the one category every product belongs to.
func (s *stub) GetProductImages(context.Context, *connect.Request[catalogv1.GetProductImagesRequest]) (*connect.Response[catalogv1.GetProductImagesResponse], error) {
	return connect.NewResponse(&catalogv1.GetProductImagesResponse{}), nil
}

func (s *stub) GetRatingSummary(context.Context, *connect.Request[catalogv1.GetRatingSummaryRequest]) (*connect.Response[catalogv1.GetRatingSummaryResponse], error) {
	return connect.NewResponse(&catalogv1.GetRatingSummaryResponse{RatingSum: 14, RatingCount: 3}), nil
}

func (s *stub) ListCategories(context.Context, *connect.Request[catalogv1.ListCategoriesRequest]) (*connect.Response[catalogv1.ListCategoriesResponse], error) {
	return connect.NewResponse(&catalogv1.ListCategoriesResponse{Categories: []*catalogv1.Category{{Id: "c1", Name: "Milk", Slug: "milk"}}}), nil
}

func (s *stub) GetCategories(context.Context, *connect.Request[catalogv1.GetCategoriesRequest]) (*connect.Response[catalogv1.GetCategoriesResponse], error) {
	return connect.NewResponse(&catalogv1.GetCategoriesResponse{Categories: []*catalogv1.Category{{Id: "c1", Name: "Milk", Slug: "milk"}}}), nil
}

func (s *stub) seen() (int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls, s.gotRequestID
}

// serveStub serves s over gRPC on cleartext HTTP/2, as catalog does, and returns its URL.
func serveStub(t *testing.T, s *stub) *httptest.Server { return serveCatalog(t, s, &adminStub{}) }

var addrCount atomic.Uint32

// freeAddr returns a loopback address nobody listens on, and one no other call in this test binary has
// handed out: each call takes its own loopback IP (127.1.0.1, 127.1.0.2, ...; all of 127/8 is loopback on
// Linux), so a port freed by an earlier probe or taken by a client connection's ephemeral port cannot clash.
func freeAddr(t *testing.T) string {
	t.Helper()
	n := addrCount.Add(1)
	ln, err := net.Listen("tcp", fmt.Sprintf("127.%d.%d.%d:0", 1+n>>16&0x7f, n>>8&0xff, n&0xff))
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

var csrfKey = strings.Repeat("0c", 32)

// serviceKeySeed is the gateway's own key in every test; the stubs trust its public half.
const serviceKeySeed = "0101010101010101010101010101010101010101010101010101010101010101"

// gatewayOnly is the service-token check a real callee has, allowing the gateway on every procedure:
// a gateway call that carried no valid token for self would fail the test that made it.
func gatewayOnly(t *testing.T, self string, svc protoreflect.ServiceDescriptor) connect.Interceptor {
	t.Helper()
	pub, err := authn.PublicKeyHex(serviceKeySeed)
	if err != nil {
		t.Fatal(err)
	}
	allow := authn.Allow{}
	for _, p := range authn.Procedures(svc) {
		allow[p] = []string{"gateway"}
	}
	ic, err := authn.NewServiceVerifier(self, "gateway:"+pub, allow, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return ic
}

func secretOf(t *testing.T, v string) config.Secret {
	t.Helper()
	var s config.Secret
	if err := s.UnmarshalText([]byte(v)); err != nil {
		t.Fatal(err)
	}
	return s
}

const edgeSecret = "0123456789abcdef0123456789abcdef"

// startGateway wires the gateway exactly as main does, against catalogURL, and returns its URL.
// Its cache is down (the rate limit lets everything through) unless cacheURL says otherwise.
func startGateway(t *testing.T, env, catalogURL string, timeout time.Duration, cacheURL ...config.SecretFile) string {
	t.Helper()
	return startGatewayWith(t, func(*Config) {}, env, catalogURL, timeout, cacheURL...)
}

// startGatewayWith is startGateway after tweak has changed the Config (the user service's URL, say).
func startGatewayWith(t *testing.T, tweak func(*Config), env, catalogURL string, timeout time.Duration, cacheURL ...config.SecretFile) string {
	t.Helper()
	return startGatewayLogging(t, io.Discard, tweak, env, catalogURL, timeout, cacheURL...)
}

// startGatewayLogging is startGatewayWith with the gateway's JSON log lines going to logs.
func startGatewayLogging(t *testing.T, logs io.Writer, tweak func(*Config), env, catalogURL string, timeout time.Duration, cacheURL ...config.SecretFile) string {
	t.Helper()
	cfg := Config{
		ServiceKey: secretOf(t, serviceKeySeed), CSRFKeys: secretOf(t, csrfKey), UserJWKSURL: "http://" + freeAddr(t) + "/jwks", UserAdminJWKSURL: "http://" + freeAddr(t) + "/admin-jwks", // nobody serves keys unless a test says so
		Env: env, HTTPAddr: freeAddr(t), StaffAPIAddr: freeAddr(t), AdminAddr: freeAddr(t), CatalogURL: catalogURL,
		UserURL: "http://" + freeAddr(t), UserTimeout: 2 * time.Second, UserMaxInFlight: 10, // nobody listens there
		CartURL: "http://" + freeAddr(t), CartTimeout: 2 * time.Second, CartMaxInFlight: 10,
		CatalogTimeout: timeout, CatalogAdminTimeout: 2 * time.Second, CatalogMaxInFlight: 100, ShutdownTimeout: 5 * time.Second,
		CacheURL: cachetest.File(t, "redis://"+freeAddr(t)), EdgeSecret: cachetest.File(t, edgeSecret),
		// Nobody listens there: the gateway must start and answer with every flag at its default.
		UnleashURL: "http://" + freeAddr(t) + "/api", UnleashToken: cachetest.File(t, "default:development.test"),
	}
	if len(cacheURL) > 0 {
		cfg.CacheURL = cacheURL[0]
	}
	tweak(&cfg)
	var level slog.LevelVar
	logger, err := logging.New(logs, logging.Config{Service: serviceName, Env: "dev", Format: logging.FormatJSON})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, logger, &level, cfg) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("serve returned %v after a clean shutdown", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("serve did not stop")
		}
	})
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if resp, err := http.Get("http://" + cfg.AdminAddr + "/readyz"); err == nil { // #nosec G107 -- test URL
			_ = resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("gateway never became ready")
		}
	}
	return "http://" + cfg.HTTPAddr
}

type reply struct {
	Data   map[string]json.RawMessage `json:"data"`
	Errors []struct {
		Extensions map[string]any `json:"extensions"`
	} `json:"errors"`
}

func post(t *testing.T, base, query, requestID string) (*http.Response, reply) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"query": query})
	req, err := http.NewRequest(http.MethodPost, base+"/api/graphql", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if requestID != "" {
		req.Header.Set(logging.RequestIDHeader, requestID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var r reply
	_ = json.Unmarshal(raw, &r) // a refused request has no GraphQL body: the status says it
	return resp, r
}

const productQuery = `{ product(slug: "formula", locale: EN) { name } }`

func TestAProductQueryReachesCatalogAndKeepsTheRequestID(t *testing.T) {
	s := &stub{}
	base := startGateway(t, "dev", serveStub(t, s).URL, time.Second)

	resp, r := post(t, base, productQuery, "req-42")

	if !strings.Contains(string(r.Data["product"]), `"name":"Formula"`) || len(r.Errors) != 0 {
		t.Errorf("reply = %+v", r)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := resp.Header.Get(logging.RequestIDHeader); got != "req-42" {
		t.Errorf("response X-Request-Id = %q", got)
	}
	if _, id := s.seen(); id != "req-42" {
		t.Errorf("catalog saw request id %q, want req-42", id)
	}
}

func TestSearchWorksWhileTheFlagServerIsDown(t *testing.T) {
	base := startGateway(t, "dev", serveStub(t, &stub{}).URL, time.Second)

	resp, r := post(t, base, `{ search(locale: EN, query: "formula") { nodes { id } } }`, "")

	if resp.StatusCode != http.StatusOK || len(r.Errors) != 0 || string(r.Data["search"]) != `{"nodes":[{"id":"p1"}]}` {
		t.Errorf("status %d, errors %v, search %s", resp.StatusCode, r.Errors, r.Data["search"])
	}
}

func TestListRowsShareOneBatchCall(t *testing.T) {
	s := &stub{}
	base := startGateway(t, "dev", serveStub(t, s).URL, time.Second)

	_, r := post(t, base, `{ products(locale: VI) { nodes { skus { code } } } }`, "")

	if len(r.Errors) != 0 || !strings.Contains(string(r.Data["products"]), `"code":"SKU-p2"`) || s.batches != 1 {
		t.Errorf("reply %+v, GetProducts calls %d; want one for both rows", r, s.batches)
	}
}

func TestOnlyJSONPostsAreAccepted(t *testing.T) {
	s := &stub{}
	base := startGateway(t, "dev", serveStub(t, s).URL, time.Second)

	get, err := http.Get(base + "/api/graphql?query=%7Bproduct%7Bname%7D%7D") // #nosec G107 -- test URL
	if err != nil {
		t.Fatal(err)
	}
	_ = get.Body.Close()
	form, err := http.Post(base+"/api/graphql", "application/x-www-form-urlencoded", strings.NewReader("query="+productQuery)) // #nosec G107 -- test URL
	if err != nil {
		t.Fatal(err)
	}
	_ = form.Body.Close()

	if get.StatusCode != http.StatusMethodNotAllowed || form.StatusCode < 400 {
		t.Errorf("GET = %d, form POST = %d: both must be refused", get.StatusCode, form.StatusCode)
	}
	if get.Header.Get("Cache-Control") != "no-store" {
		t.Error("an error response is cacheable")
	}
	if calls, _ := s.seen(); calls != 0 {
		t.Errorf("catalog called %d times for refused requests", calls)
	}
}

func TestIntrospectionIsOffOutsideDev(t *testing.T) {
	catalogURL := serveStub(t, &stub{}).URL
	for env, wantErrors := range map[string]bool{"dev": false, "prod": true} {
		base := startGateway(t, env, catalogURL, time.Second)

		_, r := post(t, base, `{ __schema { queryType { name } } }`, "")

		if got := len(r.Errors) > 0; got != wantErrors {
			t.Errorf("%s: introspection refused = %v, want %v", env, got, wantErrors)
		}
	}
}

func TestAnOversizedBodyNeverReachesCatalog(t *testing.T) {
	s := &stub{}
	base := startGateway(t, "dev", serveStub(t, s).URL, time.Second)

	_, r := post(t, base, productQuery+strings.Repeat(" ", maxBody), "")

	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "BAD_USER_INPUT" {
		t.Errorf("errors = %+v for a body over %d bytes, want BAD_USER_INPUT (a client mistake, not INTERNAL)", r.Errors, maxBody)
	}
	if calls, _ := s.seen(); calls != 0 {
		t.Errorf("catalog called %d times", calls)
	}
}

func TestMalformedJSONIsAClientError(t *testing.T) {
	base := startGateway(t, "dev", serveStub(t, &stub{}).URL, time.Second)

	resp, err := http.Post(base+"/api/graphql", "application/json", strings.NewReader("{not json")) // #nosec G107 -- test URL
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var r reply
	_ = json.NewDecoder(resp.Body).Decode(&r)

	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "BAD_USER_INPUT" {
		t.Errorf("errors = %+v", r.Errors)
	}
}

// The step's "Xong khi": catalog taking 2 s costs the client the timeout, not 2 s.
func TestASlowCatalogIsAStructuredErrorAtTheTimeout(t *testing.T) {
	base := startGateway(t, "dev", serveStub(t, &stub{delay: 2 * time.Second}).URL, 200*time.Millisecond)

	start := time.Now()
	_, r := post(t, base, productQuery, "")

	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "SERVICE_UNAVAILABLE" {
		t.Errorf("errors = %+v", r.Errors)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("answered after %v with a 200ms timeout", elapsed)
	}
}

// The step's "Xong khi": after a few failures the breaker answers at once instead of waiting out the timeout.
func TestADeadCatalogIsAnsweredWithoutWaitingOnceTheBreakerOpens(t *testing.T) {
	s := &stub{delay: time.Minute}
	base := startGateway(t, "dev", serveStub(t, s).URL, 20*time.Millisecond)
	for range 10 {
		post(t, base, productQuery, "")
	}
	calls, _ := s.seen()

	start := time.Now()
	for range 50 {
		_, r := post(t, base, productQuery, "")
		if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "SERVICE_UNAVAILABLE" {
			t.Fatalf("errors = %+v", r.Errors)
		}
	}

	// 50 calls at the 20 ms timeout would take a second.
	if after, _ := s.seen(); after != calls || time.Since(start) > 500*time.Millisecond {
		t.Errorf("catalog saw %d more calls; 50 requests took %v", after-calls, time.Since(start))
	}
}

func TestACatalogThatIsDownIsAStructuredErrorToo(t *testing.T) {
	dead := serveStub(t, &stub{})
	url := dead.URL
	dead.Close()
	base := startGateway(t, "dev", url, time.Second)

	_, r := post(t, base, productQuery, "")

	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "SERVICE_UNAVAILABLE" {
		t.Errorf("errors = %+v", r.Errors)
	}
}

// register makes query the only document the gateway knows and returns its hash.
func register(t *testing.T, query string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(query))
	hash := hex.EncodeToString(sum[:])
	old := documents
	documents, _ = json.Marshal(map[string]string{hash: query})
	t.Cleanup(func() { documents = old })
	return hash
}

// postHash sends a request carrying a hash, and the text if query is not empty.
func postHash(t *testing.T, base, hash, query string) reply {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"query":      query,
		"extensions": map[string]any{"persistedQuery": map[string]any{"version": 1, "sha256Hash": hash}},
	})
	resp, err := http.Post(base+"/api/graphql", "application/json", bytes.NewReader(body)) // #nosec G107 -- test URL
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var r reply
	_ = json.Unmarshal(raw, &r)
	return r
}

func firstCode(r reply) any {
	if len(r.Errors) == 0 {
		return nil
	}
	return r.Errors[0].Extensions["code"]
}

func TestOutsideDevOnlyRegisteredDocumentsRun(t *testing.T) {
	hash := register(t, productQuery)
	s := &stub{}
	base := startGateway(t, "prod", serveStub(t, s).URL, time.Second)

	if r := postHash(t, base, hash, ""); firstCode(r) != nil || !strings.Contains(string(r.Data["product"]), "Formula") {
		t.Errorf("registered document: %+v", r)
	}
	// The text that comes along is ignored: the registered document is what runs.
	if r := postHash(t, base, hash, `{ categories(locale: EN) { id } }`); r.Data["categories"] != nil || r.Data["product"] == nil {
		t.Errorf("hash with other text: %+v", r)
	}
	calls, _ := s.seen()

	for name, r := range map[string]reply{
		"valid but unregistered": func() reply { _, r := post(t, base, `{ product(slug: "x", locale: EN) { id } }`, ""); return r }(),
		"introspection":          func() reply { _, r := post(t, base, `{ __schema { queryType { name } } }`, ""); return r }(),
	} {
		if got := firstCode(r); got != "TRUSTED_DOCUMENT_REQUIRED" {
			t.Errorf("%s: code %v", name, got)
		}
	}
	if got := firstCode(postHash(t, base, strings.Repeat("0", 64), "")); got != "PERSISTED_QUERY_NOT_FOUND" {
		t.Errorf("unknown hash: code %v", got)
	}
	if after, _ := s.seen(); after != calls {
		t.Errorf("catalog called %d more times for refused requests", after-calls)
	}
}

func TestDevRunsAnyQuery(t *testing.T) {
	base := startGateway(t, "dev", serveStub(t, &stub{}).URL, time.Second)

	if _, r := post(t, base, productQuery, ""); firstCode(r) != nil {
		t.Errorf("dev refused a plain query: %+v", r)
	}
}

func TestTheEmbeddedManifestIsValid(t *testing.T) {
	schema := graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{}, Complexity: graph.Complexity()})
	if _, err := trusted.New(documents, schema.Schema(), graph.ValidationRules(), true, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
}

// Every document the storefront registered must run outside dev against what catalog returns:
// a query that validates but fails at runtime would otherwise first show up as a broken page.
func TestEveryRegisteredDocumentRuns(t *testing.T) {
	var manifest map[string]string
	if err := json.Unmarshal(documents, &manifest); err != nil || len(manifest) == 0 {
		t.Fatalf("manifest: %d documents, err %v (run `pnpm generate` in packages/api-client)", len(manifest), err)
	}
	base := startGateway(t, "prod", serveStub(t, &stub{}).URL, time.Second)

documents:
	for hash, text := range manifest {
		if isProfileDocument(text) {
			continue // needs a signed-in shopper and a user service: TestEveryRegisteredProfileDocumentRuns
		}
		if strings.Contains(text, "mutation AddToCart") || strings.Contains(text, "mutation CreateOrder") {
			continue // need a signed-in shopper, the cart and order services and their own variables: the load tests (infra/loadtest) run them
		}
		for _, needsAnotherService := range []string{"CartFields", "Wishlist", "ArticleCard"} {
			if strings.Contains(text, needsAnotherService) {
				continue documents // the cart, wishlist and content services are not stubbed here, and these take their own variables
			}
		}
		// One set of variables fits every document: a variable the operation does not declare is ignored.
		body, _ := json.Marshal(map[string]any{
			"variables":  map[string]any{"locale": "EN", "slug": "formula", "first": 12, "query": "sua"},
			"extensions": map[string]any{"persistedQuery": map[string]any{"version": 1, "sha256Hash": hash}},
		})
		resp, err := http.Post(base+"/api/graphql", "application/json", bytes.NewReader(body)) // #nosec G107 -- test URL
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		var r reply
		_ = json.Unmarshal(raw, &r)
		if len(r.Errors) > 0 || len(r.Data) == 0 {
			t.Errorf("%.60s...: %s", text, raw)
		}
	}
}

// B3.6: a client past its bucket gets 429 before gqlgen runs, so catalog never sees it.
func TestARequestPastItsBucketIsRefusedWithoutReachingCatalog(t *testing.T) {
	hash := register(t, productQuery)
	s := &stub{}
	base := startGateway(t, "prod", serveStub(t, s).URL, time.Second, cachetest.Start(t, cachetest.Servers["redis"]))

	send := func() *http.Response {
		body := `{"extensions":{"persistedQuery":{"version":1,"sha256Hash":"` + hash + `"}}}`
		resp, err := http.Post(base+"/api/graphql", "application/json", strings.NewReader(body)) // #nosec G107 -- test URL
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp
	}
	// Check the response that ended the loop: a further send could land after the bucket
	// refilled one token and pass, which made this test flaky.
	n, resp := 0, send()
	for n < 1000 && resp.StatusCode == http.StatusOK {
		n++
		resp = send()
	}
	calls, _ := s.seen()
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("past the bucket: %d %v", resp.StatusCode, resp.Header)
	}
	if after, _ := s.seen(); n < 50 || n == 1000 || calls != n || after != calls {
		t.Errorf("%d requests went through, catalog saw %d, then %d more", n, calls, after-calls)
	}
}

func TestOutsideDevAnEdgeSecretIsRequired(t *testing.T) {
	for name, secret := range map[string]string{"none": "", "too short": "short"} {
		cfg := Config{Env: "prod", CatalogMaxInFlight: 1, UserMaxInFlight: 1, CartMaxInFlight: 1, CacheURL: cachetest.File(t, "redis://127.0.0.1:1")}
		if secret != "" {
			cfg.EdgeSecret = cachetest.File(t, secret)
		}
		if err := serve(context.Background(), slog.New(slog.DiscardHandler), new(slog.LevelVar), cfg); err == nil || !strings.Contains(err.Error(), "edge secret") && !strings.Contains(err.Error(), "EDGE_SECRET") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestABulkheadOfZeroIsRefusedAtStartup(t *testing.T) {
	for name, cfg := range map[string]Config{"catalog": {CatalogMaxInFlight: 0, UserMaxInFlight: 1, CartMaxInFlight: 1}, "user": {CatalogMaxInFlight: 1, UserMaxInFlight: 0, CartMaxInFlight: 1}, "cart": {CatalogMaxInFlight: 1, UserMaxInFlight: 1, CartMaxInFlight: 0}} {
		err := serve(context.Background(), slog.New(slog.DiscardHandler), new(slog.LevelVar), cfg)
		if err == nil || !strings.Contains(err.Error(), "MAX_IN_FLIGHT") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
