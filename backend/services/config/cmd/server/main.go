// Command server is the config service: versioned configuration of CV edge devices (docs/backend-plan.html §5.8-style outbox,
// docs/database-design.html §6.4). main only wires
// go-common's pieces together; it holds no business logic (docs/backend-plan.html §10.1).
//
//	server                     run
//	server -print-env-example  print every CONFIG_* variable (write it to .env.example)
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
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/admin"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/health"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/server"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1/configv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/service"
)

func main() {
	printEnv := flag.Bool("print-env-example", false, "print every CONFIG_* variable and exit")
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
		logger.Error("config stopped", "error", err)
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
		return fmt.Errorf("CONFIG_TRUSTED_CALLERS_FILE: %w", err)
	}
	apiLn, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}
	deviceLn, err := net.Listen("tcp", cfg.DeviceAddr)
	if err != nil {
		_ = apiLn.Close()
		return err
	}
	adminLn, err := net.Listen("tcp", cfg.AdminAddr)
	if err != nil {
		_ = apiLn.Close()
		_ = deviceLn.Close()
		return err
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL, postgres.Options{MaxConns: cfg.DBMaxConns})
	if err != nil {
		_ = apiLn.Close()
		_ = deviceLn.Close()
		_ = adminLn.Close()
		return err
	}
	probes := health.New(logger, cfg.ReadyTimeout, postgres.Check(pool))
	jwksCtx, stopJWKS := context.WithCancel(ctx) // the admin keys refresh until shutdown
	repo := repository.New(pool)
	// The operators' writes: the service token (gateway only), then the operator's own token, checked here against user's admin keys.
	// ADMIN is the role until user grows a CONFIG_EDITOR one (user_roles and pending_admin_actions CHECKs, -revoke-role).
	operators := authn.NewVerifier(jwksCtx, authn.VerifierConfig{URL: cfg.UserAdminJWKSURL, Audience: authn.AdminAudience, Logger: logging.Component(logger, "adminjwks")})
	api, deviceAPI := routes(repo, logger, serviceAuth, authn.RequireRole(operators, "ADMIN"))

	js, closeNATS, err := natsjs.Connect(cfg.NATSURL, serviceName, logging.Component(logger, "nats"))
	if err != nil {
		stopJWKS()
		pool.Close()
		_ = apiLn.Close()
		_ = deviceLn.Close()
		_ = adminLn.Close()
		return err
	}
	relayCtx, stopRelay := context.WithCancel(ctx)
	relayDone := make(chan struct{})
	relay := &outbox.Relay{Pool: pool, JS: js, Streams: []string{"CONFIG"}, Logger: logging.Component(logger, "outbox")}
	go func() { defer close(relayDone); relay.Run(relayCtx) }()

	return server.Run(ctx, logger, server.Options{
		ShutdownTimeout: cfg.ShutdownTimeout,
		DrainDelay:      cfg.DrainDelay,
		OnShutdownStart: probes.SetDraining,
		Cleanups: []func(context.Context) error{
			func(ctx context.Context) error {
				stopRelay()
				select { // the relay's last publish may take up to its timeout when NATS is down
				case <-relayDone:
				case <-ctx.Done():
				}
				closeNATS()
				stopJWKS()
				pool.Close()
				return nil
			},
		},
	},
		server.HTTP{Name: "api", Server: server.NewHTTPServer(telemetry.HTTP(serviceName, false, logging.Middleware(logger)(api)), logger), Listener: apiLn},
		server.HTTP{Name: "device", Server: server.NewHTTPServer(telemetry.HTTP(serviceName, false, logging.Middleware(logger)(deviceAPI)), logger), Listener: deviceLn},
		server.HTTP{Name: "admin", Server: server.NewHTTPServer(admin.Handler(probes, level, logger), logger), Listener: adminLn},
	)
}

// routes returns the two muxes apart: the internal one (the gateway, with the operators' tokens) and the devices' one, the only one
// Envoy may route to, so no edge route can ever reach an admin procedure. A device is no service: it carries its own credential,
// bound to one scope.
func routes(repo *repository.Config, logger *slog.Logger, adminAuth ...connect.Interceptor) (internal, device *http.ServeMux) {
	internal, device = http.NewServeMux(), http.NewServeMux()
	devices := service.NewDevice(repo)
	path, h := configv1connect.NewConfigDeviceServiceHandler(handler.NewDeviceServer(devices, logger), connect.WithInterceptors(handler.DeviceAuth(devices, logger)), connect.WithReadMaxBytes(16<<10)) // a device call is tiny
	device.Handle(path, h)
	path, h = configv1connect.NewConfigAdminServiceHandler(handler.NewAdminServer(service.NewAdmin(repo), logger), connect.WithInterceptors(adminAuth...))
	internal.Handle(path, h)
	return internal, device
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
