package cart_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	cartv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1/cartv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/cart"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

// stub is the cart service: it records what each call carried and answers as the test set.
type stub struct {
	cartv1connect.UnimplementedCartServiceHandler
	mu     sync.Mutex
	tokens []string
	req    *cartv1.AddItemRequest
	merge  *cartv1.MergeCartRequest
	change *cartv1.CartChange
	err    error
	block  chan struct{} // when set, AddItem waits for it
}

func (s *stub) seen(h http.Header) {
	s.mu.Lock()
	s.tokens = append(s.tokens, h.Get(authn.UserTokenHeader))
	s.mu.Unlock()
}

func (s *stub) GetCart(_ context.Context, req *connect.Request[cartv1.GetCartRequest]) (*connect.Response[cartv1.GetCartResponse], error) {
	s.seen(req.Header())
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(&cartv1.GetCartResponse{Cart: s.change.GetCart()}), nil
}

func (s *stub) MergeCart(_ context.Context, req *connect.Request[cartv1.MergeCartRequest]) (*connect.Response[cartv1.MergeCartResponse], error) {
	s.seen(req.Header())
	s.merge = req.Msg
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(&cartv1.MergeCartResponse{Cart: oneLine, AlreadyMerged: true, Notes: []*cartv1.MergeNote{
		{SkuId: "s1", Outcome: cartv1.MergeOutcome_MERGE_OUTCOME_CAPPED}, {SkuId: "s2", Outcome: cartv1.MergeOutcome_MERGE_OUTCOME_UNSPECIFIED}}}), nil
}

func (s *stub) ListWishlist(_ context.Context, req *connect.Request[cartv1.ListWishlistRequest]) (*connect.Response[cartv1.ListWishlistResponse], error) {
	s.seen(req.Header())
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(&cartv1.ListWishlistResponse{ProductIds: []string{"p2", "p1"}}), nil
}

func (s *stub) AddWishlist(_ context.Context, req *connect.Request[cartv1.AddWishlistRequest]) (*connect.Response[cartv1.AddWishlistResponse], error) {
	s.seen(req.Header())
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(&cartv1.AddWishlistResponse{}), nil
}

func (s *stub) AddItem(_ context.Context, req *connect.Request[cartv1.AddItemRequest]) (*connect.Response[cartv1.AddItemResponse], error) {
	s.seen(req.Header())
	s.req = req.Msg
	if s.block != nil {
		<-s.block
	}
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(&cartv1.AddItemResponse{Change: s.change}), nil
}

func start(t *testing.T, s *stub, r cart.Resilience) *cart.Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(cartv1connect.NewCartServiceHandler(s))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	r.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	return cart.New(srv.Client(), srv.URL, time.Second, r)
}

var (
	res       = cart.Resilience{MaxInFlight: 10}
	shopper   = session.With(context.Background(), session.Identity{UserID: "u-1", Token: "tok"})
	oneLine   = &cartv1.Cart{Lines: []*cartv1.CartLine{{SkuId: "s1", Qty: 2, UnitPriceSeenVnd: 150, UnitPriceVnd: 160, AvailableQty: 7, Buyable: true, ProductId: "p1"}}}
	anonymous = context.Background()
)

func TestTheVerifiedTokenIsForwardedAndAnAnonymousRequestSendsNone(t *testing.T) {
	s := &stub{change: &cartv1.CartChange{Cart: oneLine}}
	c := start(t, s, res)
	if _, err := c.Cart(shopper); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Cart(anonymous); err != nil {
		t.Fatal(err)
	}
	expired := session.With(context.Background(), session.Identity{Expired: true})
	if _, err := c.Cart(expired); err != nil {
		t.Fatal(err)
	}
	if len(s.tokens) != 3 || s.tokens[0] != "tok" || s.tokens[1] != "" || s.tokens[2] != "" {
		t.Errorf("tokens seen by cart = %q, want [tok, none, none]", s.tokens)
	}
}

func TestACartAndItsLinesAreMappedWithoutAPriceForAForgottenSku(t *testing.T) {
	forgotten := &cartv1.CartLine{SkuId: "s2", Qty: 1, UnitPriceSeenVnd: 80}
	c := start(t, &stub{change: &cartv1.CartChange{Cart: &cartv1.Cart{Lines: append(oneLine.Lines, forgotten)}}}, res)
	got, err := c.Cart(shopper)
	if err != nil || len(got.Lines) != 2 {
		t.Fatalf("Cart = %+v, %v", got, err)
	}
	l := got.Lines[0]
	if l.SkuID != "s1" || l.Qty != 2 || l.UnitPriceSeen != 150 || l.UnitPrice == nil || *l.UnitPrice != 160 || l.AvailableQty != 7 || !l.Buyable || l.ProductID != "p1" {
		t.Errorf("line = %+v", l)
	}
	if f := got.Lines[1]; f.UnitPrice != nil || f.Buyable || f.ProductID != "" {
		t.Errorf("forgotten line = %+v, want no price, not buyable, no product", f)
	}
}

func TestEveryRefusalBecomesOneUserErrorWithItsDetail(t *testing.T) {
	for _, tc := range []struct {
		refusal cartv1.Refusal
		want    model.CartUserErrorCode
		field   string
		price   int64
		avail   int
	}{
		{cartv1.Refusal_REFUSAL_PRICE_CHANGED, model.CartUserErrorCodePriceChanged, "expectedUnitPrice", 160, 0},
		{cartv1.Refusal_REFUSAL_OUT_OF_STOCK, model.CartUserErrorCodeOutOfStock, "qty", 0, 3},
		{cartv1.Refusal_REFUSAL_SKU_UNAVAILABLE, model.CartUserErrorCodeSkuUnavailable, "skuId", 0, 0},
		{cartv1.Refusal_REFUSAL_LIMIT_REACHED, model.CartUserErrorCodeLimitReached, "", 0, 0},
	} {
		c := start(t, &stub{change: &cartv1.CartChange{Cart: oneLine, Refusal: tc.refusal, CurrentPriceVnd: 160, AvailableQty: 3}}, res)
		p, err := c.AddItem(shopper, "s1", 1, 150)
		if err != nil || len(p.UserErrors) != 1 || len(p.Cart.Lines) != 1 {
			t.Fatalf("%v: %+v, %v", tc.refusal, p, err)
		}
		e := p.UserErrors[0]
		if e.Code != tc.want || e.Message == "" || (tc.field == "") != (len(e.Field) == 0) || (tc.field != "" && e.Field[0] != tc.field) {
			t.Errorf("%v: user error = %+v", tc.refusal, e)
		}
		if (tc.price != 0) != (e.CurrentPrice != nil) || (tc.price != 0 && *e.CurrentPrice != tc.price) || (tc.avail != 0) != (e.AvailableQty != nil) {
			t.Errorf("%v: detail = %+v", tc.refusal, e)
		}
	}
	c := start(t, &stub{change: &cartv1.CartChange{Cart: oneLine}}, res)
	if p, err := c.AddItem(shopper, "s1", 1, 150); err != nil || p.UserErrors == nil || len(p.UserErrors) != 0 {
		t.Errorf("a success has an empty, non-null userErrors: %+v, %v", p, err)
	}
}

func TestQuantitiesOutsideTheRangeNeverReachCart(t *testing.T) {
	s := &stub{change: &cartv1.CartChange{Cart: oneLine}}
	c := start(t, s, res)
	for _, qty := range []int{0, -1, 100, 1 << 40} {
		if _, err := c.AddItem(shopper, "s1", qty, 150); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("qty %d: %v, want ErrInvalidArgument", qty, err)
		}
	}
	if len(s.tokens) != 0 {
		t.Errorf("%d calls reached cart", len(s.tokens))
	}
	if _, err := c.AddItem(shopper, "s1", 99, 150); err != nil || s.req.GetQty() != 99 || s.req.GetExpectedUnitPriceVnd() != 150 || s.req.GetSkuId() != "s1" {
		t.Errorf("a valid call: %v, request %v", err, s.req)
	}
}

func TestCartAnswersMapToTheModelsErrors(t *testing.T) {
	for code, want := range map[connect.Code]error{
		connect.CodeInvalidArgument: model.ErrInvalidArgument,
		connect.CodeNotFound:        model.ErrNotFound,
		connect.CodeUnauthenticated: model.ErrTokenExpired,
		connect.CodeUnavailable:     model.ErrUnavailable,
		connect.CodeInternal:        model.ErrUnavailable,
	} {
		c := start(t, &stub{err: connect.NewError(code, errors.New("boom"))}, res)
		if _, err := c.AddItem(shopper, "s1", 1, 150); !errors.Is(err, want) {
			t.Errorf("%v → %v, want %v", code, err, want)
		}
	}
}

func TestAFullBulkheadFailsAtOnceAndNeverQueues(t *testing.T) {
	s := &stub{change: &cartv1.CartChange{Cart: oneLine}, block: make(chan struct{})}
	c := start(t, s, cart.Resilience{MaxInFlight: 1})
	done := make(chan error, 1)
	go func() { _, err := c.AddItem(shopper, "s1", 1, 150); done <- err }()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		s.mu.Lock()
		n := len(s.tokens)
		s.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first call never reached cart")
		}
	}
	if _, err := c.AddItem(shopper, "s1", 1, 150); !errors.Is(err, model.ErrShed) {
		t.Errorf("second call: %v, want ErrShed", err)
	}
	close(s.block)
	if err := <-done; err != nil {
		t.Errorf("first call: %v", err)
	}
}

func TestAnOpenBreakerShedsWithoutCallingCart(t *testing.T) {
	s := &stub{err: connect.NewError(connect.CodeUnavailable, errors.New("down"))}
	c := start(t, s, cart.Resilience{MaxInFlight: 10, OpenFor: time.Minute})
	for range 10 { // ten judged calls, all failed: it opens
		_, _ = c.AddItem(shopper, "s1", 1, 150)
	}
	before := len(s.tokens)
	if _, err := c.AddItem(shopper, "s1", 1, 150); !errors.Is(err, model.ErrShed) || len(s.tokens) != before {
		t.Errorf("after the breaker opened: %v, %d new calls", err, len(s.tokens)-before)
	}
}

func TestACallerWhoLeftIsNotCartsFaultAndDoesNotOpenTheBreaker(t *testing.T) {
	s := &stub{change: &cartv1.CartChange{Cart: oneLine}, block: make(chan struct{})}
	defer close(s.block)
	c := start(t, s, cart.Resilience{MaxInFlight: 20, OpenFor: time.Minute})
	for range 12 {
		ctx, cancel := context.WithCancel(shopper)
		cancel()
		_, _ = c.AddItem(ctx, "s1", 1, 150)
	}
	s.block = nil
	if _, err := c.AddItem(shopper, "s1", 1, 150); errors.Is(err, model.ErrShed) {
		t.Errorf("canceled callers opened the breaker: %v", err)
	}
}

func TestMergeCartSendsTheGuestLinesAndMapsTheNotes(t *testing.T) {
	s := &stub{}
	c := start(t, s, res)
	p, err := c.MergeCart(shopper, "g1", []*model.GuestCartLineInput{{SkuID: "s1", Qty: 2, UnitPriceSeen: 150}})
	if err != nil {
		t.Fatal(err)
	}
	if s.merge.GetGuestCartId() != "g1" || len(s.merge.GetLines()) != 1 || s.merge.GetLines()[0].GetQty() != 2 || s.merge.GetLines()[0].GetUnitPriceSeenVnd() != 150 {
		t.Errorf("cart got %v", s.merge)
	}
	if !p.AlreadyMerged || len(p.Cart.Lines) != 1 || len(p.Notes) != 1 || p.Notes[0].Outcome != model.MergeOutcomeCapped || p.Notes[0].SkuID != "s1" {
		t.Errorf("payload = %+v, want the capped note only (an outcome this gateway does not know is left out)", p)
	}
}

func TestAMergeOfTooManyLinesNeverReachesCartAndABadQuantityIsLeftToCart(t *testing.T) {
	s := &stub{}
	c := start(t, s, res)
	many := make([]*model.GuestCartLineInput, 101)
	for i := range many {
		many[i] = &model.GuestCartLineInput{SkuID: "s", Qty: 1, UnitPriceSeen: 1}
	}
	if _, err := c.MergeCart(shopper, "g1", many); !errors.Is(err, model.ErrInvalidArgument) || s.merge != nil {
		t.Errorf("101 lines: %v, reached cart: %v", err, s.merge != nil)
	}
	// A stale line must not stop the others: its quantity goes as 0 and cart answers with a note.
	if _, err := c.MergeCart(shopper, "g1", []*model.GuestCartLineInput{{SkuID: "s", Qty: 1 << 40, UnitPriceSeen: 1}, {SkuID: "t", Qty: 3, UnitPriceSeen: 1}}); err != nil {
		t.Fatal(err)
	}
	if l := s.merge.GetLines(); len(l) != 2 || l[0].GetQty() != 0 || l[1].GetQty() != 3 {
		t.Errorf("lines sent = %v, want [qty 0, qty 3]", l)
	}
}

// A refused service token is a deployment fault, never "the shopper's token expired".
func TestARefusedServiceTokenIsUnavailableNotAnExpiredToken(t *testing.T) {
	refused := connect.NewError(connect.CodeUnauthenticated, errors.New("service token refused"))
	refused.Meta().Set(authn.RefusedHeader, "refused")
	c := start(t, &stub{err: refused}, res)
	if _, err := c.Cart(shopper); !errors.Is(err, model.ErrUnavailable) || errors.Is(err, model.ErrTokenExpired) {
		t.Errorf("err = %v, want ErrUnavailable and not ErrTokenExpired", err)
	}
}

func TestWishlistCallsForwardTheTokenAndAFullListIsLimitReached(t *testing.T) {
	s := &stub{}
	c := start(t, s, res)
	if ids, err := c.Wishlist(shopper); err != nil || len(ids) != 2 || ids[0] != "p2" {
		t.Errorf("Wishlist = %v, %v", ids, err)
	}
	if err := c.AddWishlist(shopper, "p1"); err != nil || s.tokens[len(s.tokens)-1] != "tok" {
		t.Errorf("AddWishlist: %v, tokens %q", err, s.tokens)
	}
	s.err = connect.NewError(connect.CodeFailedPrecondition, errors.New("limit reached"))
	if err := c.AddWishlist(shopper, "p9"); !errors.Is(err, model.ErrLimitReached) {
		t.Errorf("a full list: %v, want ErrLimitReached", err)
	}
}
