// Command server is the catalog service. main only wires go-common's pieces together;
// it holds no business logic (docs/backend-plan.html §10.1).
//
//	server                     run
//	server -print-env-example  print every CATALOG_* variable (write it to .env.example)
//	server -healthcheck        exit 0 if /readyz answers 200 (Docker HEALTHCHECK: the
//	                           distroless image has no curl)
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/admin"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/consume"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/health"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/server"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/order"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

func main() {
	printEnv := flag.Bool("print-env-example", false, "print every CATALOG_* variable and exit")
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
		logger.Error("catalog stopped", "error", err)
		return 1
	}
	return 0
}

// dbOptions: custom plans only. The listing queries are `narg IS NULL OR ...` and a generic plan of
// them seq-scans 50k products (7-8 ms) where the custom plan picks the right index (B2.10b).
func dbOptions(cfg Config) postgres.Options {
	return postgres.Options{MaxConns: cfg.DBMaxConns, RuntimeParams: map[string]string{"plan_cache_mode": "force_custom_plan"}}
}

func serve(ctx context.Context, logger *slog.Logger, level *slog.LevelVar, cfg Config) error {
	stopMetrics, err := telemetry.Start(ctx, logger, serviceName, logging.Version(), cfg.OTLPEndpoint, cfg.TracesEndpoint, 0)
	if err != nil {
		return err
	}
	defer func() { _ = stopMetrics(context.Background()) }()

	// A bad callers file fails before anything is opened: with no interceptor catalog would be open to the network.
	serviceAuth, err := authn.NewServiceVerifier(serviceName, cfg.TrustedCallers.Reveal(), handler.Allow, logging.Component(logger, "authn"))
	if err != nil {
		return fmt.Errorf("CATALOG_TRUSTED_CALLERS_FILE: %w", err)
	}
	signer, err := authn.NewServiceSigner(serviceName, cfg.ServiceKey.Reveal()) // signs the call to order (reviews)
	if err != nil {
		return fmt.Errorf("CATALOG_SERVICE_KEY_FILE: %w", err)
	}
	// Ports first: "address already in use" fails before connecting to anything.
	apiLn, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}
	adminLn, err := net.Listen("tcp", cfg.AdminAddr)
	if err != nil {
		_ = apiLn.Close()
		return err
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL, dbOptions(cfg))
	if err != nil {
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}
	logging.Component(logger, "db").Info("postgres pool ready", "max_conns", cfg.DBMaxConns)
	productCache, err := cache.Open(cfg.CacheURL) // does not connect: reads go to Postgres while the cache is down
	if err != nil {
		pool.Close()
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}

	// Not the cache: catalog stays ready without it (docs/database-design.html §7.1).
	probes := health.New(logger, cfg.ReadyTimeout, postgres.Check(pool))
	// The only place that knows all three layers: repository → service → handler.
	tun, err := dynconfig.New(dynconfig.Options[model.Tunables]{
		Service: serviceName, URL: cfg.ConfigDeviceURL, TokenFile: cfg.ConfigToken, DeviceID: cfg.ConfigDeviceID, Defaults: model.DefaultTunables(), Logger: logger,
		Validate: func(t model.Tunables) error { return t.Validate(int(cfg.DBMaxConns)) },
	})
	if err == nil {
		err = tun.Start(ctx)
	}
	if err != nil {
		pool.Close()
		_ = productCache.Close()
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}
	products := repository.NewCachedProducts(repository.NewProducts(pool), productCache, logging.Component(logger, "cache")).WithTunables(tun.Get)
	catalog := service.NewCatalog(service.Repositories{
		Products:   products,
		Categories: repository.NewCategories(pool),
		Prices:     repository.NewPrices(pool),
		Inventory:  repository.NewInventory(pool),
		Listing:    repository.NewListing(pool, products.Invalidate),
		Flash:      repository.NewFlash(pool, products),
	}, time.Now).WithTunables(tun.Get)
	api := http.NewServeMux()
	api.HandleFunc("GET /v1/ping", handler.Ping)
	// gRPC, gRPC-Web and the Connect protocol, all on the API port.
	rpcPath, rpcHandler := catalogv1connect.NewCatalogServiceHandler(handler.NewCatalogServer(catalog, logger), connect.WithInterceptors(serviceAuth))
	api.Handle(rpcPath, rpcHandler)

	// In-process jobs; the cleanup (which runs before the pool closes) stops them and waits.
	jobsCtx, stopJobs := context.WithCancel(ctx)
	jobsDone := make(chan struct{})
	js, closeNATS, err := natsjs.Connect(cfg.NATSURL, serviceName, logging.Component(logger, "nats"))
	if err != nil {
		stopJobs()
		pool.Close()
		_ = productCache.Close()
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}
	relay := &outbox.Relay{Pool: pool, JS: js, Streams: []string{"CATALOG"}, Logger: logging.Component(logger, "outbox")}
	relayDone := make(chan struct{})
	go func() { defer close(relayDone); relay.Run(jobsCtx) }()
	// What catalog listens to: a sold-out or ended flash sale ends its schedule; a cancelled order's stock goes back.
	var events sync.WaitGroup
	events.Go(func() {
		consume.Run(jobsCtx, js, pool, consume.Spec{
			Stream: "ORDERS", Durable: serviceName + "-flash-sale-ended", Subjects: []string{"order.flash_sale_ended"},
			Handler: handler.FlashSaleEnded(catalog),
		}, logging.Component(logger, "events"))
	})
	events.Go(func() {
		consume.Run(jobsCtx, js, pool, consume.Spec{
			Stream: "ORDERS", Durable: serviceName + "-order-cancelled", Subjects: []string{"order.cancelled"},
			Handler: handler.OrderCancelled(catalog),
		}, logging.Component(logger, "events"))
	})
	events.Go(func() {
		consume.Run(jobsCtx, js, pool, consume.Spec{
			Stream: "ORDERS", Durable: serviceName + "-order-returned", Subjects: []string{"order.returned"},
			Handler: handler.OrderReturned(catalog),
		}, logging.Component(logger, "events"))
	})
	go func() {
		defer close(jobsDone)
		catalog.RunInventoryJobs(jobsCtx, logging.Component(logger, "inventory"), service.DefaultSweepGrace)
	}()
	// Reviews (B7.5): the service token first (who may call), then the shopper's forwarded token (for whom).
	shoppers := authn.NewVerifier(jobsCtx, authn.VerifierConfig{URL: cfg.UserJWKSURL, Logger: logging.Component(logger, "jwks")})
	reviews := repository.NewReviews(pool)
	reviewServer := handler.NewReviewServer(service.NewReviews(reviews, order.New(server.H2CClient(), cfg.OrderURL, cfg.OrderTimeout, connect.WithInterceptors(signer.To("order")))), logger)
	reviewPath, reviewHandler := catalogv1connect.NewReviewServiceHandler(reviewServer, connect.WithInterceptors(serviceAuth, authn.ForwardedUser(shoppers)))
	api.Handle(reviewPath, reviewHandler)
	readPath, readHandler := catalogv1connect.NewReviewReadServiceHandler(reviewServer, connect.WithInterceptors(serviceAuth)) // any visitor: no shopper token
	api.Handle(readPath, readHandler)
	events.Go(func() {
		consume.Run(jobsCtx, js, pool, consume.Spec{
			Stream: "USERS", Durable: serviceName + "-user-deleted", Subjects: []string{"user.deleted"},
			Handler: consume.UserDeleted(reviews.DeleteUserData, time.Now),
		}, logging.Component(logger, "events"))
	})
	// The staff writes (B4.7a): the service token (gateway only), then the admin's own token, checked here against user's admin keys.
	adminVerifier := authn.NewVerifier(jobsCtx, authn.VerifierConfig{URL: cfg.UserAdminJWKSURL, Audience: authn.AdminAudience, Logger: logging.Component(logger, "adminjwks")})
	adminRepo := repository.NewAdmin(pool, products)
	events.Go(func() {
		consume.Run(jobsCtx, js, pool, consume.Spec{
			Stream: "USERS", Durable: serviceName + "-role-revoked", Subjects: []string{"user.role_revoked"},
			Handler: consume.RoleRevoked(adminRepo.VoidPendingBy, time.Now),
		}, logging.Component(logger, "events"))
	})
	adminPath, adminHandler := catalogv1connect.NewCatalogAdminServiceHandler(
		handler.NewAdminServer(service.NewAdmin(adminRepo, tun.Get), logger), connect.WithInterceptors(serviceAuth, authn.RequireRole(adminVerifier, "ADMIN")))
	api.Handle(adminPath, adminHandler)
	moderationPath, moderationHandler := catalogv1connect.NewReviewAdminServiceHandler(reviewServer, connect.WithInterceptors(serviceAuth, authn.RequireRole(adminVerifier, "ADMIN")))
	api.Handle(moderationPath, moderationHandler)

	return server.Run(ctx, logger, server.Options{
		ShutdownTimeout: cfg.ShutdownTimeout,
		DrainDelay:      cfg.DrainDelay,
		OnShutdownStart: probes.SetDraining,
		Cleanups: []func(context.Context) error{
			func(context.Context) error { pool.Close(); return productCache.Close() },
			func(context.Context) error { closeNATS(); return nil },
			func(context.Context) error { stopJobs(); <-jobsDone; <-relayDone; events.Wait(); return nil }, // reverse order: jobs stop first
		},
	},
		server.HTTP{Name: "api", Server: server.NewHTTPServer(telemetry.HTTP(serviceName, false, logging.Middleware(logger)(api)), logger), Listener: apiLn},
		server.HTTP{Name: "admin", Server: server.NewHTTPServer(admin.Handler(probes, level, logger), logger), Listener: adminLn},
	)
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
