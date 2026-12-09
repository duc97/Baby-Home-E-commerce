package graph_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

// fakeCarts counts calls and answers with what the test set.
type fakeCarts struct {
	calls   int
	cart    *model.Cart
	payload *model.CartPayload
	merge   *model.MergeCartPayload
	ids     []string
	err     error
	gotQty  int
	gotSKU  string
	gotWant int64
}

func (f *fakeCarts) Cart(context.Context) (*model.Cart, error) { f.calls++; return f.cart, f.err }

func (f *fakeCarts) AddItem(_ context.Context, sku string, qty int, want int64) (*model.CartPayload, error) {
	f.calls, f.gotSKU, f.gotQty, f.gotWant = f.calls+1, sku, qty, want
	return f.payload, f.err
}

func (f *fakeCarts) SetItemQty(ctx context.Context, sku string, qty int, want int64) (*model.CartPayload, error) {
	return f.AddItem(ctx, sku, qty, want)
}

func (f *fakeCarts) MergeCart(_ context.Context, guest string, lines []*model.GuestCartLineInput) (*model.MergeCartPayload, error) {
	f.calls, f.gotSKU, f.gotQty = f.calls+1, guest, len(lines)
	return f.merge, f.err
}

func (f *fakeCarts) Wishlist(context.Context) ([]string, error) { f.calls++; return f.ids, f.err }

func (f *fakeCarts) AddWishlist(_ context.Context, id string) error {
	f.calls, f.gotSKU = f.calls+1, id
	return f.err
}

func (f *fakeCarts) RemoveWishlist(ctx context.Context, id string) error {
	return f.AddWishlist(ctx, id)
}

func (f *fakeCarts) RemoveItem(ctx context.Context, sku string) (*model.CartPayload, error) {
	return f.AddItem(ctx, sku, 0, 0)
}

func cartServer(c *fakeCarts, cat *fake, id session.Identity) func(t *testing.T, query string) response {
	srv := handler.New(graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{Catalog: cat, Carts: c, Flags: cat}, Complexity: graph.Complexity()}))
	srv.AddTransport(transport.POST{})
	graph.Limit(srv)
	srv.AroundOperations(graph.Loaders(cat))
	srv.SetErrorPresenter(graph.PresentError(slog.New(slog.NewTextHandler(io.Discard, nil))))
	return func(t *testing.T, query string) response {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"query": query})
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body)).WithContext(session.With(context.Background(), id))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		raw, _ := io.ReadAll(rec.Result().Body)
		var r response
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		return r
	}
}

const addToCart = `mutation { addToCart(skuId: "s1", qty: 2, expectedUnitPrice: 150000) { cart { lines { skuId } } userErrors { code field message currentPrice availableQty } } }`

func TestOnlyASignedInShopperReachesTheCartService(t *testing.T) {
	for name, tc := range map[string]struct {
		id   session.Identity
		want any
	}{
		"anonymous":   {session.Identity{}, "UNAUTHENTICATED"},
		"expired":     {session.Identity{Expired: true}, "UNAUTHENTICATED"},
		"no keys yet": {session.Identity{Unavailable: true}, "UNAVAILABLE"},
		"signed in":   {signedIn, nil},
	} {
		c := &fakeCarts{payload: &model.CartPayload{Cart: &model.Cart{Lines: []*model.CartLine{}}, UserErrors: []*model.CartUserError{}}}
		r := cartServer(c, &fake{}, tc.id)(t, addToCart)
		if code(r) != tc.want || (c.calls == 1) != (tc.want == nil) {
			t.Errorf("%s: errors %+v, %d cart calls", name, r.Errors, c.calls)
		}
	}
}

func TestArgumentsReachCartAsTheyWereSent(t *testing.T) {
	c := &fakeCarts{payload: &model.CartPayload{Cart: &model.Cart{Lines: []*model.CartLine{}}, UserErrors: []*model.CartUserError{}}}
	if r := cartServer(c, &fake{}, signedIn)(t, addToCart); len(r.Errors) != 0 {
		t.Fatal(r.Errors)
	}
	if c.gotSKU != "s1" || c.gotQty != 2 || c.gotWant != 150000 {
		t.Errorf("cart got sku %q qty %d price %d", c.gotSKU, c.gotQty, c.gotWant)
	}
}

func TestARefusalIsDataWithTheCartNotAnError(t *testing.T) {
	price, n := int64(160000), 3
	c := &fakeCarts{payload: &model.CartPayload{
		Cart: &model.Cart{Lines: []*model.CartLine{{SkuID: "s1"}}},
		UserErrors: []*model.CartUserError{
			{Code: model.CartUserErrorCodePriceChanged, Field: []string{"expectedUnitPrice"}, Message: "the price changed", CurrentPrice: &price},
			{Code: model.CartUserErrorCodeOutOfStock, Field: []string{"qty"}, Message: "not enough in stock", AvailableQty: &n},
		},
	}}
	r := cartServer(c, &fake{}, signedIn)(t, addToCart)
	if len(r.Errors) != 0 {
		t.Fatalf("a refusal must not be a GraphQL error: %+v", r.Errors)
	}
	var p struct {
		Cart       struct{ Lines []struct{ SkuID string } }
		UserErrors []struct {
			Code         string
			Field        []string
			CurrentPrice *int64
			AvailableQty *int
		}
	}
	if err := json.Unmarshal(r.Data["addToCart"], &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Cart.Lines) != 1 || len(p.UserErrors) != 2 || p.UserErrors[0].Code != "PRICE_CHANGED" || *p.UserErrors[0].CurrentPrice != 160000 ||
		p.UserErrors[1].Code != "OUT_OF_STOCK" || *p.UserErrors[1].AvailableQty != 3 || p.UserErrors[1].Field[0] != "qty" {
		t.Errorf("payload = %+v", p)
	}
}

func TestCartServiceErrorsKeepTheirCodes(t *testing.T) {
	for err, want := range map[error]string{
		model.ErrNotFound:        "NOT_FOUND",
		model.ErrInvalidArgument: "BAD_USER_INPUT",
		model.ErrTokenExpired:    "UNAUTHENTICATED",
		model.ErrShed:            "SERVICE_UNAVAILABLE",
		model.ErrUnavailable:     "SERVICE_UNAVAILABLE",
	} {
		r := cartServer(&fakeCarts{err: err}, &fake{}, signedIn)(t, addToCart)
		if code(r) != want {
			t.Errorf("%v → %v, want %s", err, code(r), want)
		}
	}
}

func TestViewerCartLinesLoadTheirProductsInOneBatch(t *testing.T) {
	price := int64(160000)
	c := &fakeCarts{cart: &model.Cart{Lines: []*model.CartLine{
		{SkuID: "s1", ProductID: "p1", Qty: 2, UnitPriceSeen: 150000, UnitPrice: &price, AvailableQty: 7, Buyable: true},
		{SkuID: "s2", ProductID: "p1", Qty: 1, UnitPriceSeen: 80000, AvailableQty: 7, Buyable: true},
		{SkuID: "s9", Qty: 1, UnitPriceSeen: 50000}, // catalog forgot it: no product, no price
	}}}
	cat := &fake{product: formula}
	r := cartServer(c, cat, signedIn)(t, `{ viewer { cart { lines { skuId qty unitPriceSeen unitPrice availableQty buyable product(locale: EN) { id name skus { id } } } } } }`)
	if len(r.Errors) != 0 {
		t.Fatal(r.Errors)
	}
	var v struct {
		Cart struct {
			Lines []struct {
				SkuID     string
				UnitPrice *int64
				Product   *struct{ ID string }
			}
		}
	}
	if err := json.Unmarshal(r.Data["viewer"], &v); err != nil {
		t.Fatal(err)
	}
	lines := v.Cart.Lines
	if len(lines) != 3 || lines[0].UnitPrice == nil || *lines[0].UnitPrice != 160000 || lines[1].UnitPrice != nil || lines[2].UnitPrice != nil {
		t.Errorf("lines = %+v", lines)
	}
	if lines[0].Product == nil || lines[0].Product.ID != "p1" || lines[1].Product == nil || lines[2].Product != nil {
		t.Errorf("products = %+v", lines)
	}
	if len(cat.productIDs) != 1 || len(cat.productIDs[0]) != 1 {
		t.Errorf("catalog batches = %v, want one call for the one product", cat.productIDs)
	}
}

func TestACartWithoutProductsMakesNoCatalogCall(t *testing.T) {
	c := &fakeCarts{cart: &model.Cart{Lines: []*model.CartLine{{SkuID: "s1", ProductID: "p1", Qty: 1}}}}
	cat := &fake{product: formula}
	if r := cartServer(c, cat, signedIn)(t, `{ viewer { cart { lines { skuId qty } } } }`); len(r.Errors) != 0 {
		t.Fatal(r.Errors)
	}
	if len(cat.productIDs) != 0 {
		t.Errorf("catalog asked %v for fields nobody selected", cat.productIDs)
	}
}

func TestAnAnonymousViewerNeverAsksCartForTheCart(t *testing.T) {
	c := &fakeCarts{cart: &model.Cart{}}
	r := cartServer(c, &fake{}, session.Identity{})(t, `{ viewer { cart { lines { skuId } } } }`)
	if len(r.Errors) != 0 || string(r.Data["viewer"]) != "null" || c.calls != 0 {
		t.Errorf("viewer = %s, errors %+v, %d cart calls", r.Data["viewer"], r.Errors, c.calls)
	}
}

func TestAFullCartWithProductsIsWithinTheComplexityLimit(t *testing.T) {
	lines := make([]*model.CartLine, 50)
	for i := range lines {
		lines[i] = &model.CartLine{SkuID: "s", ProductID: "p1", Qty: 1}
	}
	c := &fakeCarts{cart: &model.Cart{Lines: lines}}
	q := `{ viewer { cart { lines { skuId qty unitPriceSeen unitPrice availableQty buyable product(locale: VI) { id name slug listingPrice skus { id variantLabel isActive } } } } } }`
	if r := cartServer(c, &fake{product: formula}, signedIn)(t, q); len(r.Errors) != 0 {
		t.Errorf("the cart page's own query is refused: %+v", r.Errors)
	}
}

// Every alias of viewer.cart is a cart call and a catalog call, so the operation asks once however many there are.
func TestAliasedCartFieldsAskCartOnceAndAreStillPricedByComplexity(t *testing.T) {
	c := &fakeCarts{cart: &model.Cart{Lines: []*model.CartLine{{SkuID: "s", Qty: 1}}}}
	r := cartServer(c, &fake{}, signedIn)(t, `{ viewer { a: cart { lines { skuId } } b: cart { lines { skuId } } c: cart { lines { skuId } } } }`)
	if len(r.Errors) != 0 || c.calls != 1 {
		t.Errorf("errors %+v, %d cart calls for three aliases, want 1", r.Errors, c.calls)
	}
	var many strings.Builder
	many.WriteString("{ viewer {")
	for i := range 30 {
		fmt.Fprintf(&many, " c%d: cart { lines { skuId product(locale: EN) { id skus { id } } } }", i)
	}
	many.WriteString(" } }")
	if r := cartServer(&fakeCarts{cart: &model.Cart{}}, &fake{}, signedIn)(t, many.String()); code(r) != "COMPLEXITY_LIMIT_EXCEEDED" {
		t.Errorf("thirty aliases of a full cart: %+v, want COMPLEXITY_LIMIT_EXCEEDED", r.Errors)
	}
}

func TestMergeCartReachesCartForASignedInShopperOnly(t *testing.T) {
	const q = `mutation { mergeCart(guestCartId: "g1", lines: [{skuId: "s1", qty: 2, unitPriceSeen: 150000}]) { alreadyMerged notes { skuId outcome } cart { lines { skuId } } } }`
	c := &fakeCarts{merge: &model.MergeCartPayload{Cart: &model.Cart{Lines: []*model.CartLine{}}, AlreadyMerged: true,
		Notes: []*model.MergeNote{{SkuID: "s1", Outcome: model.MergeOutcomeCapped}}}}
	r := cartServer(c, &fake{}, signedIn)(t, q)
	if len(r.Errors) != 0 || c.calls != 1 || c.gotSKU != "g1" || c.gotQty != 1 || !strings.Contains(string(r.Data["mergeCart"]), `"outcome":"CAPPED"`) || !strings.Contains(string(r.Data["mergeCart"]), `"alreadyMerged":true`) {
		t.Errorf("signed in: %+v %s, %d calls, guest %q with %d lines", r.Errors, r.Data["mergeCart"], c.calls, c.gotSKU, c.gotQty)
	}
	anon := &fakeCarts{}
	if r := cartServer(anon, &fake{}, session.Identity{})(t, q); code(r) != "UNAUTHENTICATED" || anon.calls != 0 {
		t.Errorf("anonymous: %+v, %d calls", r.Errors, anon.calls)
	}
}

func TestTheWishlistIsOneCatalogCallAndLeavesOutAHiddenProduct(t *testing.T) {
	c := &fakeCarts{ids: []string{"p1", "p2", "p3"}}
	cat := &fake{product: formula, gone: "p2"}
	r := cartServer(c, cat, signedIn)(t, `{ viewer { wishlist(locale: EN) { id name } } }`)
	if len(r.Errors) != 0 {
		t.Fatal(r.Errors)
	}
	var v struct{ Wishlist []struct{ ID string } }
	if err := json.Unmarshal(r.Data["viewer"], &v); err != nil || len(v.Wishlist) != 2 {
		t.Errorf("wishlist = %s, %v; want the two visible products", r.Data["viewer"], err)
	}
	if len(cat.productIDs) != 1 || len(cat.productIDs[0]) != 3 {
		t.Errorf("catalog batches = %v, want one call for all three", cat.productIDs)
	}
}

func TestWishlistMutationsNeedASignedInShopperAndKeepCartsCodes(t *testing.T) {
	const add = `mutation { addToWishlist(productId: "p1") { productId inWishlist userErrors { code } } }`
	c := &fakeCarts{}
	if r := cartServer(c, &fake{}, signedIn)(t, add); len(r.Errors) != 0 || c.gotSKU != "p1" || string(r.Data["addToWishlist"]) != `{"productId":"p1","inWishlist":true,"userErrors":[]}` {
		t.Errorf("signed in: %+v %s, product %q", r.Errors, r.Data["addToWishlist"], c.gotSKU)
	}
	anon := &fakeCarts{}
	if r := cartServer(anon, &fake{}, session.Identity{})(t, `mutation { removeFromWishlist(productId: "p1") { inWishlist } }`); code(r) != "UNAUTHENTICATED" || anon.calls != 0 {
		t.Errorf("anonymous: %+v, %d calls", r.Errors, anon.calls)
	}
	if r := cartServer(&fakeCarts{err: model.ErrLimitReached}, &fake{}, signedIn)(t, add); len(r.Errors) != 0 ||
		string(r.Data["addToWishlist"]) != `{"productId":"p1","inWishlist":false,"userErrors":[{"code":"LIMIT_REACHED"}]}` {
		t.Errorf("a full list: %+v %s, want the user error LIMIT_REACHED", r.Errors, r.Data["addToWishlist"])
	}
	if r := cartServer(&fakeCarts{err: model.ErrNotFound}, &fake{}, signedIn)(t, add); code(r) != "NOT_FOUND" {
		t.Errorf("a hidden product: %+v, want NOT_FOUND in errors", r.Errors)
	}
}

// The wishlist page asks for the same fields as a product card; priced for 200 rows it must still fit.
func TestAWishlistPageOfProductCardsIsWithinTheComplexityLimit(t *testing.T) {
	q := `{ viewer { wishlist(locale: VI) { ageMaxMonths ageMinMonths brand { name } id isVietnamese listingPrice name skus { id isActive } slug } } }`
	if r := cartServer(&fakeCarts{}, &fake{}, signedIn)(t, q); len(r.Errors) != 0 {
		t.Errorf("the wishlist page's own query is refused: %+v", r.Errors)
	}
}
