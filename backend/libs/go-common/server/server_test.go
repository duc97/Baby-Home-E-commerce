package server_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/server"
)

// TestMain doubles as a child process for TestSIGTERMEndToEnd: re-running the test binary
// with childEnv set starts a real server that handles real signals.
const childEnv = "GO_COMMON_SERVER_TEST_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(childEnv) == "1" {
		os.Exit(runChild())
	}
	os.Exit(m.Run())
}

func testLogger(t *testing.T) (*slog.Logger, *syncBuffer) {
	t.Helper()
	buf := &syncBuffer{}
	logger, err := logging.New(buf, logging.Config{Service: "catalog", Env: "dev", Format: logging.FormatJSON})
	if err != nil {
		t.Fatal(err)
	}
	return logger, buf
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

// slowHandler signals when it starts, then finishes after d — unless the request
// context is cancelled first, which a graceful shutdown must never do.
func slowHandler(started chan<- struct{}, d time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-time.After(d):
			_, _ = io.WriteString(w, "done")
		case <-r.Context().Done():
			http.Error(w, "request context cancelled", http.StatusServiceUnavailable)
		}
	})
}

type result struct {
	status int
	body   string
	err    error
}

func get(url string) result {
	resp, err := http.Get(url) // #nosec G107 -- test URL
	if err != nil {
		return result{err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	return result{status: resp.StatusCode, body: string(b), err: err}
}

func runAsync(ctx context.Context, logger *slog.Logger, opts server.Options, servers ...server.HTTP) <-chan error {
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, logger, opts, servers...) }()
	return done
}

func waitErr(t *testing.T, done <-chan error, within time.Duration) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(within):
		t.Fatalf("Run did not return within %s", within)
		return nil
	}
}

func TestInFlightRequestFinishesDuringShutdown(t *testing.T) {
	logger, logs := testLogger(t)
	ln := listen(t)
	started := make(chan struct{}, 1)
	srv := server.NewHTTPServer(slowHandler(started, 300*time.Millisecond), logger)
	ctx, cancel := context.WithCancel(context.Background())
	done := runAsync(ctx, logger, server.Options{ShutdownTimeout: 5 * time.Second},
		server.HTTP{Name: "api", Server: srv, Listener: ln})

	res := make(chan result, 1)
	go func() { res <- get("http://" + ln.Addr().String()) }()
	<-started
	cancel() // shutdown begins while the request is still running

	r := <-res
	if r.err != nil || r.status != http.StatusOK || r.body != "done" {
		t.Fatalf("in-flight request = %+v, want 200 done (its context must not be cancelled by shutdown)", r)
	}
	if err := waitErr(t, done, 5*time.Second); err != nil {
		t.Fatalf("Run returned %v, want nil after a clean shutdown", err)
	}
	for _, want := range []string{`"msg":"listening"`, `"msg":"shutdown started"`, `"msg":"shutdown complete"`, `"component":"server"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("logs are missing %s:\n%s", want, logs)
		}
	}
}

func TestNewConnectionsAreRefusedOnceShutdownStarts(t *testing.T) {
	logger, _ := testLogger(t)
	ln := listen(t)
	addr := ln.Addr().String()
	started := make(chan struct{}, 1)
	srv := server.NewHTTPServer(slowHandler(started, 500*time.Millisecond), logger)
	ctx, cancel := context.WithCancel(context.Background())
	done := runAsync(ctx, logger, server.Options{ShutdownTimeout: 5 * time.Second},
		server.HTTP{Name: "api", Server: srv, Listener: ln})

	go get("http://" + addr)
	<-started
	cancel()
	time.Sleep(100 * time.Millisecond) // let Shutdown close the listener

	if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		_ = conn.Close()
		t.Error("a new connection was accepted after shutdown started")
	}
	_ = waitErr(t, done, 5*time.Second)
}

func TestShutdownTimeoutForceClosesAndReportsIt(t *testing.T) {
	logger, _ := testLogger(t)
	ln := listen(t)
	started := make(chan struct{}, 1)
	srv := server.NewHTTPServer(slowHandler(started, time.Minute), logger)
	ctx, cancel := context.WithCancel(context.Background())
	done := runAsync(ctx, logger, server.Options{ShutdownTimeout: 200 * time.Millisecond},
		server.HTTP{Name: "api", Server: srv, Listener: ln})

	go get("http://" + ln.Addr().String())
	<-started
	begin := time.Now()
	cancel()

	err := waitErr(t, done, 3*time.Second)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("Run returned %v, want a shutdown timeout error", err)
	}
	if took := time.Since(begin); took > 2*time.Second {
		t.Errorf("shutdown took %s with a 200ms timeout", took)
	}
}

func TestAServerFailureStopsEverythingAndRunsCleanups(t *testing.T) {
	logger, _ := testLogger(t)
	healthy := listen(t)
	broken := listen(t)
	_ = broken.Close() // Serve on a closed listener fails immediately

	var cleaned bool
	done := runAsync(context.Background(), logger, server.Options{
		ShutdownTimeout: time.Second,
		Cleanups:        []func(context.Context) error{func(context.Context) error { cleaned = true; return nil }},
	},
		server.HTTP{Name: "api", Server: server.NewHTTPServer(http.NotFoundHandler(), logger), Listener: healthy},
		server.HTTP{Name: "admin", Server: server.NewHTTPServer(http.NotFoundHandler(), logger), Listener: broken},
	)

	err := waitErr(t, done, 3*time.Second)
	if err == nil || !strings.Contains(err.Error(), "admin") {
		t.Fatalf("Run returned %v, want the admin server's error", err)
	}
	if !cleaned {
		t.Error("cleanups did not run after a server failed")
	}
}

func TestCleanupsRunInReverseOrderAfterServersStop(t *testing.T) {
	logger, _ := testLogger(t)
	ln := listen(t)
	var order []string
	cleanup := func(name string) func(context.Context) error {
		return func(context.Context) error { order = append(order, name); return nil }
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := runAsync(ctx, logger, server.Options{
		ShutdownTimeout: time.Second,
		// Registered in start-up order: db opened before cache, so it is closed after it.
		Cleanups: []func(context.Context) error{cleanup("db"), cleanup("cache")},
	}, server.HTTP{Name: "api", Server: server.NewHTTPServer(http.NotFoundHandler(), logger), Listener: ln})

	cancel()
	if err := waitErr(t, done, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if strings.Join(order, ",") != "cache,db" {
		t.Errorf("cleanup order = %v, want cache,db", order)
	}
}

func TestCleanupErrorsAreReturned(t *testing.T) {
	logger, _ := testLogger(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := runAsync(ctx, logger, server.Options{
		Cleanups: []func(context.Context) error{func(context.Context) error { return errors.New("pool close failed") }},
	}, server.HTTP{Name: "api", Server: server.NewHTTPServer(http.NotFoundHandler(), logger), Listener: listen(t)})

	cancel()
	if err := waitErr(t, done, 3*time.Second); err == nil || !strings.Contains(err.Error(), "pool close failed") {
		t.Errorf("Run returned %v, want the cleanup error", err)
	}
}

// Draining: readiness flips first, the listener stays open for DrainDelay so the load
// balancer can notice and stop sending traffic, and only then do servers shut down.
func TestDrainFlipsReadinessThenKeepsServingForTheDelay(t *testing.T) {
	logger, logs := testLogger(t)
	ln := listen(t)
	addr := "http://" + ln.Addr().String()
	var drained atomic.Bool
	ctx, cancel := context.WithCancel(context.Background())
	done := runAsync(ctx, logger, server.Options{
		ShutdownTimeout: time.Second,
		DrainDelay:      300 * time.Millisecond,
		OnShutdownStart: func() { drained.Store(true) },
	}, server.HTTP{Name: "api", Server: server.NewHTTPServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}), logger), Listener: ln})

	begin := time.Now()
	cancel()
	time.Sleep(100 * time.Millisecond) // inside the drain window

	if !drained.Load() {
		t.Error("OnShutdownStart was not called when shutdown started")
	}
	if r := get(addr); r.err != nil || r.body != "ok" {
		t.Errorf("request during the drain delay = %+v, want served", r)
	}
	if err := waitErr(t, done, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(begin); took < 300*time.Millisecond {
		t.Errorf("shutdown finished after %s, before the 300ms drain delay", took)
	}
	if !strings.Contains(logs.String(), `"msg":"draining"`) {
		t.Errorf("drain not logged:\n%s", logs)
	}
}

// gRPC needs HTTP/2; internal service-to-service traffic has no TLS at this stage, so
// servers accept HTTP/2 with prior knowledge (h2c) next to HTTP/1.1.
func TestServesHTTP1AndUnencryptedHTTP2(t *testing.T) {
	logger, _ := testLogger(t)
	ln := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := runAsync(ctx, logger, server.Options{ShutdownTimeout: time.Second}, server.HTTP{
		Name: "api", Listener: ln,
		Server: server.NewHTTPServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			proto := "HTTP/1.1"
			if r.ProtoMajor == 2 {
				proto = "HTTP/2.0"
			}
			_, _ = io.WriteString(w, proto)
		}), logger),
	})
	defer func() { cancel(); _ = waitErr(t, done, 3*time.Second) }()

	h2c := new(http.Protocols)
	h2c.SetUnencryptedHTTP2(true)
	for name, c := range map[string]*http.Client{
		"HTTP/1.1": {},
		"HTTP/2.0": {Transport: &http.Transport{Protocols: h2c}},
	} {
		resp, err := c.Get("http://" + ln.Addr().String())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if string(body) != name {
			t.Errorf("served %s, want %s", body, name)
		}
	}
}

// A Service balances connections, so a client must move to a new connection now and then or
// new pods get no calls: past the age limit, the next HTTP/2 call is answered and the one
// after it arrives on a new connection.
func TestAnAgedHTTP2ConnectionIsReplaced(t *testing.T) {
	defer server.SetMaxConnAge(50 * time.Millisecond)()
	logger, _ := testLogger(t)
	ln := listen(t)
	var conns atomic.Int32
	srv := server.NewHTTPServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), logger)
	srv.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			conns.Add(1)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := runAsync(ctx, logger, server.Options{ShutdownTimeout: time.Second}, server.HTTP{Name: "api", Listener: ln, Server: srv})
	defer func() { cancel(); _ = waitErr(t, done, 3*time.Second) }()

	client := server.H2CClient()
	get := func() {
		resp, err := client.Get("http://" + ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
	get()
	get()
	if n := conns.Load(); n != 1 {
		t.Fatalf("%d connections before the age limit, want 1", n)
	}
	time.Sleep(100 * time.Millisecond)
	get() // answered on the old connection, which then goes away
	get()
	if n := conns.Load(); n != 2 {
		t.Fatalf("%d connections after the age limit, want 2", n)
	}
}

func TestNewHTTPServerSetsProtectiveTimeouts(t *testing.T) {
	logger, _ := testLogger(t)
	srv := server.NewHTTPServer(http.NotFoundHandler(), logger)
	if srv.ReadHeaderTimeout == 0 || srv.IdleTimeout == 0 || srv.MaxHeaderBytes == 0 || srv.ErrorLog == nil {
		t.Errorf("unprotected server: %+v", srv)
	}
}

// TestSIGTERMEndToEnd is B1.3's acceptance check with a real process and a real signal:
// a request in flight when SIGTERM arrives still gets its full answer, then the process
// exits 0.
func TestSIGTERMEndToEnd(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$") // #nosec G204 G702 -- re-runs this test binary as the child
	cmd.Env = append(os.Environ(), childEnv+"=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr syncBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	lines := bufio.NewScanner(stdout)
	if !lines.Scan() || !strings.HasPrefix(lines.Text(), "ADDR=") {
		t.Fatalf("child did not report its address; logs:\n%s", stderr.String())
	}
	url := "http://" + strings.TrimPrefix(lines.Text(), "ADDR=") + "/slow"

	res := make(chan result, 1)
	go func() { res <- get(url) }()
	if !lines.Scan() || lines.Text() != "STARTED" {
		t.Fatalf("slow handler did not start; logs:\n%s", stderr.String())
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	r := <-res
	if r.err != nil || r.status != http.StatusOK || r.body != "done" {
		t.Fatalf("request in flight at SIGTERM = %+v, want 200 done", r)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("child exited with %v, want 0; logs:\n%s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), `"msg":"shutdown complete"`) {
		t.Errorf("child logs lack shutdown complete:\n%s", stderr.String())
	}
}

func runChild() int {
	logger, err := logging.New(os.Stderr, logging.Config{Service: "catalog", Env: "dev", Format: logging.FormatJSON})
	if err != nil {
		return 2
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 2
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /slow", func(w http.ResponseWriter, r *http.Request) {
		fmt.Println("STARTED")
		select {
		case <-time.After(time.Second):
			_, _ = io.WriteString(w, "done")
		case <-r.Context().Done():
			http.Error(w, "request context cancelled", http.StatusServiceUnavailable)
		}
	})
	fmt.Println("ADDR=" + ln.Addr().String())
	err = server.Run(context.Background(), logger, server.Options{ShutdownTimeout: 5 * time.Second},
		server.HTTP{Name: "api", Server: server.NewHTTPServer(mux, logger), Listener: ln})
	if err != nil {
		return 1
	}
	return 0
}
