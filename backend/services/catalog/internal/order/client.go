// Package order is catalog's client of the order service: whether a shopper bought a product, for a review. The shopper's
// access token is passed on, so order, not catalog, decides whose order it is. A call has a deadline.
package order

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1/orderv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// Client calls the order service.
type Client struct {
	rpc     orderv1connect.OrderServiceClient
	timeout time.Duration
}

// New returns a client of the order service at baseURL. opts are connect client options, e.g. the service-token interceptor.
func New(httpClient *http.Client, baseURL string, timeout time.Duration, opts ...connect.ClientOption) *Client {
	opts = append([]connect.ClientOption{connect.WithGRPC()}, opts...)
	return &Client{rpc: orderv1connect.NewOrderServiceClient(httpClient, baseURL, opts...), timeout: timeout}
}

// CheckPurchase is nil when the shopper the token names may review the product from the order. model.ErrNotFound: they
// may not (whatever the reason); model.ErrUnauthenticated: order refused the token; model.ErrInvalidArgument: a malformed
// id; any other failure is model.ErrRetryable (UNAVAILABLE for the caller).
func (c *Client) CheckPurchase(ctx context.Context, token, orderID, productID string) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req := connect.NewRequest(&orderv1.CheckPurchaseRequest{OrderId: orderID, ProductId: productID})
	req.Header().Set(authn.UserTokenHeader, token)
	_, err := c.rpc.CheckPurchase(ctx, req)
	if authn.Refused(err) { // order refused catalog's service token: a deployment fault, not the shopper's token
		return fmt.Errorf("%w: order refused catalog: %w", model.ErrRetryable, err)
	}
	switch connect.CodeOf(err) {
	case connect.CodeNotFound:
		return model.ErrNotFound
	case connect.CodeUnauthenticated:
		return model.ErrUnauthenticated
	case connect.CodeInvalidArgument:
		return model.ErrInvalidArgument
	}
	if err != nil {
		return fmt.Errorf("%w: order: %w", model.ErrRetryable, err)
	}
	return nil
}
