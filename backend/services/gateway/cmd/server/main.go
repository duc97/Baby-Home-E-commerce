// Command server is the gateway: the public GraphQL API at /api/graphql, the REST auth endpoints at /api/v1/auth and, on its own port, the staff app's sign-in at /admin/api/v1/auth. main only wires the
// pieces together; it holds no business logic (docs/backend-plan.html §10.1).
//
//	server                     run
//	server -print-env-example  print every GATEWAY_* variable (write it to the example env file)
//	server -healthcheck        exit 0 if /readyz answers 200 (Docker HEALTHCHECK: the
//	                           distroless image has no curl)
package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"connectrpc.com/connect"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/admin"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/flags"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/health"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/server"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1/paymentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/auth"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/cart"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/catalog"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/configsvc"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/content"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/csrf"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/order"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/ratelimit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/resilience"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/staffapi"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/trusted"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/webhook"
)

// documents is the registry of GraphQL documents the storefront and the apps may run, written by
// `pnpm generate` in packages/api-client from their queries (docs/backend-steps.html B3.4). It is
// rebuilt from the current queries, so a query deleted from the storefront leaves it: once a
// released mobile client sends old documents, keep them here (not automated yet).
//
//go:embed documents.json
var documents []byte

// maxBody bounds a request before it is parsed: a real query is a few KiB.
const maxBody = 64 << 10

func main() {
	printEnv := flag.Bool("print-env-example", false, "print every GATEWAY_* variable and exit")
	healthcheck := flag.Bool("healthcheck", false, "exit 0 if this instance's /readyz answers 200")
	flag.Parse()

	switch {
	case *printEnv:
		os.Exit(printEnvExample())
	case *healthcheck:
		os.Exit(probe())
	default:
		os.Exit(run())
	}
}

func run() int {
	cfg, err := config.Load[Config](serviceName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err) // no logger yet: its settings come from this config
		return 1
	}
	var level slog.LevelVar
	level.Set(cfg.LogLevel)
	logger, err := logging.New(os.Stdout, logging.Config{Service: serviceName, Env: cfg.Env, Level: &level, Format: cfg.LogFormat})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx := context.Background()
	logging.Startup(ctx, logger, cfg)
	if err := serve(ctx, logger, &level, cfg); err != nil {
		logger.Error("gateway stopped", "error", err)
		return 1
	}
	return 0
}

func serve(ctx context.Context, logger *slog.Logger, level *slog.LevelVar, cfg Config) error {
	stopMetrics, err := telemetry.Start(ctx, logger, serviceName, logging.Version(), cfg.OTLPEndpoint, cfg.TracesEndpoint, cfg.TraceRatio)
	if err != nil {
		return err
	}
	defer func() { _ = stopMetrics(context.Background()) }()

	if cfg.CatalogMaxInFlight < 1 || cfg.UserMaxInFlight < 1 || cfg.CartMaxInFlight < 1 { // the bulkhead would refuse every call
		return fmt.Errorf("GATEWAY_CATALOG_MAX_IN_FLIGHT, GATEWAY_USER_MAX_IN_FLIGHT and GATEWAY_CART_MAX_IN_FLIGHT must be at least 1, got %d, %d and %d", cfg.CatalogMaxInFlight, cfg.UserMaxInFlight, cfg.CartMaxInFlight)
	}
	secrets, err := edgeSecrets(cfg)
	if err != nil {
		return err
	}
	signer, err := authn.NewServiceSigner(serviceName, cfg.ServiceKey.Reveal())
	if err != nil {
		return fmt.Errorf("GATEWAY_SERVICE_KEY_FILE: %w", err)
	}
	csrfKeys, err := csrf.ParseKeys(cfg.CSRFKeys.Reveal())
	if err != nil {
		return fmt.Errorf("GATEWAY_CSRF_KEYS_FILE: %w", err)
	}
	counters, err := cache.Open(cfg.CacheURL) // does not connect: the limiter lets requests through while the cache is down
	if err != nil {
		return err
	}
	defer func() { _ = counters.Close() }()
	flagClient, err := flags.Open(cfg.UnleashURL, cfg.UnleashToken, serviceName, logger) // does not connect either: flags answer their default until it does
	if err != nil {
		return err
	}
	defer func() { _ = flagClient.Close() }()
	// Ports first: "address already in use" fails before anything else starts.
	apiLn, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}
	staffLn, err := net.Listen("tcp", cfg.StaffAPIAddr)
	if err != nil {
		_ = apiLn.Close()
		return err
	}
	adminLn, err := net.Listen("tcp", cfg.AdminAddr)
	if err != nil {
		_ = apiLn.Close()
		_ = staffLn.Close()
		return err
	}

	// No readiness check on catalog, on purpose: if it were down, every gateway instance would
	// leave the load balancer and clients would get connection errors instead of the structured
	// SERVICE_UNAVAILABLE, and the parts that do not need catalog would go down with it.
	probes := health.New(logger, time.Second)

	tun, err := newTunables(ctx, logger, cfg)
	if err != nil {
		return err
	}
	cat := catalog.New(catalog.HTTPClient(), cfg.CatalogURL, cfg.CatalogTimeout, catalog.Resilience{MaxInFlight: cfg.CatalogMaxInFlight, Logger: logger},
		connect.WithInterceptors(signer.To("catalog"), catalog.ForwardShopperToken())).WithTunables(func() resilience.Upstream { return tun.Get().Upstreams.Catalog })
	usr := user.New(catalog.HTTPClient(), cfg.UserURL, cfg.UserTimeout, user.Resilience{MaxInFlight: cfg.UserMaxInFlight, Logger: logger},
		connect.WithInterceptors(signer.To("user"))).WithTunables(func() resilience.Upstream { return tun.Get().Upstreams.User })
	crt := cart.New(catalog.HTTPClient(), cfg.CartURL, cfg.CartTimeout, cart.Resilience{MaxInFlight: cfg.CartMaxInFlight, Logger: logger},
		connect.WithInterceptors(signer.To("cart"))).WithTunables(func() resilience.Upstream { return tun.Get().Upstreams.Cart })
	ord := order.New(catalog.HTTPClient(), cfg.OrderURL, cfg.OrderTimeout, order.Resilience{MaxInFlight: cfg.OrderMaxInFlight, Logger: logger},
		connect.WithInterceptors(signer.To("order"))).WithTunables(func() resilience.Upstream { return tun.Get().Upstreams.Order })
	// Its own breaker: a dead content service must not shed the product pages.
	cnt := content.New(catalog.HTTPClient(), cfg.ContentURL, cfg.ContentTimeout, content.Resilience{MaxInFlight: cfg.ContentMaxInFlight, Logger: logger},
		connect.WithInterceptors(signer.To("content"))).WithTunables(func() resilience.Upstream { return tun.Get().Upstreams.Content })
	// Its own client: a flood of anonymous staff logins and the shoppers' breaker must not affect each other.
	staffUsr := user.New(catalog.HTTPClient(), cfg.UserURL, cfg.UserTimeout, user.Resilience{MaxInFlight: 5, Logger: logger},
		connect.WithInterceptors(signer.To("user")))
	// AuthorizeStaff (every admin catalog call) gets its own small client too: the shared staff one also carries anonymous passkey sign-ins.
	authzUsr := user.New(catalog.HTTPClient(), cfg.UserURL, cfg.UserTimeout, user.Resilience{MaxInFlight: 5, Logger: logger},
		connect.WithInterceptors(signer.To("user")))
	// The staff writes get a client of their own too (bulkhead 5): a flood of them and the shoppers' reads must not starve each other.
	staffCat := catalog.New(catalog.HTTPClient(), cfg.CatalogURL, cfg.CatalogAdminTimeout, catalog.Resilience{MaxInFlight: 5, Logger: logger},
		connect.WithInterceptors(signer.To("catalog"), catalog.ForwardStaffToken()))
	staffOrd := order.New(catalog.HTTPClient(), cfg.OrderURL, cfg.OrderAdminTimeout, order.Resilience{MaxInFlight: 5, Logger: logger},
		connect.WithInterceptors(signer.To("order"), order.ForwardStaffToken()))
	staffCnt := content.New(catalog.HTTPClient(), cfg.ContentURL, cfg.ContentAdminTimeout, content.Resilience{MaxInFlight: 5, Logger: logger},
		connect.WithInterceptors(signer.To("content"), content.ForwardStaffToken()))
	schema := graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{MediaBaseURL: cfg.MediaBaseURL, Catalog: cat, Users: usr, Carts: crt, Orders: ord, Reviews: cat, Content: cnt, Flags: flagClient}, Complexity: graph.Complexity()})
	// Only dev may run a query nobody registered; anything else, including a typo in GATEWAY_ENV, may not.
	trustedDocs, err := trusted.New(documents, schema.Schema(), graph.ValidationRules(), cfg.Env != "dev", logger)
	if err != nil {
		_ = apiLn.Close()
		_ = staffLn.Close()
		_ = adminLn.Close()
		return err
	}
	gql := handler.New(schema)
	gql.AddTransport(transport.POST{}) // no GET: a mutation over GET is a CSRF hole (§3.4)
	gql.Use(trustedDocs)
	graph.Limit(gql)
	gql.AroundOperations(graph.Loaders(cat))
	gql.AroundOperations(graph.RequireCSRF())
	gql.SetErrorPresenter(graph.PresentError(logger))
	gql.SetRecoverFunc(graph.Recover)
	if cfg.Env == "dev" {
		gql.Use(extension.Introspection{}) // the schema is not for strangers to read in production
	} else {
		gql.SetDisableSuggestion(true) // "did you mean" would spell out field names to a prober
	}
	api := http.NewServeMux()
	limiter := ratelimit.New(counters, trustedDocs.Fields, secrets, logger).WithTunables(func() ratelimit.Tunables { return tun.Get().RateLimits })
	auth.New(usr, usr, secrets, csrfKeys, logger).Register(api)
	// Loads user's keys in the background, never on the request path: until the first fetch succeeds
	// every token is refused (401) while anonymous requests keep working; a stopped user afterwards changes nothing.
	verifyCtx, stopVerifier := context.WithCancel(ctx)
	defer stopVerifier()
	verifier := authn.NewVerifier(verifyCtx, authn.VerifierConfig{URL: cfg.UserJWKSURL, Logger: logging.Component(logger, "jwks")})
	sessions := session.Middleware(verifier, csrfKeys, logging.Component(logger, "session"))
	api.Handle("POST /api/graphql", http.MaxBytesHandler(ratelimit.Remember(secrets)(limiter.Handler(sessions(gql))), maxBody))
	if cfg.PaymentURL != "" { // no breaker or bulkhead: a callback that is shed is a payment nobody hears of
		webhook.Register(api, paymentv1connect.NewPaymentServiceClient(catalog.HTTPClient(), cfg.PaymentURL, connect.WithGRPC(), connect.WithInterceptors(signer.To("payment"))), cfg.PaymentTimeout, logger)
	}
	api.Handle("GET /api/v1/me/export", sessions(auth.NewExport(usr, limiter, logger)))
	api.Handle("POST /api/v1/csp-report", http.MaxBytesHandler(auth.NewCSPReport(limiter), 16<<10))
	api.Handle("GET /api/v1/me/staff", sessions(auth.NewStaffHint(usr, logger)))
	staff := http.NewServeMux() // never the same mux as api: the staff routes must not exist on the public port
	auth.NewStaff(staffUsr, limiter, logger).Register(staff)
	adminVerifier := authn.NewVerifier(verifyCtx, authn.VerifierConfig{URL: cfg.UserAdminJWKSURL, Audience: authn.AdminAudience, Logger: logging.Component(logger, "adminjwks")})
	staffAdmin := staffapi.NewStaffAdmin(staffUsr, authzUsr, staffCat, logger).WithPromotions(staffOrd, staffUsr).WithOrders(staffOrd).WithContent(staffCnt).WithReadLimits(limiter)
	if cfg.ConfigURL != "" {
		staffAdmin.WithConfig(configsvc.New(catalog.HTTPClient(), cfg.ConfigURL, cfg.ConfigAdminTimeout, 5,
			connect.WithInterceptors(signer.To("config"), configsvc.ForwardStaffToken())))
	}
	staffAdmin.Register(staff, staffapi.RequireStaff(adminVerifier))

	return server.Run(ctx, logger, server.Options{
		ShutdownTimeout: cfg.ShutdownTimeout,
		DrainDelay:      cfg.DrainDelay,
		OnShutdownStart: probes.SetDraining,
	},
		server.HTTP{Name: "api", Server: server.NewHTTPServer(telemetry.HTTP(serviceName, true, logging.Middleware(logger)(noStore(api))), logger), Listener: apiLn},
		// WARNING: "staff-api" is the staff app's API; "admin" below is the ops listener, never routed.
		server.HTTP{Name: "staff-api", Server: server.NewHTTPServer(telemetry.HTTP("gateway-staff", true, logging.Middleware(logger)(noStore(staffapi.StaffWrites(flagClient, staff)))), logger), Listener: staffLn},
		server.HTTP{Name: "admin", Server: server.NewHTTPServer(admin.Handler(probes, level, logger), logger), Listener: adminLn},
	)
}

// noStore keeps every gateway response out of any shared cache: only the storefront's HTML is
// cached, at the CDN (docs/backend-steps.html B3.7).
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func printEnvExample() int {
	out, err := config.Example[Config](serviceName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Print(out)
	return 0
}

// probe is the container healthcheck: GET /readyz on this instance's admin port.
func probe() int {
	cfg, err := config.Load[probeConfig](serviceName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	url, err := readyzURL(cfg.AdminAddr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url) // #nosec G107 -- URL built from our own listen address
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "readyz:", resp.Status)
		return 1
	}
	return 0
}
