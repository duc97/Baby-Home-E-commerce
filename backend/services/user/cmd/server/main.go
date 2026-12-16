// Command server is the user service. main only wires go-common's pieces together; it holds no
// business logic (docs/backend-plan.html §10.1).
//
//	server                     run
//	server -print-env-example  print every USER_* variable (write it to .env.example)
//	server -healthcheck        exit 0 if /readyz answers 200 (Docker HEALTHCHECK: the
//	                           distroless image has no curl)
//	server -republish-consents write a consent.changed event for every current consent of every active account (B8.6)
//	server -bootstrap-admin    make the account of the phone on stdin the first ADMIN (refused once
//	                           one exists); the operator runs it inside the container (B4.6a)
//	server -grant-admin        make the account of the phone on stdin an ADMIN with no approver (the way to add the
//	                           second admin; later ones go through the staff API with two people, P3a)
//	server -revoke-role ROLE   take ROLE from the account of the phone on stdin
//	server -enroll-passkey     print a 15-minute code with which the staff member of the phone on stdin
//	                           enrolls a passkey (B4.6b); needs USER_CACHE_URL_FILE too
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
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/health"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/server"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/captcha"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
)

func main() {
	printEnv := flag.Bool("print-env-example", false, "print every USER_* variable and exit")
	healthcheck := flag.Bool("healthcheck", false, "exit 0 if this instance's /readyz answers 200")
	bootstrap := flag.Bool("bootstrap-admin", false, "grant ADMIN to the account of the phone on stdin, if there is no admin yet")
	republish := flag.Bool("republish-consents", false, "write a consent.changed event for every current consent of every active account (run once before tracking starts)")
	grantAdmin := flag.Bool("grant-admin", false, "grant ADMIN to the account of the phone on stdin with no second approver (the operator's way to add the second admin)")
	revoke := flag.String("revoke-role", "", "revoke this role (ADMIN, CONTENT_EDITOR, SUPPORT) from the account of the phone on stdin")
	enroll := flag.Bool("enroll-passkey", false, "print a one-time code for the staff account of the phone on stdin to enroll a passkey")
	flag.Parse()

	switch {
	case *printEnv:
		os.Exit(printEnvExample())
	case *healthcheck:
		os.Exit(probe())
	case *republish:
		cfg, err := config.Load[cliConfig](serviceName)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(republishConsents(context.Background(), cfg))
	case *bootstrap || *grantAdmin || *revoke != "" || *enroll:
		cfg, err := config.Load[cliConfig](serviceName)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(roles(context.Background(), cfg, os.Stdin, *bootstrap, *grantAdmin, *revoke, *enroll))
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
		logger.Error("user stopped", "error", err)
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
	if err := cfg.check(); err != nil {
		return err
	}
	issuer, err := authn.NewIssuer(cfg.JWTKeys.Reveal())
	if err != nil {
		return fmt.Errorf("USER_JWT_KEYS_FILE: %w", err)
	}
	adminIssuer, adminRP, err := adminSetup(cfg)
	if err != nil {
		return err
	}
	serviceAuth, err := authn.NewServiceVerifier(serviceName, cfg.TrustedCallers.Reveal(), handler.Allow, logging.Component(logger, "authn"))
	if err != nil {
		return fmt.Errorf("USER_TRUSTED_CALLERS_FILE: %w", err)
	}
	otpSender, err := newSender(cfg.Env, cfg.OTPSender, logging.Component(logger, "sender"))
	if err != nil {
		return err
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
	otpCache, err := cache.Open(cfg.CacheURL) // does not connect: while it is down every OTP request is refused
	if err != nil {
		pool.Close()
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}
	tun, err := dynconfig.New(dynconfig.Options[model.Tunables]{
		Service: serviceName, URL: cfg.ConfigDeviceURL, TokenFile: cfg.ConfigToken, DeviceID: cfg.ConfigDeviceID, Defaults: model.DefaultTunables(),
		Validate: model.Tunables.Validate, Logger: logger,
	})
	if err == nil {
		err = tun.Start(ctx)
	}
	if err != nil {
		_ = otpCache.Close()
		pool.Close()
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}
	otp, err := service.NewOTP(repository.NewOTPStore(otpCache), repository.NewUsers(pool),
		captcha.NewTurnstile(cfg.TurnstileSecret, cfg.TurnstileHostnames), otpSender,
		service.Config{Key: []byte(cfg.OTPKey.Reveal()), BudgetPerHour: cfg.OTPBudgetHour, Clock: time.Now, Tunables: tun.Get},
		logging.Component(logger, "otp"))
	if err != nil {
		_ = otpCache.Close()
		pool.Close()
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}

	adminRP.Tunables = tun.Get
	staff, err := service.NewAdminAuth(repository.NewPasskeys(pool), otpCache, otp, adminIssuer, adminRP, time.Now, logging.Component(logger, "adminauth"))
	if err != nil {
		_ = otpCache.Close()
		pool.Close()
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}

	sessions := service.NewSessions(repository.NewRefresh(pool), time.Now, logging.Component(logger, "sessions"))

	// Postgres only, as catalog: with the cache down every OTP call is refused (fail closed) by
	// design, and an unready pod would turn that answer into connection errors at the gateway.
	probes := health.New(logger, cfg.ReadyTimeout, postgres.Check(pool))
	api := http.NewServeMux()
	profile := service.NewProfile(repository.NewProfile(pool), time.Now)
	// The service token first (who may call), then the shopper's forwarded token (for whom) and the admin's.
	users := handler.NewUserServer(otp, sessions, issuer, profile, service.NewAccount(repository.NewAccount(pool), otp, time.Now), logger)
	users.WithAdmin(staff).WithContacts(repository.NewProfile(pool)).WithStaff(service.NewStaff(repository.NewRoles(pool), otpCache, time.Now))
	rpcPath, rpcHandler := userv1connect.NewUserServiceHandler(users, connect.WithInterceptors(serviceAuth, handler.ForwardedUser(issuer), handler.ForwardedStaff(adminIssuer)))
	api.Handle(rpcPath, rpcHandler)
	api.Handle("GET /.well-known/jwks.json", issuer.JWKSHandler())            // public keys, internal port only: the gateways fetch it
	api.Handle("GET /.well-known/admin-jwks.json", adminIssuer.JWKSHandler()) // the staff tokens' keys, same rules

	// In-process cleanup of expired refresh tokens; the cleanup (which runs before the pool closes)
	// stops it and waits.
	jobsCtx, stopJobs := context.WithCancel(ctx)
	jobsDone := make(chan struct{})
	js, closeNATS, err := natsjs.Connect(cfg.NATSURL, serviceName, logging.Component(logger, "nats"))
	if err != nil {
		stopJobs()
		pool.Close()
		_ = otpCache.Close()
		_ = apiLn.Close()
		_ = adminLn.Close()
		return err
	}
	relay := &outbox.Relay{Pool: pool, JS: js, Streams: []string{"USERS"}, Logger: logging.Component(logger, "outbox")}
	relayDone := make(chan struct{})
	go func() { defer close(relayDone); relay.Run(jobsCtx) }()
	go func() {
		defer close(jobsDone)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			runBandJob(jobsCtx, repository.NewProfile(pool), logging.Component(logger, "profile-bands"))
		}()
		sessions.RunCleanup(jobsCtx)
		wg.Wait()
	}()

	return server.Run(ctx, logger, server.Options{
		ShutdownTimeout: cfg.ShutdownTimeout,
		DrainDelay:      cfg.DrainDelay,
		OnShutdownStart: probes.SetDraining,
		Cleanups: []func(context.Context) error{
			func(context.Context) error { pool.Close(); return otpCache.Close() },
			func(context.Context) error { closeNATS(); return nil },
			func(context.Context) error { stopJobs(); <-jobsDone; <-relayDone; return nil }, // reverse order: the job stops first
		},
	},
		server.HTTP{Name: "api", Server: server.NewHTTPServer(telemetry.HTTP(serviceName, false, logging.Middleware(logger)(api)), logger), Listener: apiLn},
		server.HTTP{Name: "admin", Server: server.NewHTTPServer(admin.Handler(probes, level, logger), logger), Listener: adminLn},
	)
}

// adminSetup returns the staff token issuer and relying party.
func adminSetup(cfg Config) (*authn.Issuer, service.AdminConfig, error) {
	rp, err := cfg.adminConfig()
	if err != nil {
		return nil, rp, err
	}
	issuer, err := authn.NewAdminIssuer(cfg.AdminJWTKeys.Reveal())
	if err != nil {
		return nil, rp, fmt.Errorf("USER_ADMIN_JWT_KEYS_FILE: %w", err)
	}
	return issuer, rp, nil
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
