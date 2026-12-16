// Package order is the gateway's client of the order service: gRPC over connect-go with a deadline on
// every call, a bulkhead and a circuit breaker, like internal/user and internal/catalog. Every call
// acts for the signed-in shopper: the verified access token of the request is forwarded in
// X-User-Token and order verifies it again with user's keys; no call carries a user id.
package order

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/sony/gobreaker/v2"
	"golang.org/x/sync/semaphore"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1/orderv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/ratelimit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/resilience"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

// Client calls the order service.
type Client struct {
	rpc     orderv1connect.OrderServiceClient
	promo   orderv1connect.PromotionAdminServiceClient // the staff API (promotion.go); give it a Client of its own
	orders  orderv1connect.OrderAdminServiceClient     // with it
	live    *resilience.Live                           // the call timeout and the breaker's trip rule, read live
	slots   *semaphore.Weighted
	breaker *gobreaker.CircuitBreaker[struct{}]
}

// Resilience bounds what a struggling order service can cost the gateway.
type Resilience struct {
	MaxInFlight int           // the bulkhead: calls beyond it fail at once
	OpenFor     time.Duration // how long the breaker rejects before probing; 5 s when zero
	Logger      *slog.Logger  // told only when the breaker changes state
}

// errIgnored marks a failure that says nothing about order's health.
var errIgnored = errors.New("not order's fault")

// New returns a client of the order service at baseURL; httpClient speaks cleartext HTTP/2
// (catalog.HTTPClient). The breaker opens as catalog's does: once, in the last 10 s, at least 10
// calls were judged and half failed.
func New(httpClient *http.Client, baseURL string, timeout time.Duration, r Resilience, opts ...connect.ClientOption) *Client {
	if r.OpenFor == 0 {
		r.OpenFor = 5 * time.Second
	}
	live := resilience.NewLive(timeout)
	return &Client{
		rpc:    orderv1connect.NewOrderServiceClient(httpClient, baseURL, append([]connect.ClientOption{connect.WithGRPC(), connect.WithInterceptors(forwardToken())}, opts...)...),
		promo:  orderv1connect.NewPromotionAdminServiceClient(httpClient, baseURL, append([]connect.ClientOption{connect.WithGRPC()}, opts...)...),
		orders: orderv1connect.NewOrderAdminServiceClient(httpClient, baseURL, append([]connect.ClientOption{connect.WithGRPC()}, opts...)...),
		live:   live,
		slots:  semaphore.NewWeighted(int64(r.MaxInFlight)),
		breaker: gobreaker.NewCircuitBreaker[struct{}](gobreaker.Settings{
			Name: "order", MaxRequests: 3, Interval: 10 * time.Second, BucketPeriod: time.Second, Timeout: r.OpenFor,
			ReadyToTrip: live.Trip,
			IsExcluded:  func(err error) bool { return errors.Is(err, errIgnored) },
			OnStateChange: func(name string, from, to gobreaker.State) {
				r.Logger.Warn("circuit breaker changed state", "breaker", name, "from", from.String(), "to", to.String())
			},
		}),
	}
}

// forwardToken adds the verified access token of the request (session.Identity.Token, set only when
// authn found it Valid). An anonymous or expired request has none: order then answers UNAUTHENTICATED.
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

// call runs one RPC through the bulkhead and the breaker, under the client's timeout, and maps its
// error. A call refused by either never reaches order and fails with model.ErrShed.
func call[Req, Resp any](ctx context.Context, c *Client,
	rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error), req *Req,
) (*Resp, error) {
	return callAs(ctx, c, rpc, req, mapError)
}

// callAs is call with the way a failed RPC is reported chosen by the caller (nil: order's raw connect error, which
// the staff routes read for its code and reason).
func callAs[Req, Resp any](ctx context.Context, c *Client,
	rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error), req *Req, mapErr func(error) error,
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
	case rpcErr != nil && mapErr == nil:
		return nil, rpcErr
	case rpcErr != nil:
		return nil, mapErr(rpcErr)
	}
	return resp.Msg, nil
}

// verdict is what the breaker learns from an RPC's error: only order being unreachable, overloaded
// or too slow is a failure. Answers about the request (a bad id, an unknown SKU, a refused token)
// are not; a shopper who left, or ran out of their own time, is not order's fault either.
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
		if parent.Err() == nil { // our own timeout fired: order is slow
			return err
		}
		return errIgnored
	case code == connect.CodeUnavailable, !connect.IsWireError(err): // order answers UNAVAILABLE for a service it cannot reach, never RESOURCE_EXHAUSTED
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
	case connect.CodeUnauthenticated:
		return model.ErrTokenExpired
	case connect.CodeCanceled:
		return context.Canceled
	}
	return errors.Join(model.ErrUnavailable, err)
}

// maxLines is the order service's limit; the check here keeps a huge variables array from being copied.
const maxLines = 100

// CreateOrder places the shopper's order, once per key (the Idempotency-Key header). A refusal the
// shopper can act on is a payload with userErrors; any failure is an error. The saga behind it takes
// up to 20 s, so the client's timeout must be longer.
func (c *Client) CreateOrder(ctx context.Context, key string, in model.CreateOrderInput) (*model.CreateOrderPayload, error) {
	if len(in.Lines) > maxLines {
		return nil, fmt.Errorf("%w: at most %d lines", model.ErrInvalidArgument, maxLines)
	}
	lines := make([]*orderv1.LineInput, len(in.Lines))
	for i, l := range in.Lines {
		if l.Qty < 1 || l.Qty > 99 { // keeps a GraphQL Int from wrapping when it becomes an int32; order checks the range too
			return nil, fmt.Errorf("%w: quantity must be 1-99", model.ErrInvalidArgument)
		}
		lines[i] = &orderv1.LineInput{SkuId: l.SkuID, Qty: int32(l.Qty), ExpectedUnitPriceVnd: l.ExpectedUnitPrice} // #nosec G115 -- range checked above
	}
	req := &orderv1.CreateOrderRequest{
		IdempotencyKey: key, Lines: lines, AddressId: in.AddressID, Locale: strings.ToLower(string(in.Locale)), ClientIp: ratelimit.AddrFrom(ctx),
		PaymentMethod: orderv1.PaymentMethod(orderv1.PaymentMethod_value["PAYMENT_METHOD_"+string(in.PaymentMethod)]),
	}
	if in.CustomerNote != nil {
		req.CustomerNote = *in.CustomerNote
	}
	if in.VoucherCode != nil {
		req.VoucherCode = *in.VoucherCode
	}
	if in.Points != nil {
		req.Points = int64(*in.Points)
	}
	m, err := call(ctx, c, c.rpc.CreateOrder, req)
	if err != nil {
		return nil, err
	}
	return payload(m)
}

// MyOrder returns one of the shopper's orders; nil when they have none with this id.
func (c *Client) MyOrder(ctx context.Context, id string) (*model.Order, error) {
	m, err := call(ctx, c, c.rpc.GetMyOrder, &orderv1.GetMyOrderRequest{Id: id})
	if errors.Is(err, model.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return orderOf(m.GetOrder()), nil
}

// MyOrders returns a page of the shopper's orders, newest first; first is 1-50.
func (c *Client) MyOrders(ctx context.Context, first int, after string) (*model.OrderConnection, error) {
	m, err := call(ctx, c, c.rpc.ListMyOrders, &orderv1.ListMyOrdersRequest{PageSize: int32(first), PageToken: after}) // #nosec G115 -- the resolver checked 1-50
	if err != nil {
		return nil, err
	}
	out := &model.OrderConnection{Nodes: make([]*model.Order, len(m.GetOrders())), PageInfo: &model.PageInfo{}}
	for i, o := range m.GetOrders() {
		out.Nodes[i] = orderOf(o)
	}
	if t := m.GetNextPageToken(); t != "" {
		out.PageInfo.HasNextPage, out.PageInfo.EndCursor = true, &t
	}
	return out, nil
}

// MyLoyalty returns the points the shopper could spend now.
func (c *Client) MyLoyalty(ctx context.Context) (*model.Loyalty, error) {
	m, err := call(ctx, c, c.rpc.GetMyLoyalty, &orderv1.GetMyLoyaltyRequest{})
	if err != nil {
		return nil, err
	}
	return &model.Loyalty{Points: m.GetPoints()}, nil
}

// orderOf is the order of the answer; what order leaves empty is null.
func orderOf(o *orderv1.Order) *model.Order {
	out := &model.Order{ID: o.GetId(), OrderNumber: o.GetOrderNumber(), Status: o.GetStatus(), Subtotal: o.GetSubtotalVnd(), Total: o.GetTotalVnd(), VoucherDiscount: o.GetVoucherDiscountVnd(), PointsDiscount: o.GetPointsDiscountVnd(),
		PaymentMethod: model.PaymentMethod(strings.TrimPrefix(o.GetPaymentMethod().String(), "PAYMENT_METHOD_")), Lines: make([]*model.OrderLine, len(o.GetLines())),
		PlacedAt: rfc3339(o.GetPlacedAt()), DeliveredAt: rfc3339(o.GetDeliveredAt()), CancelledAt: rfc3339(o.GetCancelledAt())}
	for i, l := range o.GetLines() {
		out.Lines[i] = &model.OrderLine{SkuID: l.GetSkuId(), ProductID: l.GetProductId(), ProductName: l.GetProductName(), VariantLabel: l.GetVariantLabel(),
			UnitPrice: l.GetUnitPriceVnd(), Qty: int(l.GetQty()), LineTotal: l.GetLineTotalVnd(), IsGift: l.GetIsGift(), VoucherDiscount: l.GetVoucherDiscountVnd(), PointsDiscount: l.GetPointsDiscountVnd()}
	}
	if r := model.OrderCancelReason(o.GetCancelReason()); r.IsValid() { // a reason this gateway does not know is null, not an error
		out.CancelReason = &r
	}
	if o.GetAddress() != "" {
		out.ShippingAddress = &model.OrderAddress{RecipientName: o.GetRecipientName(), Phone: o.GetRecipientPhone(), Address: o.GetAddress()}
	}
	if o.GetCarrier() != "" {
		out.Shipment = &model.Shipment{Carrier: o.GetCarrier(), TrackingCode: o.GetTrackingCode(), Status: o.GetShipmentStatus()}
	}
	return out
}

func rfc3339(t *timestamppb.Timestamp) *string {
	if t == nil {
		return nil
	}
	s := t.AsTime().UTC().Format(time.RFC3339)
	return &s
}

var refusals = map[orderv1.Refusal]model.OrderUserErrorCode{
	orderv1.Refusal_REFUSAL_PRICE_CHANGED:           model.OrderUserErrorCodePriceChanged,
	orderv1.Refusal_REFUSAL_SKU_UNAVAILABLE:         model.OrderUserErrorCodeSkuUnavailable,
	orderv1.Refusal_REFUSAL_OUT_OF_STOCK:            model.OrderUserErrorCodeOutOfStock,
	orderv1.Refusal_REFUSAL_ADDRESS_NOT_FOUND:       model.OrderUserErrorCodeAddressNotFound,
	orderv1.Refusal_REFUSAL_IDEMPOTENCY_IN_PROGRESS: model.OrderUserErrorCodeIdempotencyInProgress,
	orderv1.Refusal_REFUSAL_IDEMPOTENCY_KEY_REUSED:  model.OrderUserErrorCodeIdempotencyKeyReused,
	orderv1.Refusal_REFUSAL_VOUCHER_NOT_FOUND:       model.OrderUserErrorCodeVoucherNotFound,
	orderv1.Refusal_REFUSAL_VOUCHER_EXPIRED:         model.OrderUserErrorCodeVoucherExpired,
	orderv1.Refusal_REFUSAL_VOUCHER_MIN_ORDER:       model.OrderUserErrorCodeVoucherMinOrder,
	orderv1.Refusal_REFUSAL_VOUCHER_NOT_APPLICABLE:  model.OrderUserErrorCodeVoucherNotApplicable,
	orderv1.Refusal_REFUSAL_VOUCHER_LIMIT_REACHED:   model.OrderUserErrorCodeVoucherLimitReached,
	orderv1.Refusal_REFUSAL_PURCHASE_LIMIT_EXCEEDED: model.OrderUserErrorCodePurchaseLimitExceeded,
	orderv1.Refusal_REFUSAL_POINTS_INSUFFICIENT:     model.OrderUserErrorCodePointsInsufficient,
	orderv1.Refusal_REFUSAL_POINTS_NOT_APPLICABLE:   model.OrderUserErrorCodePointsNotApplicable,
}

// payload is the order or, when none was placed, the one user error that says why. A refusal from a
// newer order service that this gateway does not know is an error, not an empty answer.
func payload(m *orderv1.CreateOrderResponse) (*model.CreateOrderPayload, error) {
	out := &model.CreateOrderPayload{UserErrors: []*model.OrderUserError{}}
	if o := m.GetOrder(); o != nil {
		out.Order = orderOf(o)
		if u := m.GetPaymentRedirectUrl(); u != "" {
			out.PaymentRedirectURL = &u
		}
		return out, nil
	}
	code, known := refusals[m.GetRefusal()]
	if !known {
		return nil, fmt.Errorf("%w: order answered neither an order nor a refusal this gateway knows", model.ErrUnavailable)
	}
	e := &model.OrderUserError{Code: code, Message: strings.ToLower(strings.ReplaceAll(m.GetRefusal().String()[len("REFUSAL_"):], "_", " "))}
	if sku := m.GetSkuId(); sku != "" {
		e.SkuID = &sku
		e.Field = []string{"lines"}
	}
	if r := m.GetRefusal(); r == orderv1.Refusal_REFUSAL_PRICE_CHANGED || r == orderv1.Refusal_REFUSAL_PURCHASE_LIMIT_EXCEEDED {
		p := m.GetCurrentPriceVnd()
		e.CurrentPrice = &p
	}
	out.UserErrors = append(out.UserErrors, e)
	return out, nil
}

// WithTunables makes the client read its call timeout and breaker trip rule from get at every call (the config service's),
// instead of the fixed ones. Call it before the client serves.
func (c *Client) WithTunables(get func() resilience.Upstream) *Client {
	c.live.Follow(get)
	return c
}
