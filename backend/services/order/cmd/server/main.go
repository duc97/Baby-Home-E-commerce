// Command server is the order service: orders, checkout and the Idempotency-Key. main only wires
// go-common's pieces together; it holds no business logic (docs/backend-plan.html §10.1).
//
//	server                     run
//	server -print-env-example  print every ORDER_* variable (write it to .env.example)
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
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/health"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/server"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1/orderv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/catalog"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/payment"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/service"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/user"
)

func main() {
	printEnv := flag.Bool("print-env-example", false, "print every ORDER_* variable and exit")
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
		logger.Error("order stopped", "error", err)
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
		return fmt.Errorf("ORDER_TRUSTED_CALLERS_FILE: %w", err)
	}
	signer, err := authn.NewServiceSigner(serviceName, cfg.ServiceKey.Reveal())
	if err != nil {
		return fmt.Errorf("ORDER_SERVICE_KEY_FILE: %w", err)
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
	tun, err := dynconfig.New(dynconfig.Options[model.Tunables]{
		Service: serviceName, URL: cfg.ConfigDeviceURL, TokenFile: cfg.ConfigToken, DeviceID: cfg.ConfigDeviceID, Defaults: model.DefaultTunables(),
		Validate: model.Tunables.Validate, Logger: logger,
	})
	if err == nil {
		err = tun.Start(ctx)
	}
	if err != nil {
		pool.Close()
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}
	api := http.NewServeMux()
	keysCtx, stopKeys := context.WithCancel(ctx)
	shoppers := authn.NewVerifier(keysCtx, authn.VerifierConfig{URL: cfg.UserJWKSURL, Logger: logging.Component(logger, "jwks")})
	store := repository.NewOrder(pool)
	h2c := server.H2CClient()
	catalogClient := catalog.New(h2c, cfg.CatalogURL, cfg.CatalogTimeout, connect.WithInterceptors(signer.To("catalog")))
	orders := service.New(store,
		catalogClient,
		user.New(h2c, cfg.UserURL, cfg.UserTimeout, connect.WithInterceptors(signer.To("user"))),
		payment.New(h2c, cfg.PaymentURL, cfg.PaymentTimeout, connect.WithInterceptors(signer.To("payment"))),
		logging.Component(logger, "service"), tun.Get)
	// The service token first (who may call), then the shopper's forwarded token (for whom).
	srv := handler.NewServer(orders, logger)
	rpcPath, rpcHandler := orderv1connect.NewOrderServiceHandler(srv,
		connect.WithInterceptors(serviceAuth, authn.ForwardedUser(shoppers)))
	api.Handle(rpcPath, rpcHandler)
	// notification acts for no shopper: the service token alone, no ForwardedUser.
	noticePath, noticeHandler := orderv1connect.NewOrderNoticeServiceHandler(srv, connect.WithInterceptors(serviceAuth))
	api.Handle(noticePath, noticeHandler)
	// The staff API: the service token, then the admin's token and role. Never ForwardedUser: no shopper is involved.
	adminKeys := authn.NewVerifier(keysCtx, authn.VerifierConfig{URL: cfg.UserAdminJWKSURL, Audience: authn.AdminAudience, Logger: logging.Component(logger, "adminjwks")})
	staff := connect.WithInterceptors(serviceAuth, authn.RequireRole(adminKeys, "ADMIN"))
	promoAdmin := handler.NewAdminServer(service.NewPromotionAdmin(store, catalogClient, time.Now).WithApproval(service.ApprovalLimits{FixedVND: cfg.ApprovalFixedVND, PercentBP: cfg.ApprovalPercentBP, BudgetVND: cfg.ApprovalBudgetVND, Uses: cfg.ApprovalUses}), srv)
	promoPath, promoHandler := orderv1connect.NewPromotionAdminServiceHandler(promoAdmin, staff)
	api.Handle(promoPath, promoHandler)
	orderAdminPath, orderAdminHandler := orderv1connect.NewOrderAdminServiceHandler(handler.NewOrderAdminServer(orders, promoAdmin), staff)
	api.Handle(orderAdminPath, orderAdminHandler)

	// The order events reach NATS through the outbox relay; a deleted account's data goes on user.deleted and an
	// order is settled by the payment events (B6). NATS being down only delays them.
	js, closeNATS, err := natsjs.Connect(cfg.NATSURL, serviceName, logging.Component(logger, "nats"))
	if err != nil {
		stopKeys()
		pool.Close()
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}
	jobsCtx, stopJobs := context.WithCancel(ctx)
	var jobs sync.WaitGroup
	for _, job := range []func(context.Context){
		orders.RunCleanup,
		orders.RunExpiry,
		orders.RunLoyalty,
		orders.RunCODAging,
		(&outbox.Relay{Pool: pool, JS: js, Streams: []string{"ORDERS"}, Logger: logging.Component(logger, "outbox")}).Run,
		func(ctx context.Context) {
			consume.Run(ctx, js, pool, consume.Spec{
				Stream: "USERS", Durable: serviceName + "-user-deleted", Subjects: []string{"user.deleted"},
				Handler: consume.UserDeleted(store.DeleteUserData, time.Now),
			}, logging.Component(logger, "events"))
		},
		func(ctx context.Context) {
			consume.Run(ctx, js, pool, consume.Spec{
				Stream: "USERS", Durable: serviceName + "-role-revoked", Subjects: []string{"user.role_revoked"},
				Handler: consume.RoleRevoked(store.VoidPendingBy, time.Now),
			}, logging.Component(logger, "events"))
		},
		func(ctx context.Context) {
			consume.Run(ctx, js, pool, consume.Spec{
				Stream: "PAYMENTS", Durable: serviceName + "-payment", Subjects: []string{"payment.succeeded", "payment.failed"},
				Handler: handler.PaymentEvents(orders),
			}, logging.Component(logger, "events"))
		},
	} {
		jobs.Go(func() { job(jobsCtx) })
	}

	return server.Run(ctx, logger, server.Options{
		ShutdownTimeout: cfg.ShutdownTimeout,
		DrainDelay:      cfg.DrainDelay,
		OnShutdownStart: probes.SetDraining,
		Cleanups: []func(context.Context) error{
			func(context.Context) error { stopKeys(); pool.Close(); return nil },
			func(context.Context) error { closeNATS(); return nil },
			func(context.Context) error { stopJobs(); jobs.Wait(); return nil }, // reverse order: the jobs stop first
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
