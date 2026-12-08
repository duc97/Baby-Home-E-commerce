// Package user is order's client of the user service: the shipping address of the shopper who is
// placing an order. The shopper's access token is passed on, so user, not order, decides whose
// address it is. A call has a deadline; user is told it so it stops its own work too.
package user

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

// Client calls the user service.
type Client struct {
	rpc     userv1connect.UserServiceClient
	timeout time.Duration
}

// New returns a client of the user service at baseURL. opts are connect client options, e.g. the
// service-token interceptor.
func New(httpClient *http.Client, baseURL string, timeout time.Duration, opts ...connect.ClientOption) *Client {
	opts = append([]connect.ClientOption{connect.WithGRPC()}, opts...)
	return &Client{rpc: userv1connect.NewUserServiceClient(httpClient, baseURL, opts...), timeout: timeout}
}

// Address returns the address id of the shopper the token names, as it is printed on a waybill.
// model.ErrNotFound: it is not theirs, or their account is not active; model.ErrUnauthenticated: user
// refused the token; any other failure is model.ErrUnavailable.
func (c *Client) Address(ctx context.Context, token, id string) (model.Address, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req := connect.NewRequest(&userv1.GetCheckoutAddressRequest{AddressId: id})
	req.Header().Set(authn.UserTokenHeader, token)
	res, err := c.rpc.GetCheckoutAddress(ctx, req)
	switch connect.CodeOf(err) {
	case connect.CodeNotFound:
		return model.Address{}, model.ErrNotFound
	case connect.CodeUnauthenticated:
		return model.Address{}, model.ErrUnauthenticated
	}
	if err != nil {
		return model.Address{}, fmt.Errorf("%w: user: %w", model.ErrUnavailable, err)
	}
	a := res.Msg.GetAddress()
	return model.Address{
		Recipient: a.GetRecipientName(), Phone: a.GetPhone(), ProvinceCode: a.GetProvinceCode(), WardCode: a.GetWardCode(), Street: a.GetStreetLine(),
		Text: a.GetStreetLine() + ", " + res.Msg.GetWardName() + ", " + res.Msg.GetProvinceName(),
	}, nil
}
