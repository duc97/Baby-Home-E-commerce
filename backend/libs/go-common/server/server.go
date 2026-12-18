// Package server runs a service's HTTP servers until SIGTERM/SIGINT (or until one server
// fails), then shuts down gracefully: stop accepting, let in-flight requests finish within
// a timeout, then run cleanups such as closing the DB pool (docs/backend-steps.html B1.3).
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
)

// DefaultShutdownTimeout must stay below the container's stop grace period (Docker's
// default is 10s — compose sets stop_grace_period above this, B9), or SIGKILL lands
// in the middle of the drain.
const DefaultShutdownTimeout = 20 * time.Second

// HTTP is one server to run. The listener is opened by the caller (net.Listen) so that
// "port already in use" fails at startup, before anything else is initialised.
type HTTP struct {
	Name     string
	Server   *http.Server
	Listener net.Listener
}

// Options tunes shutdown. DrainDelay + ShutdownTimeout must fit in the container's stop
// grace period.
type Options struct {
	ShutdownTimeout time.Duration // 0 means DefaultShutdownTimeout
	// OnShutdownStart runs first when shutdown begins — pass health.SetDraining so /readyz
	// fails while the listener is still open.
	OnShutdownStart func()
	// DrainDelay keeps serving after OnShutdownStart so the load balancer's health checks
	// can see the failing /readyz and stop routing here; closing the listener at once
	// would make it send requests to a closed port. 0 (dev default) skips the wait.
	DrainDelay time.Duration
	// Cleanups run after every server has stopped, in reverse order of registration —
	// register in start-up order (DB pool, then cache…) and they are released in reverse.
	Cleanups []func(context.Context) error
}

// NewHTTPServer returns an http.Server with protective defaults. Request contexts derive
// from context.Background (the http.Server default), never from the signal context:
// cancelling them on SIGTERM would abort the very requests a graceful shutdown waits for.
func NewHTTPServer(handler http.Handler, logger *slog.Logger) *http.Server {
	// HTTP/1.1 plus HTTP/2 without TLS ("h2c", prior knowledge): gRPC requires HTTP/2, and
	// service-to-service traffic stays on the internal Docker networks without TLS for now.
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	return &http.Server{
		Handler:           closeAgedConns(handler),
		ConnContext:       stampConnStart,
		Protocols:         protocols,
		ReadHeaderTimeout: 5 * time.Second, // Slowloris: a client trickling headers holds a connection
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
		// net/http's own errors (TLS handshakes, malformed requests) as JSON log lines, not stderr text.
		ErrorLog: slog.NewLogLogger(logging.Component(logger, "http").Handler(), slog.LevelWarn),
	}
}

// maxConnAge is how long a client keeps one connection (gRPC's MaxConnectionAge). An HTTP/2
// client sends every call over one connection, and a Kubernetes Service balances connections,
// not calls: without an age limit a callee's new pods get nothing (k8s-plan K6).
var maxConnAge = 10 * time.Second

type connStart struct{}

func stampConnStart(ctx context.Context, _ net.Conn) context.Context {
	return context.WithValue(ctx, connStart{}, time.Now())
}

// closeAgedConns ends a connection older than maxConnAge after its current response: net/http
// turns "Connection: close" into a graceful GOAWAY on HTTP/2 (calls in flight finish, the
// client opens a new connection, which the Service may send to another pod) and closes it on HTTP/1.
func closeAgedConns(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if start, ok := r.Context().Value(connStart{}).(time.Time); ok && time.Since(start) > maxConnAge {
			w.Header().Set("Connection", "close")
		}
		next.ServeHTTP(w, r)
	})
}

// Run serves until ctx is done, SIGTERM/SIGINT arrives, or a server fails, then shuts down.
// It returns nil after a clean shutdown; a second signal during shutdown kills the process.
func Run(ctx context.Context, logger *slog.Logger, opts Options, servers ...HTTP) error {
	log := logging.Component(logger, "server")
	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, os.Interrupt)
	defer stop()

	g, gctx := errgroup.WithContext(sigCtx)
	for _, s := range servers {
		g.Go(func() error {
			log.Info("listening", "server", s.Name, "addr", s.Listener.Addr().String())
			if err := s.Server.Serve(s.Listener); !errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf("server %s: %w", s.Name, err)
			}
			return nil
		})
	}
	g.Go(func() error {
		<-gctx.Done()
		stop() // restore default signal handling: a second Ctrl+C/SIGTERM exits immediately
		reason := "a server failed"
		if sigCtx.Err() != nil {
			reason = "signal or context cancelled"
		}
		log.Info("shutdown started", "reason", reason)
		if opts.OnShutdownStart != nil {
			opts.OnShutdownStart()
		}
		if opts.DrainDelay > 0 {
			log.Info("draining", "delay_ms", opts.DrainDelay.Milliseconds())
			time.Sleep(opts.DrainDelay) // a second signal still kills the process: stop() ran above
		}
		return shutdown(log, opts, servers)
	})
	return g.Wait()
}

func shutdown(log *slog.Logger, opts Options, servers []HTTP) error {
	start := time.Now()
	timeout := opts.ShutdownTimeout
	if timeout <= 0 {
		timeout = DefaultShutdownTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	errs := make([]error, len(servers))
	var wg sync.WaitGroup
	for i, s := range servers {
		wg.Go(func() {
			if err := s.Server.Shutdown(ctx); err != nil {
				_ = s.Server.Close() // drop what is left so the process can exit
				errs[i] = fmt.Errorf("server %s: graceful shutdown timed out after %s, remaining connections closed: %w", s.Name, timeout, err)
			}
		})
	}
	wg.Wait()

	for _, cleanup := range slices.Backward(opts.Cleanups) {
		if err := cleanup(ctx); err != nil {
			errs = append(errs, fmt.Errorf("cleanup: %w", err))
		}
	}

	err := errors.Join(errs...)
	if err != nil {
		log.Error("shutdown finished with errors", "error", err, "duration_ms", time.Since(start).Milliseconds())
		return err
	}
	log.Info("shutdown complete", "duration_ms", time.Since(start).Milliseconds())
	return nil
}

// H2CClient returns an HTTP client for gRPC over cleartext HTTP/2 between our services; each call
// carries the request id of its context and is a child span of the caller's trace, and a connection whose peer vanished is dropped in seconds.
func H2CClient() *http.Client {
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	return &http.Client{Transport: logging.Transport(telemetry.Client(&http.Transport{
		Protocols: protocols,
		HTTP2:     &http.HTTP2Config{SendPingTimeout: 3 * time.Second, PingTimeout: 3 * time.Second},
	}))}
}
