package catalog_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig/dynconfigtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/catalog"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/resilience"
)

// tunedCatalog is a client that follows a real dynconfig.Source of one Upstream, over a catalog the test controls.
func tunedCatalog(t *testing.T, act func(context.Context) error) (*flaky, *catalog.Client, *dynconfigtest.Scope, *dynconfig.Source[resilience.Upstream]) {
	t.Helper()
	f := &flaky{act: act}
	path, h := catalogv1connect.NewCatalogServiceHandler(f)
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	sc := dynconfigtest.New(t)
	sc.Put(`{}`)
	src := dynconfigtest.Source(t, sc, resilience.Default(time.Second), nil)
	c := catalog.New(catalog.HTTPClient(), srv.URL, time.Second, catalog.Resilience{MaxInFlight: 100, OpenFor: time.Minute, Logger: slog.New(slog.DiscardHandler)}).
		WithTunables(src.Get)
	return f, c, sc, src
}

// A new timeout applies to the next call, nothing is rebuilt.
func TestAChangedTimeoutAppliesToTheNextCall(t *testing.T) {
	_, c, sc, _ := tunedCatalog(t, func(ctx context.Context) error {
		select {
		case <-time.After(300 * time.Millisecond):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	if _, err := c.ProductBySlug(context.Background(), "x", model.LocaleVi); err != nil {
		t.Fatalf("1 s is plenty for a 300 ms catalog: %v", err)
	}
	sc.Put(`{"timeout":"150ms"}`)
	dynconfigtest.Eventually(t, "the shorter timeout is in force", func() bool {
		_, err := c.ProductBySlug(context.Background(), "x", model.LocaleVi)
		return errors.Is(err, model.ErrUnavailable)
	})
}

// The trip rule is read at each failure: a breaker that is already counting keeps its counts, and a lowered minCalls opens it
// at the next failure that deserves it, not before and not by starting over.
func TestAChangedTripRuleIsReadByTheLiveBreakerWithoutResettingIt(t *testing.T) {
	f, c, sc, src := tunedCatalog(t, fail(connect.CodeUnavailable))
	call(c, 7, background) // 7 failures judged: under the default of 10 calls
	if f.reached.Load() != 7 {
		t.Fatalf("catalog saw %d of 7 calls", f.reached.Load())
	}
	sc.Put(`{"minCalls":5}`)
	dynconfigtest.Eventually(t, "minCalls applied", func() bool { return src.Get().MinCalls == 5 })
	call(c, 1, background) // the 8th failure: 8 judged >= 5, half failed: it opens now
	if errs := call(c, 5, background); shed(errs) != 5 || f.reached.Load() != 8 {
		t.Fatalf("the breaker must be open after the 8th failure: shed %d of 5, catalog saw %d calls", shed(errs), f.reached.Load())
	}
}
