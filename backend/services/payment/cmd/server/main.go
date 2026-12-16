// Command server is the payment service: one payment per order, its result and its refund. main only wires
// go-common's pieces together; it holds no business logic (docs/backend-plan.html §10.1).
//
//	server                     run
//	server -print-env-example  print every PAYMENT_* variable (write it to .env.example)
//	server -healthcheck        exit 0 if /readyz answers 200 (Docker HEALTHCHECK: the
//	                           distroless image has no curl)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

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
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1/paymentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/service"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/vnpay"
)

func main() {
	printEnv := flag.Bool("print-env-example", false, "print every PAYMENT_* variable and exit")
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
		logger.Error("payment stopped", "error", err)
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
	if cfg.Sandbox && cfg.Env != "dev" {
		return errors.New("PAYMENT_SANDBOX is for ENV=dev only")
	}
	serviceAuth, err := authn.NewServiceVerifier(serviceName, cfg.TrustedCallers.Reveal(), handler.Allow, logging.Component(logger, "authn"))
	if err != nil {
		return fmt.Errorf("PAYMENT_TRUSTED_CALLERS_FILE: %w", err)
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
	store := repository.NewPayment(pool)
	var providers map[string]service.Provider
	if cfg.Sandbox {
		providers = service.Sandbox()
	}
	payments := service.New(store, providers)
	if cfg.VNPayTmnCode != "" {
		if strings.TrimSpace(cfg.VNPaySecret.Reveal()) == "" {
			return errors.New("VNPAY_TMN_CODE is set without VNPAY_HASH_SECRET_FILE")
		}
		payments.WithVNPay(vnpay.Client{TmnCode: cfg.VNPayTmnCode, Secret: cfg.VNPaySecret.Reveal()}, logger)
	}
	rpcPath, rpcHandler := paymentv1connect.NewPaymentServiceHandler(handler.NewServer(payments, logger), connect.WithInterceptors(serviceAuth))
	api.Handle(rpcPath, rpcHandler)
	if cfg.Sandbox {
		api.Handle(service.SandboxPath, handler.Sandbox(payments, logger))
	}

	// payment.* reaches NATS through the outbox relay; a cancelled order closes its open payments (B6). NATS being
	// down only delays both.
	js, closeNATS, err := natsjs.Connect(cfg.NATSURL, serviceName, logging.Component(logger, "nats"))
	if err != nil {
		pool.Close()
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}
	jobsCtx, stopJobs := context.WithCancel(ctx)
	var jobs sync.WaitGroup
	for _, job := range []func(context.Context){
		(&outbox.Relay{Pool: pool, JS: js, Streams: []string{"PAYMENTS"}, Logger: logging.Component(logger, "outbox")}).Run,
		func(ctx context.Context) {
			consume.Run(ctx, js, pool, consume.Spec{
				Stream: "ORDERS", Durable: serviceName + "-order-cancelled", Subjects: []string{"order.cancelled"},
				Handler: func(ctx context.Context, tx pgx.Tx, msg jetstream.Msg) error {
					var ev eventsv1.OrderCancelled
					if err := proto.Unmarshal(msg.Data(), &ev); err != nil || ev.GetOrderId() == "" {
						return fmt.Errorf("order.cancelled payload: %v", err)
					}
					return store.CloseOrder(ctx, tx, ev.GetOrderId(), repository.CancelRefundReason(ev.GetReason()))
				},
			}, logging.Component(logger, "events"))
		},
		func(ctx context.Context) {
			consume.Run(ctx, js, pool, consume.Spec{
				Stream: "ORDERS", Durable: serviceName + "-order-returned", Subjects: []string{"order.returned"},
				Handler: func(ctx context.Context, tx pgx.Tx, msg jetstream.Msg) error {
					var ev eventsv1.OrderReturned
					if err := proto.Unmarshal(msg.Data(), &ev); err != nil || ev.GetOrderId() == "" {
						return fmt.Errorf("order.returned payload: %v", err)
					}
					return store.CloseOrder(ctx, tx, ev.GetOrderId(), "RETURN")
				},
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
			func(context.Context) error { pool.Close(); return nil },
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
