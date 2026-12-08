package main

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	cartv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1/cartv1connect"
)

// cartStub is the cart service as the gateway's cart calls see it: like the real one it verifies
// X-User-Token with user's keys, and records the user each call acted for.
type cartStub struct {
	cartv1connect.UnimplementedCartServiceHandler
	issuer *authn.Issuer

	mu     sync.Mutex
	users  []string
	merged map[string]bool
}

func (c *cartStub) enter(h http.Header) error {
	id, _, r := c.issuer.Verify(h.Get(authn.UserTokenHeader))
	c.mu.Lock()
	c.users = append(c.users, id)
	c.mu.Unlock()
	if r != authn.Valid {
		return connect.NewError(connect.CodeUnauthenticated, nil)
	}
	return nil
}

func (c *cartStub) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.users)
}

var aCart = &cartv1.Cart{Lines: []*cartv1.CartLine{{SkuId: "0197e4c2-0000-7000-8000-00000000a001", Qty: 2, UnitPriceSeenVnd: 150000, UnitPriceVnd: 160000, AvailableQty: 5, Buyable: true}}}

func (c *cartStub) GetCart(_ context.Context, r *connect.Request[cartv1.GetCartRequest]) (*connect.Response[cartv1.GetCartResponse], error) {
	if err := c.enter(r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&cartv1.GetCartResponse{Cart: aCart}), nil
}

func (c *cartStub) AddItem(_ context.Context, r *connect.Request[cartv1.AddItemRequest]) (*connect.Response[cartv1.AddItemResponse], error) {
	if err := c.enter(r.Header()); err != nil {
		return nil, err
	}
	ch := &cartv1.CartChange{Cart: aCart}
	if r.Msg.GetExpectedUnitPriceVnd() != 160000 {
		ch.Refusal, ch.CurrentPriceVnd = cartv1.Refusal_REFUSAL_PRICE_CHANGED, 160000
	}
	return connect.NewResponse(&cartv1.AddItemResponse{Change: ch}), nil
}

func (c *cartStub) MergeCart(_ context.Context, r *connect.Request[cartv1.MergeCartRequest]) (*connect.Response[cartv1.MergeCartResponse], error) {
	if err := c.enter(r.Header()); err != nil {
		return nil, err
	}
	c.mu.Lock()
	again := c.merged[r.Msg.GetGuestCartId()]
	if c.merged == nil {
		c.merged = map[string]bool{}
	}
	c.merged[r.Msg.GetGuestCartId()] = true
	c.mu.Unlock()
	return connect.NewResponse(&cartv1.MergeCartResponse{Cart: aCart, AlreadyMerged: again}), nil
}

const (
	sku         = "0197e4c2-0000-7000-8000-00000000a001"
	addToCartQL = `mutation($p: Int64!) { addToCart(skuId: "` + sku + `", qty: 1, expectedUnitPrice: $p) { cart { lines { skuId qty } } userErrors { code currentPrice } } }`
)

func TestTheCartActsForTheShopperOfTheTokenAndNobodyElse(t *testing.T) {
	g := startProfileGW(t, "dev")
	access := g.token(t, "u-7", "sid-1")
	goodCSRF, _ := g.csrf.Issue("sid-1")

	// A browser's mutation needs the CSRF header, like every other one; a bare cookie is refused before cart is asked.
	before := g.cart.calls()
	if resp, _ := g.do(t, addToCartQL, map[string]any{"p": 160000}, browser(access, goodCSRF, false)); resp.StatusCode != http.StatusForbidden || g.cart.calls() != before {
		t.Errorf("without the CSRF header: %d, %d cart calls", resp.StatusCode, g.cart.calls()-before)
	}
	// Anonymous: refused at the gateway, never reaching cart.
	if _, r := g.do(t, addToCartQL, map[string]any{"p": 160000}); r.code() != "UNAUTHENTICATED" || g.cart.calls() != before {
		t.Errorf("anonymous: %+v, %d cart calls", r.Errors, g.cart.calls()-before)
	}

	_, r := g.do(t, addToCartQL, map[string]any{"p": 160000}, browser(access, goodCSRF, true))
	if len(r.Errors) != 0 || !strings.Contains(string(r.Data["addToCart"]), `"qty":2`) || strings.Contains(string(r.Data["addToCart"]), "PRICE_CHANGED") {
		t.Fatalf("addToCart = %+v %s", r.Errors, r.Data["addToCart"])
	}
	if g.cart.users[len(g.cart.users)-1] != "u-7" {
		t.Errorf("cart acted for %q, want the token's user", g.cart.users)
	}

	// A stale price is data with the cart, not an error.
	_, r = g.do(t, addToCartQL, map[string]any{"p": 150000}, bearer(access))
	if len(r.Errors) != 0 || !strings.Contains(string(r.Data["addToCart"]), `"code":"PRICE_CHANGED"`) || !strings.Contains(string(r.Data["addToCart"]), `"currentPrice":160000`) {
		t.Errorf("a stale price: %+v %s", r.Errors, r.Data["addToCart"])
	}

	// The cart through the viewer.
	_, r = g.do(t, `{ viewer { cart { lines { skuId qty unitPriceSeen unitPrice availableQty buyable } } } }`, nil, bearer(access))
	if len(r.Errors) != 0 || !strings.Contains(string(r.Data["viewer"]), `"unitPrice":160000`) {
		t.Errorf("viewer.cart = %+v %s", r.Errors, r.Data["viewer"])
	}
}

func TestAGuestCartMergesThroughTheGatewayAndTwiceIsSafe(t *testing.T) {
	g := startProfileGW(t, "dev")
	access := g.token(t, "u-8", "sid-1")
	const q = `mutation($lines: [GuestCartLineInput!]!) { mergeCart(guestCartId: "0197e4c2-0000-7000-8000-00000000c0de", lines: $lines) { alreadyMerged cart { lines { skuId } } } }`
	vars := map[string]any{"lines": []map[string]any{{"skuId": sku, "qty": 2, "unitPriceSeen": 150000}}}
	for i, want := range []string{`"alreadyMerged":false`, `"alreadyMerged":true`} {
		if _, r := g.do(t, q, vars, bearer(access)); len(r.Errors) != 0 || !strings.Contains(string(r.Data["mergeCart"]), want) {
			t.Errorf("merge %d: %+v %s, want %s", i, r.Errors, r.Data["mergeCart"], want)
		}
	}
	if _, r := g.do(t, q, vars); r.code() != "UNAUTHENTICATED" {
		t.Errorf("anonymous: %+v", r.Errors)
	}
}
