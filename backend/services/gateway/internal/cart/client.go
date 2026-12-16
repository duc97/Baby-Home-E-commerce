// Package cart is the gateway's client of the cart service: gRPC over connect-go with a deadline on
// every call, a bulkhead and a circuit breaker, like internal/user and internal/catalog. Every call
// acts for the signed-in shopper: the verified access token of the request is forwarded in
// X-User-Token and cart verifies it again with user's keys; no call carries a user id.
package cart

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/sony/gobreaker/v2"
	"golang.org/x/sync/semaphore"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	cartv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1/cartv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/resilience"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

// Client calls the cart service.
type Client struct {
	rpc     cartv1connect.CartServiceClient
	live    *resilience.Live // the call timeout and the breaker's trip rule, read live
	slots   *semaphore.Weighted
	breaker *gobreaker.CircuitBreaker[struct{}]
}

// Resilience bounds what a struggling cart service can cost the gateway.
type Resilience struct {
	MaxInFlight int           // the bulkhead: calls beyond it fail at once
	OpenFor     time.Duration // how long the breaker rejects before probing; 5 s when zero
	Logger      *slog.Logger  // told only when the breaker changes state
}

// errIgnored marks a failure that says nothing about cart's health.
var errIgnored = errors.New("not cart's fault")

// New returns a client of the cart service at baseURL; httpClient speaks cleartext HTTP/2
// (catalog.HTTPClient). The breaker opens as catalog's does: once, in the last 10 s, at least 10
// calls were judged and half failed.
func New(httpClient *http.Client, baseURL string, timeout time.Duration, r Resilience, opts ...connect.ClientOption) *Client {
	if r.OpenFor == 0 {
		r.OpenFor = 5 * time.Second
	}
	live := resilience.NewLive(timeout)
	return &Client{
		rpc:   cartv1connect.NewCartServiceClient(httpClient, baseURL, append([]connect.ClientOption{connect.WithGRPC(), connect.WithInterceptors(forwardToken())}, opts...)...),
		live:  live,
		slots: semaphore.NewWeighted(int64(r.MaxInFlight)),
		breaker: gobreaker.NewCircuitBreaker[struct{}](gobreaker.Settings{
			Name: "cart", MaxRequests: 3, Interval: 10 * time.Second, BucketPeriod: time.Second, Timeout: r.OpenFor,
			ReadyToTrip: live.Trip,
			IsExcluded:  func(err error) bool { return errors.Is(err, errIgnored) },
			OnStateChange: func(name string, from, to gobreaker.State) {
				r.Logger.Warn("circuit breaker changed state", "breaker", name, "from", from.String(), "to", to.String())
			},
		}),
	}
}

// forwardToken adds the verified access token of the request (session.Identity.Token, set only when
// authn found it Valid). An anonymous or expired request has none: cart then answers UNAUTHENTICATED.
func forwardToken() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if id := session.From(ctx); id.UserID != "" && id.Token != "" {
				req.Header().Set(authn.UserTokenHeader, id.Token)
			}
			return next(ctx, req)
		}
	})
}

// Cart returns the shopper's cart.
func (c *Client) Cart(ctx context.Context) (*model.Cart, error) {
	m, err := call(ctx, c, c.rpc.GetCart, &cartv1.GetCartRequest{})
	if err != nil {
		return nil, err
	}
	return cartModel(m.GetCart()), nil
}

// AddItem puts qty more of the SKU in the cart.
func (c *Client) AddItem(ctx context.Context, skuID string, qty int, expectedPrice int64) (*model.CartPayload, error) {
	q, err := checkQty(qty)
	if err != nil {
		return nil, err
	}
	m, err := call(ctx, c, c.rpc.AddItem, &cartv1.AddItemRequest{SkuId: skuID, Qty: q, ExpectedUnitPriceVnd: expectedPrice})
	if err != nil {
		return nil, err
	}
	return payload(m.GetChange()), nil
}

// SetItemQty sets the SKU's quantity.
func (c *Client) SetItemQty(ctx context.Context, skuID string, qty int, expectedPrice int64) (*model.CartPayload, error) {
	q, err := checkQty(qty)
	if err != nil {
		return nil, err
	}
	m, err := call(ctx, c, c.rpc.SetItemQty, &cartv1.SetItemQtyRequest{SkuId: skuID, Qty: q, ExpectedUnitPriceVnd: expectedPrice})
	if err != nil {
		return nil, err
	}
	return payload(m.GetChange()), nil
}

// RemoveItem removes the SKU's line.
func (c *Client) RemoveItem(ctx context.Context, skuID string) (*model.CartPayload, error) {
	m, err := call(ctx, c, c.rpc.RemoveItem, &cartv1.RemoveItemRequest{SkuId: skuID})
	if err != nil {
		return nil, err
	}
	return payload(m.GetChange()), nil
}

// checkQty keeps a GraphQL Int from wrapping when it becomes an int32; cart checks the range 1-99.
func checkQty(qty int) (int32, error) {
	if qty < 1 || qty > 99 {
		return 0, fmt.Errorf("%w: quantity must be 1-99", model.ErrInvalidArgument)
	}
	return int32(qty), nil // #nosec G115 -- range checked above
}

// call runs one RPC through the bulkhead and the breaker, under the client's timeout, and maps its
// error. A call refused by either never reaches cart and fails with model.ErrShed.
func call[Req, Resp any](ctx context.Context, c *Client,
	rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error), req *Req,
) (*Resp, error) {
	if !c.slots.TryAcquire(1) {
		return nil, model.ErrShed
	}
	defer c.slots.Release(1)
	var resp *connect.Response[Resp]
	var rpcErr error
	_, err := c.breaker.Execute(func() (struct{}, error) {
		callCtx, cancel := context.WithTimeout(ctx, c.live.Timeout())
		defer cancel()
		resp, rpcErr = rpc(callCtx, connect.NewRequest(req))
		return struct{}{}, verdict(ctx, rpcErr)
	})
	switch {
	case errors.Is(err, gobreaker.ErrOpenState), errors.Is(err, gobreaker.ErrTooManyRequests):
		return nil, model.ErrShed
	case rpcErr != nil:
		return nil, mapError(rpcErr)
	}
	return resp.Msg, nil
}

// verdict is what the breaker learns from an RPC's error: only cart being unreachable, overloaded
// or too slow is a failure. Answers about the request (a bad id, an unknown SKU, a refused token)
// are not; a shopper who left, or ran out of their own time, is not cart's fault either.
func verdict(parent context.Context, err error) error {
	if err == nil {
		return nil
	}
	if authn.Refused(err) { // our service token was refused: a deployment fault, counted whatever the code
		return err
	}
	switch code := connect.CodeOf(err); {
	case code == connect.CodeCanceled:
		return errIgnored
	case code == connect.CodeDeadlineExceeded:
		if parent.Err() == nil { // our own timeout fired: cart is slow
			return err
		}
		return errIgnored
	case code == connect.CodeUnavailable, !connect.IsWireError(err): // cart answers UNAVAILABLE for a catalog it cannot reach, never RESOURCE_EXHAUSTED
		return err
	}
	return nil
}

// mapError turns a gRPC failure into the model's errors. UNAUTHENTICATED means the forwarded token
// was refused or never sent: the client refreshes it, so it reads as an expired token. Anything else
// (INTERNAL, an error connect made up locally, a refused service token) is unavailable to the
// shopper and kept for the log.
func mapError(err error) error {
	if authn.Refused(err) { // before the codes: a refused service token is also UNAUTHENTICATED
		return errors.Join(model.ErrUnavailable, err)
	}
	var ce *connect.Error
	if !errors.As(err, &ce) || !connect.IsWireError(err) {
		return errors.Join(model.ErrUnavailable, err)
	}
	switch ce.Code() {
	case connect.CodeInvalidArgument:
		return model.ErrInvalidArgument
	case connect.CodeNotFound:
		return model.ErrNotFound
	case connect.CodeFailedPrecondition: // the wishlist is full: cart has no other precondition
		return model.ErrLimitReached
	case connect.CodeUnauthenticated:
		return model.ErrTokenExpired
	case connect.CodeCanceled:
		return context.Canceled
	}
	return errors.Join(model.ErrUnavailable, err)
}

// MergeCart adds a guest cart to the shopper's cart, once per guestCartID.
func (c *Client) MergeCart(ctx context.Context, guestCartID string, lines []*model.GuestCartLineInput) (*model.MergeCartPayload, error) {
	if len(lines) > maxMergeLines {
		return nil, fmt.Errorf("%w: at most %d lines", model.ErrInvalidArgument, maxMergeLines)
	}
	in := make([]*cartv1.GuestLine, len(lines))
	for i, l := range lines {
		q, err := checkQty(l.Qty)
		if err != nil { // a stale browser line: cart reports it as a note and merges the rest
			q = 0
		}
		in[i] = &cartv1.GuestLine{SkuId: l.SkuID, Qty: q, UnitPriceSeenVnd: l.UnitPriceSeen}
	}
	m, err := call(ctx, c, c.rpc.MergeCart, &cartv1.MergeCartRequest{GuestCartId: guestCartID, Lines: in})
	if err != nil {
		return nil, err
	}
	return mergeModel(m), nil
}

// maxMergeLines is the cart service's limit; the check here keeps a huge variables array from being copied.
const maxMergeLines = 100

// Wishlist returns the favourite product ids, newest first.
func (c *Client) Wishlist(ctx context.Context) ([]string, error) {
	m, err := call(ctx, c, c.rpc.ListWishlist, &cartv1.ListWishlistRequest{})
	if err != nil {
		return nil, err
	}
	return m.GetProductIds(), nil
}

// AddWishlist favourites a product.
func (c *Client) AddWishlist(ctx context.Context, productID string) error {
	_, err := call(ctx, c, c.rpc.AddWishlist, &cartv1.AddWishlistRequest{ProductId: productID})
	return err
}

// RemoveWishlist unfavourites a product.
func (c *Client) RemoveWishlist(ctx context.Context, productID string) error {
	_, err := call(ctx, c, c.rpc.RemoveWishlist, &cartv1.RemoveWishlistRequest{ProductId: productID})
	return err
}

// WithTunables makes the client read its call timeout and breaker trip rule from get at every call (the config service's),
// instead of the fixed ones. Call it before the client serves.
func (c *Client) WithTunables(get func() resilience.Upstream) *Client {
	c.live.Follow(get)
	return c
}
