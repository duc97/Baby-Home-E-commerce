// Package payment is order's client of the payment service: the payment of an order, and its refund.
// Every call has a deadline; payment is told it so it stops its own work too.
package payment

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	paymentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1/paymentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

// Client calls the payment service.
type Client struct {
	rpc     paymentv1connect.PaymentServiceClient
	timeout time.Duration
}

// New returns a client of the payment service at baseURL; timeout bounds each method. opts are
// connect client options, e.g. the service-token interceptor.
func New(httpClient *http.Client, baseURL string, timeout time.Duration, opts ...connect.ClientOption) *Client {
	opts = append([]connect.ClientOption{connect.WithGRPC()}, opts...)
	return &Client{rpc: paymentv1connect.NewPaymentServiceClient(httpClient, baseURL, opts...), timeout: timeout}
}

// Create opens the payment of the order (the same call again returns the same payment). Any failure is
// model.ErrUnavailable: the order stays PENDING_PAYMENT and the saga is tried again.
func (c *Client) Create(ctx context.Context, orderID, method string, amount int64, expires time.Time, buyer model.Buyer) (model.Payment, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	res, err := c.rpc.CreatePayment(ctx, connect.NewRequest(&paymentv1.CreatePaymentRequest{OrderId: orderID, Method: method, AmountVnd: amount, ExpiresAt: timestamppb.New(expires), ClientIp: buyer.IP, Locale: buyer.Locale}))
	if err != nil {
		return model.Payment{}, fmt.Errorf("%w: payment create: %w", model.ErrUnavailable, err)
	}
	return paymentOf(res.Msg.GetPayment()), nil
}

// Of returns the order's payment, model.ErrNotFound when it has none.
func (c *Client) Of(ctx context.Context, orderID string) (model.Payment, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	res, err := c.rpc.GetOrderPayment(ctx, connect.NewRequest(&paymentv1.GetOrderPaymentRequest{OrderId: orderID}))
	if connect.CodeOf(err) == connect.CodeNotFound {
		return model.Payment{}, model.ErrNotFound
	}
	if err != nil {
		return model.Payment{}, fmt.Errorf("%w: payment get: %w", model.ErrUnavailable, err)
	}
	return paymentOf(res.Msg.GetPayment()), nil
}

// Refund gives back the whole of a paid payment, once. Any failure is model.ErrUnavailable.
func (c *Client) Refund(ctx context.Context, paymentID, reason string) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if _, err := c.rpc.Refund(ctx, connect.NewRequest(&paymentv1.RefundRequest{PaymentId: paymentID, Reason: reason})); err != nil {
		return fmt.Errorf("%w: payment refund: %w", model.ErrUnavailable, err)
	}
	return nil
}

func paymentOf(p *paymentv1.Payment) model.Payment {
	return model.Payment{ID: p.GetId(), Status: p.GetStatus(), Amount: p.GetAmountVnd(), RedirectURL: p.GetRedirectUrl()}
}

// RecordCOD records a carrier's COD statement for a staff member. Another statement under the same reference is
// model.ErrStatementConflict; any other failure is model.ErrUnavailable (the same statement may be sent again: it is recorded once).
func (c *Client) RecordCOD(ctx context.Context, staff string, st model.CODStatement, lines []model.CODLine) (model.CODRecorded, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req := &paymentv1.RecordCODStatementRequest{StaffId: staff, Carrier: st.Carrier, StatementRef: st.Ref, PeriodStart: st.Start, PeriodEnd: st.End, TotalAmount: st.Total}
	for _, l := range lines {
		req.Lines = append(req.Lines, &paymentv1.CODLine{OrderId: l.OrderID, Amount: l.Amount})
	}
	res, err := c.rpc.RecordCODStatement(ctx, connect.NewRequest(req))
	if connect.CodeOf(err) == connect.CodeFailedPrecondition {
		return model.CODRecorded{}, model.ErrStatementConflict
	}
	if err != nil {
		return model.CODRecorded{}, fmt.Errorf("%w: payment cod statement: %w", model.ErrUnavailable, err)
	}
	out := model.CODRecorded{ID: res.Msg.GetStatementId(), Already: res.Msg.GetAlreadyImported()}
	for _, r := range res.Msg.GetResults() {
		out.Orders = append(out.Orders, model.CODOutcome{OrderID: r.GetOrderId(), Outcome: r.GetOutcome(), Expected: r.GetExpected(), Settled: r.GetSettled()})
	}
	return out, nil
}
