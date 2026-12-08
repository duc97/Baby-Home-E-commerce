package catalog_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/catalog"
)

const openFor = 100 * time.Millisecond

// flaky is a catalog whose behaviour a test swaps while it runs, and which counts the calls
// that reached it: a call the breaker or bulkhead refused must not be counted.
type flaky struct {
	catalogv1connect.UnimplementedCatalogServiceHandler
	reached atomic.Int32
	mu      sync.Mutex
	act     func(ctx context.Context) error
}

func (f *flaky) set(act func(ctx context.Context) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.act = act
}

func (f *flaky) GetProductBySlug(ctx context.Context, _ *connect.Request[catalogv1.GetProductBySlugRequest]) (*connect.Response[catalogv1.GetProductBySlugResponse], error) {
	f.reached.Add(1)
	f.mu.Lock()
	act := f.act
	f.mu.Unlock()
	if err := act(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.GetProductBySlugResponse{Product: &catalogv1.Product{Id: "p1"}}), nil
}

func (f *flaky) SearchProducts(ctx context.Context, _ *connect.Request[catalogv1.SearchProductsRequest]) (*connect.Response[catalogv1.SearchProductsResponse], error) {
	f.reached.Add(1)
	f.mu.Lock()
	act := f.act
	f.mu.Unlock()
	if err := act(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&catalogv1.SearchProductsResponse{}), nil
}

func fail(code connect.Code) func(context.Context) error {
	return func(context.Context) error { return connect.NewError(code, errors.New("x")) }
}

func healthy(context.Context) error { return nil }

func resilient(t *testing.T, act func(context.Context) error, timeout time.Duration, maxInFlight int) (*flaky, *catalog.Client) {
	t.Helper()
	f := &flaky{act: act}
	path, h := catalogv1connect.NewCatalogServiceHandler(f)
	mux := http.NewServeMux()
	mux.Handle(path, h)
	return f, startCatalog(t, mux, timeout, catalog.Resilience{MaxInFlight: maxInFlight, OpenFor: openFor, Logger: slog.New(slog.DiscardHandler)})
}

// startCatalog serves h over gRPC on cleartext HTTP/2, as catalog does, and returns a client of it.
func startCatalog(t *testing.T, h http.Handler, timeout time.Duration, r catalog.Resilience) *catalog.Client {
	c, _ := startCatalogServer(t, h, timeout, r)
	return c
}

func startCatalogServer(t *testing.T, h http.Handler, timeout time.Duration, r catalog.Resilience) (*catalog.Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return catalog.New(catalog.HTTPClient(), srv.URL, timeout, r), srv
}

// call makes n lookups, each under a context from newCtx, and returns their errors.
func call(c *catalog.Client, n int, newCtx func() (context.Context, context.CancelFunc)) []error {
	errs := make([]error, n)
	for i := range errs {
		ctx, cancel := newCtx()
		_, errs[i] = c.ProductBySlug(ctx, "x", model.LocaleVi)
		cancel()
	}
	return errs
}

func background() (context.Context, context.CancelFunc) {
	return context.WithCancel(context.Background())
}

func shed(errs []error) int {
	n := 0
	for _, err := range errs {
		if errors.Is(err, model.ErrShed) {
			n++
		}
	}
	return n
}

func TestTheBreakerOpensWhenCatalogIsUnavailableAndStopsCallingIt(t *testing.T) {
	for _, code := range []connect.Code{connect.CodeUnavailable, connect.CodeResourceExhausted} {
		f, c := resilient(t, fail(code), time.Second, 100)
		call(c, 10, background)
		reached := f.reached.Load()

		errs := call(c, 50, background)

		if shed(errs) != 50 || f.reached.Load() != reached {
			t.Errorf("%v: shed %d of 50, catalog saw %d more calls", code, shed(errs), f.reached.Load()-reached)
		}
		if !errors.Is(errs[0], model.ErrUnavailable) {
			t.Errorf("a shed call must still read as unavailable: %v", errs[0])
		}
	}
}

func TestTheBreakerClosesAgainWhenCatalogRecovers(t *testing.T) {
	f, c := resilient(t, fail(connect.CodeUnavailable), time.Second, 100)
	call(c, 10, background)
	f.set(healthy)
	time.Sleep(2 * openFor)

	errs := call(c, 3, background) // the three probes
	reached := f.reached.Load()
	call(c, 20, background)

	if shed(errs) != 0 || f.reached.Load() != reached+20 {
		t.Errorf("probes shed %d; after them catalog saw %d of 20 calls", shed(errs), f.reached.Load()-reached)
	}
}

func TestAFailedProbeOpensTheBreakerAgain(t *testing.T) {
	f, c := resilient(t, fail(connect.CodeUnavailable), time.Second, 100)
	call(c, 10, background)
	time.Sleep(2 * openFor)
	call(c, 1, background) // the probe, still failing
	reached := f.reached.Load()

	errs := call(c, 20, background)

	if shed(errs) != 20 || f.reached.Load() != reached {
		t.Errorf("shed %d of 20, catalog saw %d more calls", shed(errs), f.reached.Load()-reached)
	}
}

func TestAnswersAndBugsDoNotTripTheBreaker(t *testing.T) {
	// A shopper can send any slug and one bad row can fail one query: neither is an outage.
	for _, code := range []connect.Code{connect.CodeNotFound, connect.CodeInvalidArgument, connect.CodeInternal} {
		f, c := resilient(t, fail(code), time.Second, 100)

		errs := call(c, 50, background)

		if shed(errs) != 0 || f.reached.Load() != 50 {
			t.Errorf("%v: shed %d, catalog saw %d of 50 calls", code, shed(errs), f.reached.Load())
		}
	}
}

func TestACallerWhoLeavesOrRunsOutOfTimeIsNotCatalogsFault(t *testing.T) {
	slow := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	f, c := resilient(t, slow, time.Second, 100)

	canceled := func() (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		return ctx, cancel
	}
	impatient := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.Background(), 2*time.Millisecond)
	}
	call(c, 30, canceled)
	call(c, 30, impatient)
	f.set(healthy)

	if errs := call(c, 20, background); shed(errs) != 0 {
		t.Errorf("breaker opened for callers' own cancellations: shed %d of 20", shed(errs))
	}
}

func TestACatalogTooSlowForTheTimeoutTripsTheBreaker(t *testing.T) {
	slow := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	f, c := resilient(t, slow, 20*time.Millisecond, 100)
	call(c, 10, background)
	reached := f.reached.Load()

	if errs := call(c, 20, background); shed(errs) != 20 || f.reached.Load() != reached {
		t.Errorf("shed %d of 20, catalog saw %d more calls", shed(errs), f.reached.Load()-reached)
	}
}

func TestTheBulkheadRefusesCallsBeyondTheLimitWithoutTrippingTheBreaker(t *testing.T) {
	release := make(chan struct{})
	f, c := resilient(t, func(context.Context) error { <-release; return nil }, 5*time.Second, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = c.ProductBySlug(context.Background(), "x", model.LocaleVi) }()
	}
	for f.reached.Load() < 2 {
		time.Sleep(time.Millisecond)
	}

	errs := call(c, 30, background) // far more refusals than the breaker needs to open

	close(release)
	wg.Wait()
	reached := f.reached.Load()
	after := call(c, 5, background)

	if shed(errs) != 30 || f.reached.Load() != 2+5 || shed(after) != 0 {
		t.Errorf("full: shed %d of 30; afterwards catalog saw %d of 5 calls (reached %d)", shed(errs), f.reached.Load()-reached, reached)
	}
}

func TestTheBreakerNeedsTenJudgedCallsAndHalfOfThemFailed(t *testing.T) {
	f, c := resilient(t, fail(connect.CodeUnavailable), time.Second, 100)
	call(c, 9, background) // nine failures are not enough evidence
	f.set(healthy)
	if errs := call(c, 20, background); shed(errs) != 0 || f.reached.Load() != 29 {
		t.Errorf("opened early: shed %d of 20, catalog saw %d calls", shed(errs), f.reached.Load())
	}

	f2, c2 := resilient(t, healthy, time.Second, 100)
	call(c2, 5, background)
	f2.set(fail(connect.CodeUnavailable))
	call(c2, 5, background) // exactly half failed
	if errs := call(c2, 1, background); shed(errs) != 1 {
		t.Error("5 failures in 10 judged calls did not open the breaker")
	}
}

func TestOnlyThreeProbesGetThroughWhileHalfOpen(t *testing.T) {
	f, c := resilient(t, fail(connect.CodeUnavailable), time.Second, 100)
	call(c, 10, background)
	release := make(chan struct{})
	f.set(func(context.Context) error { <-release; return nil })
	time.Sleep(2 * openFor)

	results := make(chan error, 10)
	for range 10 {
		go func() {
			_, err := c.ProductBySlug(context.Background(), "x", model.LocaleVi)
			results <- err
		}()
	}
	for range 7 { // the refused ones return at once
		if err := <-results; !errors.Is(err, model.ErrShed) {
			t.Fatalf("a call beyond the probes got %v, want ErrShed", err)
		}
	}
	close(release)
	for range 3 {
		if err := <-results; err != nil {
			t.Errorf("a probe failed: %v", err)
		}
	}
}

func TestTheBreakerStaysOpenForFiveSecondsByDefault(t *testing.T) {
	f := &flaky{act: fail(connect.CodeUnavailable)}
	path, h := catalogv1connect.NewCatalogServiceHandler(f)
	mux := http.NewServeMux()
	mux.Handle(path, h)
	c := startCatalog(t, mux, time.Second, catalog.Resilience{MaxInFlight: 100, Logger: slog.New(slog.DiscardHandler)})
	call(c, 10, background)
	time.Sleep(200 * time.Millisecond)

	if errs := call(c, 1, background); shed(errs) != 1 {
		t.Error("the breaker let a call through 200 ms after opening")
	}
}

func TestTheBreakerLogsItsStateChangeOnceNotPerRefusedCall(t *testing.T) {
	var logs syncBuffer
	f := &flaky{act: fail(connect.CodeUnavailable)}
	path, h := catalogv1connect.NewCatalogServiceHandler(f)
	mux := http.NewServeMux()
	mux.Handle(path, h)
	c := startCatalog(t, mux, time.Second, catalog.Resilience{MaxInFlight: 100, OpenFor: time.Minute, Logger: slog.New(slog.NewTextHandler(&logs, nil))})

	call(c, 10, background)
	call(c, 50, background)

	if got := strings.Count(logs.String(), "circuit breaker changed state"); got != 1 || !strings.Contains(logs.String(), "to=open") {
		t.Errorf("state-change lines = %d:\n%s", got, logs.String())
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// A catalog that dies after sending headers makes connect invent an INVALID_ARGUMENT or INTERNAL
// error locally; it must read as unavailable, not as the shopper's mistake, and count as a failure.
func TestAConnectionCutOffMidResponseIsUnavailableNotTheClientsMistake(t *testing.T) {
	// Where the cut falls decides which code connect invents: before the body, or inside a message.
	for name, sent := range map[string][]byte{
		"between headers and message": {0, 0, 0, 0, 50}, // an envelope announcing 50 bytes, then nothing
		"inside a message":            {0, 0, 0, 0, 50, 1, 2, 3},
	} {
		for _, dropConnection := range []bool{false, true} { // reset the stream, or the whole connection
			var srv *httptest.Server
			cutOff := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/grpc")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(sent)
				w.(http.Flusher).Flush()
				if dropConnection {
					srv.CloseClientConnections()
				}
				panic(http.ErrAbortHandler)
			})
			var c *catalog.Client
			c, srv = startCatalogServer(t, cutOff, time.Second, catalog.Resilience{MaxInFlight: 100, OpenFor: time.Minute, Logger: slog.New(slog.DiscardHandler)})

			errs := call(c, 10, background)

			for _, err := range errs {
				if !errors.Is(err, model.ErrUnavailable) || errors.Is(err, model.ErrInvalidArgument) {
					t.Fatalf("%s (drop connection %v): err = %v, want ErrUnavailable", name, dropConnection, err)
				}
			}
			if shed(call(c, 1, background)) != 1 {
				t.Errorf("%s (drop connection %v): ten cut-off responses did not open the breaker", name, dropConnection)
			}
		}
	}
}

func TestABusySearchDoesNotTripTheBreakerThatProductPagesShare(t *testing.T) {
	// catalog's own search deadline and its search limit arrive as wire errors for search only
	for _, code := range []connect.Code{connect.CodeDeadlineExceeded, connect.CodeResourceExhausted} {
		f, c := resilient(t, fail(code), time.Second, 100)
		for range 50 {
			if _, err := c.SearchProducts(context.Background(), model.LocaleVi, "sua"); !errors.Is(err, model.ErrUnavailable) || errors.Is(err, model.ErrShed) {
				t.Fatalf("%v: err = %v, want unavailable and not shed", code, err)
			}
		}
		f.set(healthy)

		if errs := call(c, 20, background); shed(errs) != 0 {
			t.Errorf("%v: product lookups shed %d of 20 after busy searches", code, shed(errs))
		}
	}
}
