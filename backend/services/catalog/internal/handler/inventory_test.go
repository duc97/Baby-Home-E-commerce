package handler_test

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// The stock calls the fake records, so a test can tell "reached the service" from "stopped at the door".
func (f *fakeCatalog) Reserve(_ context.Context, orderID string, lines []model.StockLine) error {
	f.stock = append(f.stock, fmt.Sprint("reserve ", orderID, lines))
	return f.err
}
func (f *fakeCatalog) Release(_ context.Context, id string) error { return f.op("release", id) }
func (f *fakeCatalog) Commit(_ context.Context, id string) error  { return f.op("commit", id) }
func (f *fakeCatalog) Restock(_ context.Context, id string) error { return f.op("restock", id) }
func (f *fakeCatalog) ScheduleFlashSale(_ context.Context, id string, _ []model.FlashPrice, _, _ time.Time) error {
	return f.op("schedule", id)
}
func (f *fakeCatalog) EndFlashSale(_ context.Context, id, _ string) error { return f.op("end", id) }
func (f *fakeCatalog) op(name, id string) error {
	f.stock = append(f.stock, name+" "+id)
	return f.err
}

func TestStockErrorsMapToOneCodeEach(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code connect.Code
		msg  string
	}{
		{fmt.Errorf("reserve: %w", model.ErrOutOfStock), connect.CodeFailedPrecondition, "out of stock"},
		{fmt.Errorf("commit: %w", model.ErrReservationExpired), connect.CodeAborted, "reservation expired"},
		{fmt.Errorf("commit: %w", model.ErrRetryable), connect.CodeUnavailable, "retry"},
		{fmt.Errorf("restock: %w", model.ErrNotFound), connect.CodeNotFound, "not found"},
		{fmt.Errorf("%w: quantity 0", model.ErrInvalidArgument), connect.CodeInvalidArgument, "quantity"},
	} {
		c, _ := client(t, &fakeCatalog{err: tc.err})
		_, err := c.Commit(context.Background(), connect.NewRequest(&catalogv1.CommitRequest{OrderId: "o"}))
		var ce *connect.Error
		if !errors.As(err, &ce) || ce.Code() != tc.code || !strings.Contains(ce.Message(), tc.msg) {
			t.Errorf("%v → %v, want %v %q", tc.err, err, tc.code, tc.msg)
		}
	}
}

func TestEveryProcedureHasAnAllowEntry(t *testing.T) {
	procs := authn.Procedures(catalogv1.File_catalog_v1_catalog_proto.Services().ByName("CatalogService"))
	if len(procs) < 13 {
		t.Fatalf("only %d procedures found: the descriptor walk is broken", len(procs))
	}
	for _, p := range procs {
		if len(handler.Allow[p]) == 0 {
			t.Errorf("%s has no allow-list entry: it would be refused to everyone", p)
		}
	}
	admin := authn.Procedures(catalogv1.File_catalog_v1_admin_proto.Services().ByName("CatalogAdminService"))
	if len(admin) < 7 {
		t.Fatalf("only %d admin procedures found: the descriptor walk is broken", len(admin))
	}
	for _, p := range admin { // the staff writes are the gateway's alone: not order, not a shopper-facing reader
		if got := handler.Allow[p]; len(got) != 1 || got[0] != "gateway" {
			t.Errorf("%s: %v, want gateway only", p, got)
		}
	}
	reviewFile := catalogv1.File_catalog_v1_review_proto.Services()
	reviews := authn.Procedures(reviewFile.ByName("ReviewService"))
	reviews = append(reviews, authn.Procedures(reviewFile.ByName("ReviewReadService"))...)
	reviews = append(reviews, authn.Procedures(reviewFile.ByName("ReviewAdminService"))...)
	for _, p := range reviews { // the shopper's reviews: the gateway's alone, for the shopper whose token it forwards
		if got := handler.Allow[p]; len(got) != 1 || got[0] != "gateway" {
			t.Errorf("%s: %v, want gateway only", p, got)
		}
	}
	if len(reviews) != 5 || len(handler.Allow) != len(procs)+len(admin)+len(reviews) {
		t.Errorf("%d entries for %d procedures: one names a procedure that does not exist", len(handler.Allow), len(procs)+len(admin)+len(reviews))
	}
	for _, p := range procs[len(procs)-6:] {
		if got := handler.Allow[p]; len(got) != 1 || got[0] != "order" {
			t.Errorf("%s: %v, want order only", p, got)
		}
	}
}

func TestStockCallsNeedOrdersServiceToken(t *testing.T) {
	seed := func(b byte) string { return hex.EncodeToString([]byte(strings.Repeat(string([]byte{b}), 32))) }
	order, _ := authn.NewServiceSigner("order", seed(2))
	gateway, _ := authn.NewServiceSigner("gateway", seed(1))
	pub := func(s string) string { // the public half, as vault.sh derives it
		k, _ := authn.PublicKeyHex(s)
		return k
	}
	ic, err := authn.NewServiceVerifier("catalog", "gateway:"+pub(seed(1))+"\norder:"+pub(seed(2)), handler.Allow, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeCatalog{}
	path, h := catalogv1connect.NewCatalogServiceHandler(handler.NewCatalogServer(fake, slog.New(slog.NewTextHandler(io.Discard, nil))), connect.WithInterceptors(ic))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	reserve := func(ics ...connect.Interceptor) error {
		c := catalogv1connect.NewCatalogServiceClient(srv.Client(), srv.URL, connect.WithInterceptors(ics...))
		_, err := c.Reserve(context.Background(), connect.NewRequest(&catalogv1.ReserveRequest{
			OrderId: "0190a5a0-0000-7000-8000-000000000001", Lines: []*catalogv1.StockLine{{SkuId: "s1", Qty: 2}},
		}))
		return err
	}

	if got := connect.CodeOf(reserve()); got != connect.CodeUnauthenticated {
		t.Errorf("no token: %v", got)
	}
	if got := connect.CodeOf(reserve(gateway.To("catalog"))); got != connect.CodePermissionDenied {
		t.Errorf("gateway token: %v", got)
	}
	if got := connect.CodeOf(reserve(order.To("user"))); got != connect.CodeUnauthenticated {
		t.Errorf("a token for user: %v", got)
	}
	if len(fake.stock) != 0 {
		t.Fatalf("a refused call reached the service: %v", fake.stock)
	}
	if err := reserve(order.To("catalog")); err != nil {
		t.Fatalf("order: %v", err)
	}
	if len(fake.stock) != 1 || !strings.Contains(fake.stock[0], "reserve 0190a5a0-0000-7000-8000-000000000001") || !strings.Contains(fake.stock[0], "{s1 2}") {
		t.Errorf("service saw %v", fake.stock)
	}
}

// cart asks for prices, stock and whether a product exists (wishlist), and for nothing else (B5).
func TestCartMayOnlyReadPricesAvailabilityAndProducts(t *testing.T) {
	for p, callers := range handler.Allow {
		got := slices.Contains(callers, "cart")
		want := p == catalogv1connect.CatalogServiceGetPricesProcedure || p == catalogv1connect.CatalogServiceGetAvailabilityProcedure || p == catalogv1connect.CatalogServiceGetProductsProcedure
		if got != want {
			t.Errorf("%s: cart allowed = %v, want %v", p, got, want)
		}
	}
}
