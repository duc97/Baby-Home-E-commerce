// Command server is the notification service: it tells the shopper about their order (B8.2). main only wires
// go-common's pieces together; it holds no business logic (docs/backend-plan.html §10.1).
//
//	server                     run
//	server -print-env-example  print every NOTIFICATION_* variable (write it to .env.example)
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
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/server"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/events"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/peers"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/sender"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/service"
)

func main() {
	printEnv := flag.Bool("print-env-example", false, "print every NOTIFICATION_* variable and exit")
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
		logger.Error("notification stopped", "error", err)
		return 1
	}
	return 0
}

func serve(ctx context.Context, logger *slog.Logger, level *slog.LevelVar, cfg Config) error {
	// Everything that can be wrong in the configuration fails before a port or a connection opens.
	if cfg.Env != "dev" {
		return errors.New("notification has only the log sender yet, which is for ENV=dev: a deployment must not swallow messages")
	}
	stopTraces, err := telemetry.Start(ctx, logger, serviceName, logging.Version(), "", cfg.TracesEndpoint, 0)
	if err != nil {
		return err
	}
	defer func() { _ = stopTraces(context.Background()) }()
	signer, err := authn.NewServiceSigner(serviceName, cfg.ServiceKey.Reveal())
	if err != nil {
		return fmt.Errorf("NOTIFICATION_SERVICE_KEY_FILE: %w", err)
	}
	adminLn, err := net.Listen("tcp", cfg.AdminAddr)
	if err != nil {
		return err
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL, postgres.Options{MaxConns: cfg.DBMaxConns})
	if err != nil {
		_ = adminLn.Close()
		return err
	}
	store := repository.NewNotifications(pool)
	h2c := server.H2CClient()
	dispatcher, err := service.NewDispatcher(store,
		peers.NewOrders(h2c, cfg.OrderURL, cfg.RPCTimeout, connect.WithInterceptors(signer.To("order"))),
		peers.NewUsers(h2c, cfg.UserURL, cfg.RPCTimeout, connect.WithInterceptors(signer.To("user"))),
		sender.Log{Logger: logging.Component(logger, "sender")},
		service.Limits{Lease: cfg.Lease, SendTimeout: cfg.SendTimeout, RPCTimeout: cfg.RPCTimeout, MaxAttempts: cfg.MaxAttempts, MaxPendingAge: cfg.MaxPendingAge},
		time.Now, logging.Component(logger, "dispatch"))
	if err != nil {
		pool.Close()
		_ = adminLn.Close()
		return err
	}
	probes := health.New(logger, cfg.ReadyTimeout, postgres.Check(pool))

	js, closeNATS, err := natsjs.Connect(cfg.NATSURL, serviceName, logging.Component(logger, "nats"))
	if err != nil {
		pool.Close()
		_ = adminLn.Close()
		return err
	}
	jobsCtx, stopJobs := context.WithCancel(ctx)
	var jobs sync.WaitGroup
	listen := events.Listener{Queue: store, MaxAge: cfg.MaxEventAge, Now: time.Now}
	for _, job := range []func(context.Context){
		func(ctx context.Context) {
			consume.Run(ctx, js, pool, consume.Spec{Stream: "ORDERS", Durable: serviceName + "-order", Subjects: []string{"order.confirmed", "order.cancelled"}, Handler: listen.Orders()}, logging.Component(logger, "events"))
		},
		func(ctx context.Context) {
			consume.Run(ctx, js, pool, consume.Spec{Stream: "PAYMENTS", Durable: serviceName + "-payment", Subjects: []string{"payment.refunded"}, Handler: listen.Payments()}, logging.Component(logger, "events"))
		},
		func(ctx context.Context) { dispatcher.Run(ctx, cfg.Poll) },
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
