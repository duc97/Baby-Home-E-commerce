package handler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	cartv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1/cartv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
)

// fakeUseCases records who the call was for and answers with what the test set.
type fakeUseCases struct {
	user   string
	lines  []model.CartLine
	change model.Change
	err    error
	merge  model.Merge
	gotIn  []model.Line
}

func (f *fakeUseCases) Merge(_ context.Context, user, _ string, in []model.Line) (model.Merge, error) {
	f.user, f.gotIn = user, in
	return f.merge, f.err
}

func (f *fakeUseCases) AddWishlist(_ context.Context, user, _ string) error {
	f.user = user
	return f.err
}

func (f *fakeUseCases) RemoveWishlist(_ context.Context, user, _ string) error {
	f.user = user
	return f.err
}

func (f *fakeUseCases) Wishlist(_ context.Context, user string) ([]string, error) {
	f.user = user
	return []string{"p2", "p1"}, f.err
}

func (f *fakeUseCases) Get(_ context.Context, user string) ([]model.CartLine, error) {
	f.user = user
	return f.lines, f.err
}

func (f *fakeUseCases) AddItem(_ context.Context, user, _ string, _ int32, _ int64) (model.Change, error) {
	f.user = user
	return f.change, f.err
}

func (f *fakeUseCases) SetItemQty(ctx context.Context, user, sku string, qty int32, price int64) (model.Change, error) {
	return f.AddItem(ctx, user, sku, qty, price)
}

func (f *fakeUseCases) RemoveItem(ctx context.Context, user, sku string) (model.Change, error) {
	return f.AddItem(ctx, user, sku, 0, 0)
}

// fakeVerifier accepts "good" as user-1 and answers the Result the test set for anything else.
type fakeVerifier struct{ other authn.Result }

func (v fakeVerifier) Verify(_ context.Context, raw string) (string, string, authn.Result) {
	if raw == "good" {
		return "user-1", "sid", authn.Valid
	}
	return "", "", v.other
}

func start(t *testing.T, uc handler.UseCases, v authn.TokenVerifier) cartv1connect.CartServiceClient {
	t.Helper()
	path, h := cartv1connect.NewCartServiceHandler(handler.NewServer(uc, slog.New(slog.NewTextHandler(io.Discard, nil))),
		connect.WithInterceptors(authn.ForwardedUser(v)))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return cartv1connect.NewCartServiceClient(srv.Client(), srv.URL)
}

func withToken(token string) *connect.Request[cartv1.GetCartRequest] {
	req := connect.NewRequest(&cartv1.GetCartRequest{})
	if token != "" {
		req.Header().Set(authn.UserTokenHeader, token)
	}
	return req
}

func TestEveryProcedureIsForTheGatewayOnly(t *testing.T) {
	procs := authn.Procedures(cartv1.File_cart_v1_cart_proto.Services().ByName("CartService"))
	if len(procs) != 8 {
		t.Fatalf("%d procedures found, want 8: the descriptor walk is broken or an RPC was added", len(procs))
	}
	for _, p := range procs {
		if got := handler.Allow[p]; len(got) != 1 || got[0] != "gateway" {
			t.Errorf("%s: %v, want gateway only", p, got)
		}
	}
	if len(handler.Allow) != len(procs) {
		t.Errorf("%d entries for %d procedures: one names a procedure that does not exist", len(handler.Allow), len(procs))
	}
}

func TestTheShopperIsTheOneNamedByTheVerifiedToken(t *testing.T) {
	uc := &fakeUseCases{}
	c := start(t, uc, fakeVerifier{other: authn.Invalid})
	if _, err := c.GetCart(context.Background(), withToken("good")); err != nil {
		t.Fatal(err)
	}
	if uc.user != "user-1" {
		t.Errorf("the use case ran for %q, want the token's user", uc.user)
	}
}

func TestNoUsableTokenNeverReachesTheUseCases(t *testing.T) {
	for _, tc := range []struct {
		name   string
		token  string
		result authn.Result
		want   connect.Code
	}{
		{"no token", "", authn.NoToken, connect.CodeUnauthenticated},
		{"a forged token", "bad", authn.Invalid, connect.CodeUnauthenticated},
		{"an expired token", "old", authn.Expired, connect.CodeUnauthenticated},
		{"keys not fetched yet", "good-but-unknown", authn.Unavailable, connect.CodeUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uc := &fakeUseCases{}
			c := start(t, uc, fakeVerifier{other: tc.result})
			_, err := c.GetCart(context.Background(), withToken(tc.token))
			if connect.CodeOf(err) != tc.want {
				t.Errorf("code = %v (%v), want %v", connect.CodeOf(err), err, tc.want)
			}
			if uc.user != "" {
				t.Errorf("the use case ran for %q", uc.user)
			}
		})
	}
}

func TestErrorsMapToConnectCodes(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want connect.Code
	}{
		{model.ErrInvalidArgument, connect.CodeInvalidArgument},
		{model.ErrNotFound, connect.CodeNotFound},
		{model.ErrUnavailable, connect.CodeUnavailable},
		{context.DeadlineExceeded, connect.CodeUnavailable},
		{context.Canceled, connect.CodeCanceled},
		{errors.New("a bug"), connect.CodeInternal},
	} {
		c := start(t, &fakeUseCases{err: tc.err}, fakeVerifier{})
		_, err := c.GetCart(context.Background(), withToken("good"))
		if connect.CodeOf(err) != tc.want {
			t.Errorf("%v → %v, want %v", tc.err, connect.CodeOf(err), tc.want)
		}
		if tc.want == connect.CodeInternal && err != nil && err.Error() != "internal: internal error" {
			t.Errorf("an unexpected error leaks to the caller: %v", err)
		}
	}
}

func TestARefusalIsAnAnswerWithTheCartNotAnError(t *testing.T) {
	line := model.CartLine{Line: model.Line{SkuID: "s", Qty: 2, UnitPriceSeen: 150}, Quote: model.Quote{Price: 160, Available: 7, Buyable: true, ProductID: "p"}}
	c := start(t, &fakeUseCases{change: model.Change{Lines: []model.CartLine{line}, Refusal: model.RefusalPriceChanged, Price: 160, Available: 3}}, fakeVerifier{})
	req := connect.NewRequest(&cartv1.AddItemRequest{SkuId: "s", Qty: 1, ExpectedUnitPriceVnd: 150})
	req.Header().Set(authn.UserTokenHeader, "good")
	res, err := c.AddItem(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	ch := res.Msg.GetChange()
	if ch.GetRefusal() != cartv1.Refusal_REFUSAL_PRICE_CHANGED || ch.GetCurrentPriceVnd() != 160 || ch.GetAvailableQty() != 3 {
		t.Errorf("change = %v", ch)
	}
	got := ch.GetCart().GetLines()
	if len(got) != 1 || got[0].GetSkuId() != "s" || got[0].GetQty() != 2 || got[0].GetUnitPriceSeenVnd() != 150 ||
		got[0].GetUnitPriceVnd() != 160 || got[0].GetAvailableQty() != 7 || !got[0].GetBuyable() || got[0].GetProductId() != "p" {
		t.Errorf("cart = %v", ch.GetCart())
	}
}

func TestEveryRefusalHasAMessageValue(t *testing.T) {
	seen := map[cartv1.Refusal]model.Refusal{}
	for _, r := range []model.Refusal{model.RefusalNone, model.RefusalSkuUnavailable, model.RefusalPriceChanged, model.RefusalLimitReached, model.RefusalOutOfStock} {
		c := start(t, &fakeUseCases{change: model.Change{Refusal: r}}, fakeVerifier{})
		req := connect.NewRequest(&cartv1.RemoveItemRequest{SkuId: "s"})
		req.Header().Set(authn.UserTokenHeader, "good")
		res, err := c.RemoveItem(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		got := res.Msg.GetChange().GetRefusal()
		if prev, dup := seen[got]; dup {
			t.Errorf("%v and %v both map to %v", prev, r, got)
		}
		seen[got] = r
	}
	if len(cartv1.Refusal_name) != len(seen) {
		t.Errorf("the proto has %d refusals, the handler maps %d", len(cartv1.Refusal_name), len(seen))
	}
}

func TestMergeCartPassesTheGuestLinesAndMapsTheNotes(t *testing.T) {
	uc := &fakeUseCases{merge: model.Merge{AlreadyMerged: true, Notes: []model.MergeNote{
		{SkuID: "a", Outcome: model.MergeUnavailable}, {SkuID: "b", Outcome: model.MergeOutOfStock}, {SkuID: "c", Outcome: model.MergeLimitReached},
		{SkuID: "d", Outcome: model.MergeCapped}, {SkuID: "e", Outcome: model.MergePriceChanged}}}}
	c := start(t, uc, fakeVerifier{})
	req := connect.NewRequest(&cartv1.MergeCartRequest{GuestCartId: "g", Lines: []*cartv1.GuestLine{{SkuId: "a", Qty: 2, UnitPriceSeenVnd: 150}}})
	req.Header().Set(authn.UserTokenHeader, "good")
	res, err := c.MergeCart(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if uc.user != "user-1" || len(uc.gotIn) != 1 || uc.gotIn[0] != (model.Line{SkuID: "a", Qty: 2, UnitPriceSeen: 150}) {
		t.Errorf("the use case got user %q lines %v", uc.user, uc.gotIn)
	}
	want := []cartv1.MergeOutcome{cartv1.MergeOutcome_MERGE_OUTCOME_UNAVAILABLE, cartv1.MergeOutcome_MERGE_OUTCOME_OUT_OF_STOCK, cartv1.MergeOutcome_MERGE_OUTCOME_LIMIT_REACHED,
		cartv1.MergeOutcome_MERGE_OUTCOME_CAPPED, cartv1.MergeOutcome_MERGE_OUTCOME_PRICE_CHANGED}
	got := res.Msg.GetNotes()
	if !res.Msg.GetAlreadyMerged() || len(got) != len(want) {
		t.Fatalf("response = %v", res.Msg)
	}
	for i, w := range want {
		if got[i].GetOutcome() != w {
			t.Errorf("note %d = %v, want %v", i, got[i].GetOutcome(), w)
		}
	}
	if len(cartv1.MergeOutcome_name)-1 != len(want) { // minus UNSPECIFIED
		t.Errorf("the proto has %d outcomes, the handler maps %d", len(cartv1.MergeOutcome_name)-1, len(want))
	}
}

func TestWishlistCallsActForTheTokensUserAndMapTheLimit(t *testing.T) {
	uc := &fakeUseCases{}
	c := start(t, uc, fakeVerifier{})
	first := connect.NewRequest(&cartv1.AddWishlistRequest{ProductId: "p1"})
	first.Header().Set(authn.UserTokenHeader, "good")
	if _, err := c.AddWishlist(context.Background(), first); err != nil || uc.user != "user-1" {
		t.Errorf("AddWishlist: %v, user %q", err, uc.user)
	}
	req := connect.NewRequest(&cartv1.ListWishlistRequest{})
	req.Header().Set(authn.UserTokenHeader, "good")
	res, err := c.ListWishlist(context.Background(), req)
	if err != nil || len(res.Msg.GetProductIds()) != 2 || res.Msg.GetProductIds()[0] != "p2" {
		t.Errorf("ListWishlist = %v, %v; want the ids in the order given", res, err)
	}
	rm := connect.NewRequest(&cartv1.RemoveWishlistRequest{ProductId: "p1"})
	rm.Header().Set(authn.UserTokenHeader, "good")
	if _, err := c.RemoveWishlist(context.Background(), rm); err != nil {
		t.Error(err)
	}
	uc.err = model.ErrLimitReached
	add := connect.NewRequest(&cartv1.AddWishlistRequest{ProductId: "p9"})
	add.Header().Set(authn.UserTokenHeader, "good")
	if _, err := c.AddWishlist(context.Background(), add); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("a full wishlist: %v, want FailedPrecondition", err)
	}
	noToken := connect.NewRequest(&cartv1.ListWishlistRequest{})
	if _, err := start(t, &fakeUseCases{}, fakeVerifier{other: authn.Invalid}).ListWishlist(context.Background(), noToken); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("without a token: %v", err)
	}
}
