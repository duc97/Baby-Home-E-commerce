// Package peers is notification's client of order and user: what to tell the shopper and where to send it, asked when a
// message is sent. NOT_FOUND is model.ErrNotFound; any other failure (including a refused service token, a deployment
// fault that the log shows) is a plain error: the message waits and is tried again.
package peers

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"

	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1/orderv1connect"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/model"
)

// Orders calls the order service.
type Orders struct {
	rpc     orderv1connect.OrderNoticeServiceClient
	timeout time.Duration
}

// NewOrders returns a client of order at baseURL; opts carry the service token.
func NewOrders(h *http.Client, baseURL string, timeout time.Duration, opts ...connect.ClientOption) *Orders {
	return &Orders{rpc: orderv1connect.NewOrderNoticeServiceClient(h, baseURL, append([]connect.ClientOption{connect.WithGRPC()}, opts...)...), timeout: timeout}
}

// Notice asks what to tell the shopper about the order.
func (o *Orders) Notice(ctx context.Context, orderID string) (model.OrderNotice, error) {
	ctx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()
	res, err := o.rpc.GetOrderNotice(ctx, connect.NewRequest(&orderv1.GetOrderNoticeRequest{OrderId: orderID}))
	if connect.CodeOf(err) == connect.CodeNotFound {
		return model.OrderNotice{}, model.ErrNotFound
	}
	if err != nil {
		return model.OrderNotice{}, fmt.Errorf("order notice: %w", err)
	}
	m := res.Msg
	return model.OrderNotice{UserID: m.GetUserId(), Number: m.GetOrderNumber(), Status: m.GetStatus(), Locale: m.GetLocale(), TotalVND: m.GetTotalVnd()}, nil
}

// Users calls the user service.
type Users struct {
	rpc     userv1connect.UserServiceClient
	timeout time.Duration
}

// NewUsers returns a client of user at baseURL; opts carry the service token.
func NewUsers(h *http.Client, baseURL string, timeout time.Duration, opts ...connect.ClientOption) *Users {
	return &Users{rpc: userv1connect.NewUserServiceClient(h, baseURL, append([]connect.ClientOption{connect.WithGRPC()}, opts...)...), timeout: timeout}
}

// Contact asks where to send the account's order messages and whether it wants them. The phone is never put in an error.
func (u *Users) Contact(ctx context.Context, userID string) (string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, u.timeout)
	defer cancel()
	res, err := u.rpc.GetNotificationContact(ctx, connect.NewRequest(&userv1.GetNotificationContactRequest{UserId: userID}))
	if connect.CodeOf(err) == connect.CodeNotFound {
		return "", false, model.ErrNotFound
	}
	if err != nil {
		return "", false, fmt.Errorf("notification contact: %w", err)
	}
	return res.Msg.GetPhone(), res.Msg.GetOrderEnabled(), nil
}
