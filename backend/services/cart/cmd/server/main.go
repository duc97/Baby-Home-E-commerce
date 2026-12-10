// Command server is the cart service: server-side carts and wishlists. main only wires
// go-common's pieces together; it holds no business logic (docs/backend-plan.html §10.1).
//
//	server                     run
//	server -print-env-example  print every CART_* variable (write it to .env.example)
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
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/consume"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/health"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/server"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1/cartv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/catalog"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/service"
)

func main() {
	printEnv := flag.Bool("print-env-example", false, "print every CART_* variable and exit")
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
		logger.Error("cart stopped", "error", err)
		return 1
	}
	return 0
}

func serve(ctx context.Context, logger *slog.Logger, level *slog.LevelVar, cfg Config) error {
	stopMetrics, err := telemetry.Start(ctx, logger, serviceName, logging.Version(), cfg.OTLPEndpoint, cfg.TracesEndpoint, 0)
	if err != nil {
		return err
	}
	defer func() { _ = stopMetrics(context.Background()) }()

	// Everything that can be wrong in the configuration fails before a port or a connection opens.
	serviceAuth, err := authn.NewServiceVerifier(serviceName, cfg.TrustedCallers.Reveal(), handler.Allow, logging.Component(logger, "authn"))
	if err != nil {
		return fmt.Errorf("CART_TRUSTED_CALLERS_FILE: %w", err)
	}
	signer, err := authn.NewServiceSigner(serviceName, cfg.ServiceKey.Reveal())
	if err != nil {
		return fmt.Errorf("CART_SERVICE_KEY_FILE: %w", err)
	}
	apiLn, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}
	adminLn, err := net.Listen("tcp", cfg.AdminAddr)
	if err != nil {
		_ = apiLn.Close()
		return err
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL, postgres.Options{MaxConns: cfg.DBMaxConns})
	if err != nil {
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}
	probes := health.New(logger, cfg.ReadyTimeout, postgres.Check(pool))
	api := http.NewServeMux()
	keysCtx, stopKeys := context.WithCancel(ctx)
	shoppers := authn.NewVerifier(keysCtx, authn.VerifierConfig{URL: cfg.UserJWKSURL, Logger: logging.Component(logger, "jwks")})
	store := repository.NewCart(pool)
	carts := service.New(store,
		catalog.New(server.H2CClient(), cfg.CatalogURL, cfg.CatalogTimeout, connect.WithInterceptors(signer.To("catalog"))))
	// The service token first (who may call), then the shopper's forwarded token (for whom).
	rpcPath, rpcHandler := cartv1connect.NewCartServiceHandler(handler.NewServer(carts, logger),
		connect.WithInterceptors(serviceAuth, authn.ForwardedUser(shoppers)))
	api.Handle(rpcPath, rpcHandler)

	// user.deleted: a deleted account's data goes (B6.3); the outbox relay sends cart.wishlist_changed (B8.6). NATS being down only delays both.
	js, closeNATS, err := natsjs.Connect(cfg.NATSURL, serviceName, logging.Component(logger, "nats"))
	if err != nil {
		stopKeys()
		pool.Close()
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}
	eventsCtx, stopEvents := context.WithCancel(ctx)
	var events sync.WaitGroup
	events.Add(2)
	go func() { // cart.wishlist_changed: the outbox rows AddWishlist/RemoveWishlist wrote (B8.6)
		defer events.Done()
		(&outbox.Relay{Pool: pool, JS: js, Streams: []string{"CARTS"}, Logger: logging.Component(logger, "outbox")}).Run(eventsCtx)
	}()
	go func() {
		defer events.Done()
		consume.Run(eventsCtx, js, pool, consume.Spec{
			Stream: "USERS", Durable: serviceName + "-user-deleted", Subjects: []string{"user.deleted"},
			Handler: consume.UserDeleted(store.DeleteUserData, time.Now),
		}, logging.Component(logger, "events"))
	}()

	return server.Run(ctx, logger, server.Options{
		ShutdownTimeout: cfg.ShutdownTimeout,
		DrainDelay:      cfg.DrainDelay,
		OnShutdownStart: probes.SetDraining,
		Cleanups: []func(context.Context) error{
			func(context.Context) error { stopKeys(); pool.Close(); return nil },
			func(context.Context) error { closeNATS(); return nil },
			func(context.Context) error { stopEvents(); events.Wait(); return nil }, // reverse order: the consumer and the relay stop first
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
