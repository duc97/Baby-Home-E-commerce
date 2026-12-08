// Package service holds payment's use cases: one payment per order, its result, and its refund.
// COD needs no provider; an online method is served by the Provider registered for it (the dev sandbox, VNPay).
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/vnpay"
)

// Store is the payment database (repository.Payment).
type Store interface {
	Create(ctx context.Context, p model.Payment, expires time.Time) (model.Payment, error)
	ByOrder(ctx context.Context, orderID string) (model.Payment, error)
	Settle(ctx context.Context, id string, paid bool) (bool, error)
	Refund(ctx context.Context, id, reason string) error
	Callback(ctx context.Context, cb model.Callback) (model.Outcome, error)
	Reject(ctx context.Context, provider string, payload []byte) error
	RecordCOD(ctx context.Context, s model.CODStatement) (model.CODResult, error)
}

// Provider is an online method's gateway: Open says where the shopper pays the payment before expires.
type Provider interface {
	Open(p model.Payment, buyer model.Buyer, expires time.Time) string
}

type sandbox struct{}

func (sandbox) Open(p model.Payment, _ model.Buyer, _ time.Time) string { return SandboxPath + p.ID }

// Sandbox serves every online method with the dev sandbox's pages; ENV=dev only (main checks).
func Sandbox() map[string]Provider {
	return map[string]Provider{"VNPAY": sandbox{}, "MOMO": sandbox{}, "ZALOPAY": sandbox{}}
}

// Payment is the use cases; providers maps an online method to the gateway that serves it.
type Payment struct {
	store     Store
	providers map[string]Provider
	vnpay     *vnpay.Client // nil: no callback from VNPay is accepted
	log       *slog.Logger
}

// WithVNPay makes the service accept VNPay's callbacks, checked with this terminal's secret.
func (p *Payment) WithVNPay(c vnpay.Client, log *slog.Logger) *Payment {
	p.vnpay, p.log = &c, log
	return p
}

// New returns the use cases over the store.
func New(store Store, providers map[string]Provider) *Payment {
	return &Payment{store: store, providers: providers}
}

var (
	methods = []string{"COD", "VNPAY", "MOMO", "ZALOPAY"}
	reasons = []string{"ORDER_CANCELLED", "OUT_OF_STOCK_AFTER_PAYMENT", "ORPHAN_PAYMENT"}
)

// SandboxPath is where the shopper "pays" in the sandbox: POST SandboxPath+id+"/success" or "/fail".
const SandboxPath = "/sandbox/pay/"

// Create opens the payment of the order, once: the same call again returns the same payment, another
// method or amount is model.ErrConflict. COD is PENDING_COD at once; an online method is PENDING, with the
// address the buyer pays at (made again on every call: the buyer's address or language may differ).
func (p *Payment) Create(ctx context.Context, orderID, method string, amount int64, expires time.Time, buyer model.Buyer) (model.Payment, error) {
	if !canonical(orderID) || !slices.Contains(methods, method) || amount < 1 {
		return model.Payment{}, fmt.Errorf("%w: order id, method or amount", model.ErrInvalidArgument)
	}
	status, provider := "PENDING_COD", p.providers[method]
	if method != "COD" {
		if provider == nil {
			return model.Payment{}, fmt.Errorf("%w: %s is not served", model.ErrConflict, method)
		}
		status = "PENDING"
	}
	got, err := p.store.Create(ctx, model.Payment{OrderID: orderID, Method: method, Status: status, Amount: amount}, expires)
	if err != nil {
		return model.Payment{}, err
	}
	if got.Method != method || got.Amount != amount {
		return model.Payment{}, fmt.Errorf("%w: the order's payment has other terms", model.ErrConflict)
	}
	if got.Status == "PENDING" {
		got.RedirectURL = provider.Open(got, buyer, expires)
	}
	return got, nil
}

// ForOrder returns the payment of the order, or model.ErrNotFound.
func (p *Payment) ForOrder(ctx context.Context, orderID string) (model.Payment, error) {
	if !canonical(orderID) {
		return model.Payment{}, fmt.Errorf("%w: order id", model.ErrInvalidArgument)
	}
	return p.store.ByOrder(ctx, orderID)
}

// Refund gives back the whole of a paid payment, once.
func (p *Payment) Refund(ctx context.Context, id, reason string) error {
	if !canonical(id) || !slices.Contains(reasons, reason) {
		return fmt.Errorf("%w: payment id or reason", model.ErrInvalidArgument)
	}
	return p.store.Refund(ctx, id, reason)
}

// Callback handles what VNPay sends to the IPN address: query is the raw query string. The answer is VNPay's
// RspCode and message; an error (the database) is for the caller to answer "99", so that VNPay sends it again.
func (p *Payment) Callback(ctx context.Context, provider, rawQuery string) (code, message string, err error) {
	q, perr := url.ParseQuery(rawQuery)
	if provider != "vnpay" || perr != nil {
		return "", "", fmt.Errorf("%w: callback", model.ErrInvalidArgument)
	}
	if p.vnpay == nil {
		return "", "", fmt.Errorf("%w: vnpay callbacks are not served", model.ErrConflict)
	}
	cb, ok := p.vnpay.Verify(q)
	if !ok { // kept as evidence, cut short: anyone can send these
		short, _ := json.Marshal(rawQuery[:min(len(rawQuery), 512)])
		return "97", "Invalid signature", p.store.Reject(ctx, "VNPAY", short)
	}
	payload, _ := json.Marshal(q)
	out, err := p.store.Callback(ctx, model.Callback{
		Provider: "VNPAY", Ref: cb.TxnRef, TransactionNo: cb.TransactionNo, Status: cb.TransactionStatus,
		Minor: cb.Minor, Paid: cb.Paid, Failed: cb.Failed, Payload: payload,
	})
	if err != nil {
		return "", "", err
	}
	if cb.Paid && (out == model.UnknownPayment || out == model.AmountMismatch) { // money taken that no order has: refunded by hand until B7.3
		p.log.ErrorContext(ctx, "vnpay took money that no payment explains", "txn_ref", cb.TxnRef, "transaction_no", cb.TransactionNo, "outcome", int(out), "paid_minor", cb.Minor)
	}
	return replies[out][0], replies[out][1], nil
}

// replies are VNPay's answers (RspCode, Message) to each outcome.
var replies = map[model.Outcome][2]string{
	model.Applied:        {"00", "Confirm Success"},
	model.UnknownPayment: {"01", "Order not found"},
	model.Duplicate:      {"02", "Order already confirmed"},
	model.AmountMismatch: {"04", "Invalid amount"},
}

// Settle is the sandbox shopper's result; false when the payment is not open.
func (p *Payment) Settle(ctx context.Context, id string, paid bool) (bool, error) {
	if !canonical(id) {
		return false, fmt.Errorf("%w: payment id", model.ErrInvalidArgument)
	}
	return p.store.Settle(ctx, id, paid)
}

// canonical says s is a UUID in its one lowercase form.
func canonical(s string) bool {
	u, err := uuid.Parse(s)
	return err == nil && u.String() == s
}
