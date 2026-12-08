package catalog_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/catalog"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
)

// fakeCatalog knows three SKUs: a, b (inactive) and c (priced, but no stock row reported).
type fakeCatalog struct {
	catalogv1connect.UnimplementedCatalogServiceHandler
	calls      atomic.Int32
	failPrices bool
	stockWait  time.Duration
}

func (f *fakeCatalog) GetPrices(_ context.Context, req *connect.Request[catalogv1.GetPricesRequest]) (*connect.Response[catalogv1.GetPricesResponse], error) {
	f.calls.Add(1)
	if f.failPrices {
		return nil, connect.NewError(connect.CodeInternal, errors.New("boom"))
	}
	all := map[string]*catalogv1.SkuPrice{
		"a": {SkuId: "a", PriceVnd: 100, IsActive: true, ProductId: "pa"},
		"b": {SkuId: "b", PriceVnd: 200, IsActive: false, ProductId: "pb"},
		"c": {SkuId: "c", PriceVnd: 300, IsActive: true, ProductId: "pc"},
	}
	var out []*catalogv1.SkuPrice
	for _, id := range req.Msg.GetSkuIds() {
		if p, ok := all[id]; ok {
			out = append(out, p)
		}
	}
	return connect.NewResponse(&catalogv1.GetPricesResponse{Prices: out}), nil
}

func (f *fakeCatalog) GetProducts(_ context.Context, req *connect.Request[catalogv1.GetProductsRequest]) (*connect.Response[catalogv1.GetProductsResponse], error) {
	f.calls.Add(1)
	if f.failPrices {
		return nil, connect.NewError(connect.CodeInternal, errors.New("boom"))
	}
	var out []*catalogv1.Product
	for _, id := range req.Msg.GetIds() {
		if id == "known" {
			out = append(out, &catalogv1.Product{Id: id})
		}
	}
	return connect.NewResponse(&catalogv1.GetProductsResponse{Products: out}), nil
}

func (f *fakeCatalog) GetAvailability(ctx context.Context, req *connect.Request[catalogv1.GetAvailabilityRequest]) (*connect.Response[catalogv1.GetAvailabilityResponse], error) {
	f.calls.Add(1)
	select {
	case <-time.After(f.stockWait):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	all := map[string]int32{"a": 7, "b": 0}
	var out []*catalogv1.SkuAvailability
	for _, id := range req.Msg.GetSkuIds() {
		if n, ok := all[id]; ok {
			out = append(out, &catalogv1.SkuAvailability{SkuId: id, AvailableQty: n})
		}
	}
	return connect.NewResponse(&catalogv1.GetAvailabilityResponse{Availability: out}), nil
}

func start(t *testing.T, f *fakeCatalog, timeout time.Duration) *catalog.Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(catalogv1connect.NewCatalogServiceHandler(f))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return catalog.New(srv.Client(), srv.URL, timeout)
}

func TestQuoteJoinsPriceAndStockAndLeavesOutWhatCatalogDoesNotKnow(t *testing.T) {
	f := &fakeCatalog{}
	got, err := start(t, f, time.Second).Quote(context.Background(), []string{"a", "b", "c", "nope"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]model.Quote{
		"a": {Price: 100, Available: 7, Buyable: true, ProductID: "pa"},
		"b": {Price: 200, Available: 0, Buyable: false, ProductID: "pb"},
		"c": {Price: 300, Available: 0, Buyable: true, ProductID: "pc"}, // no stock answer: nothing to sell
	}
	if len(got) != len(want) {
		t.Fatalf("quotes = %v, want %v", got, want)
	}
	for id, q := range want {
		if got[id] != q {
			t.Errorf("%s = %+v, want %+v", id, got[id], q)
		}
	}
	if n := f.calls.Load(); n != 2 {
		t.Errorf("%d catalog calls, want 2 (price and stock)", n)
	}
}

func TestQuoteOfNothingDoesNotCallCatalog(t *testing.T) {
	f := &fakeCatalog{}
	if got, err := start(t, f, time.Second).Quote(context.Background(), nil); err != nil || len(got) != 0 || f.calls.Load() != 0 {
		t.Errorf("Quote(nil) = %v, %v after %d calls", got, err, f.calls.Load())
	}
}

func TestAFailedOrSlowCatalogIsUnavailable(t *testing.T) {
	for name, tc := range map[string]struct {
		f       *fakeCatalog
		timeout time.Duration
	}{
		"an error": {&fakeCatalog{failPrices: true}, time.Second},
		"too slow": {&fakeCatalog{stockWait: 2 * time.Second}, 50 * time.Millisecond},
	} {
		began := time.Now()
		_, err := start(t, tc.f, tc.timeout).Quote(context.Background(), []string{"a"})
		if !errors.Is(err, model.ErrUnavailable) {
			t.Errorf("%s: err = %v, want ErrUnavailable", name, err)
		}
		if time.Since(began) > time.Second {
			t.Errorf("%s: took %v, the deadline did not cut it off", name, time.Since(began))
		}
	}
}

func TestProductExistsIsTrueOnlyForAProductCatalogReturns(t *testing.T) {
	c := start(t, &fakeCatalog{}, time.Second)
	if ok, err := c.ProductExists(context.Background(), "known"); err != nil || !ok {
		t.Errorf("known: %v, %v", ok, err)
	}
	if ok, err := c.ProductExists(context.Background(), "hidden"); err != nil || ok {
		t.Errorf("hidden: %v, %v", ok, err)
	}
	if _, err := start(t, &fakeCatalog{failPrices: true}, time.Second).ProductExists(context.Background(), "known"); !errors.Is(err, model.ErrUnavailable) {
		t.Errorf("a failing catalog: %v, want ErrUnavailable", err)
	}
}
