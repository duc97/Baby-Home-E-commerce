// Package repository is payment's Postgres access; only it may import the sqlc-generated package.
package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/payment/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/repository/sqlcdb"
)

// Payment keeps payments and refunds (docs/database-design.html §6.1).
type Payment struct {
	pool *pgxpool.Pool // not a DBTX: transactions are begun here
	q    *sqlcdb.Queries
}

// NewPayment uses the pool.
func NewPayment(pool *pgxpool.Pool) *Payment { return &Payment{pool: pool, q: sqlcdb.New(pool)} }

// Create opens the payment p of an order unless the order has one, and returns the order's payment:
// the caller compares it with what it asked for.
func (r *Payment) Create(ctx context.Context, p model.Payment, expires time.Time) (model.Payment, error) {
	err := r.q.InsertPayment(ctx, sqlcdb.InsertPaymentParams{ID: newID(), OrderID: p.OrderID, Method: p.Method, Status: p.Status, Amount: p.Amount, ExpiresAt: &expires})
	if err != nil {
		return model.Payment{}, fmt.Errorf("insert payment: %w", err)
	}
	return r.ByOrder(ctx, p.OrderID)
}

// ByOrder returns the payment of an order, or model.ErrNotFound.
func (r *Payment) ByOrder(ctx context.Context, orderID string) (model.Payment, error) {
	row, err := r.q.GetOrderPayment(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Payment{}, model.ErrNotFound
	}
	return model.Payment{ID: row.ID, OrderID: row.OrderID, Method: row.Method, Status: row.Status, Amount: row.Amount}, wrap("get payment", err)
}

// Settle records the result of an online payment and its event, in one transaction. It is false when
// the payment is not open (the result came before, or there is no such payment): nothing changed.
func (r *Payment) Settle(ctx context.Context, id string, paid bool) (bool, error) {
	changed := false
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) (err error) {
		changed, err = r.settle(ctx, tx, id, paid, "")
		return err
	})
	return changed && err == nil, err
}

// settle is Settle inside the caller's transaction; transactionNo is the gateway's, kept when given.
func (r *Payment) settle(ctx context.Context, tx pgx.Tx, id string, paid bool, transactionNo string) (bool, error) {
	status, event := "FAILED", "payment.failed"
	if paid {
		status, event = "SUCCEEDED", "payment.succeeded"
	}
	params := sqlcdb.SettlePaymentParams{ID: id, Status: status}
	if transactionNo != "" {
		params.TransactionNo = &transactionNo
	}
	row, err := r.q.WithTx(tx).SettlePayment(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("settle payment: %w", err)
	}
	var ev outbox.Event = &eventsv1.PaymentFailed{EventId: newID(), OccurredAt: timestamppb.Now(), PaymentId: id, OrderId: row.OrderID, AmountVnd: row.Amount}
	if paid {
		ev = &eventsv1.PaymentSucceeded{EventId: newID(), OccurredAt: timestamppb.Now(), PaymentId: id, OrderId: row.OrderID, AmountVnd: row.Amount}
	}
	return true, outbox.Append(ctx, tx, "payment", id, event, ev)
}

// Callback keeps a gateway's callback (its signature was good) and applies it to the payment it is about, in one
// transaction: the answer to the gateway is sent only after this commits. The payment is locked first, so two copies
// of one callback take turns and the second is a Duplicate.
func (r *Payment) Callback(ctx context.Context, cb model.Callback) (model.Outcome, error) {
	out := model.Applied
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		p, err := q.LockPaymentByRef(ctx, sqlcdb.LockPaymentByRefParams{Method: cb.Provider, Ref: &cb.Ref})
		found := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("lock payment: %w", err)
		}
		in := sqlcdb.InsertCallbackParams{ID: newID(), Provider: cb.Provider, DedupKey: cb.Ref + ":" + cb.Status, Payload: cb.Payload}
		matches := found && cb.Minor == p.Amount*100
		if found {
			in.PaymentID, in.AmountMatches = &p.ID, &matches
		}
		if n, err := q.InsertCallback(ctx, in); err != nil || n == 0 {
			out = model.Duplicate
			return wrap("insert callback", err)
		}
		switch {
		case !found:
			out = model.UnknownPayment
		case !matches: // a retry gets "already confirmed": the amount cannot change, and the service logs the money for a manual refund
			out = model.AmountMismatch
		case cb.Paid || cb.Failed:
			if changed, err := r.settle(ctx, tx, p.ID, cb.Paid, cb.TransactionNo); err != nil || !changed {
				out = model.Duplicate
				return err
			}
		}
		return nil
	})
	return out, err
}

// Reject keeps a callback that is not the gateway's (bad signature) as evidence, within a rate cap.
func (r *Payment) Reject(ctx context.Context, provider string, payload []byte) error {
	return wrap("insert rejected callback", r.q.InsertRejectedCallback(ctx, sqlcdb.InsertRejectedCallbackParams{ID: newID(), Provider: provider, Payload: payload}))
}

// CloseOrder closes the open payments of a cancelled or returned order and refunds one that was paid for refundReason (the
// order's own refund of late money is the same refund: asked twice it happens once), inside the caller's transaction.
func (r *Payment) CloseOrder(ctx context.Context, tx pgx.Tx, orderID, refundReason string) error {
	q := r.q.WithTx(tx)
	if err := q.CloseOrderPayments(ctx, orderID); err != nil {
		return wrap("close payments", err)
	}
	paid, err := q.PaidPaymentOfOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return wrap("find paid payment", err)
	}
	return r.refund(ctx, tx, paid, refundReason)
}

// CancelRefundReason is the refund reason for an order cancelled for the order's cancel reason.
func CancelRefundReason(cancelReason string) string {
	if cancelReason == "OUT_OF_STOCK" {
		return "OUT_OF_STOCK_AFTER_PAYMENT"
	}
	return "ORDER_CANCELLED"
}

// refundNamespace derives a payment's refund key: one full refund per payment.
var refundNamespace = uuid.MustParse("6b1f5c0e-2f0a-4a53-9a34-3d6f2a2f7c11")

// Refund gives back the whole of a paid payment once and writes payment.refunded; asked again it does
// nothing. model.ErrNotFound / model.ErrConflict: no such payment / nothing was paid.
func (r *Payment) Refund(ctx context.Context, id, reason string) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error { return r.refund(ctx, tx, id, reason) })
}

func (r *Payment) refund(ctx context.Context, tx pgx.Tx, id, reason string) error {
	q := r.q.WithTx(tx)
	p, err := q.LockPayment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock payment: %w", err)
	}
	if p.Status != "SUCCEEDED" && p.Status != "SUCCEEDED_ORPHAN" {
		return model.ErrConflict
	}
	n, err := q.InsertRefund(ctx, sqlcdb.InsertRefundParams{ID: newID(), PaymentID: id, Amount: p.Amount, Reason: reason, IdempotencyKey: uuid.NewSHA1(refundNamespace, []byte(id)).String()})
	if err != nil || n == 0 { // 0: refunded before
		return wrap("insert refund", err)
	}
	if err := q.AddRefunded(ctx, sqlcdb.AddRefundedParams{ID: id, Amount: p.Amount}); err != nil {
		return fmt.Errorf("add refunded: %w", err)
	}
	return outbox.Append(ctx, tx, "payment", id, "payment.refunded",
		&eventsv1.PaymentRefunded{EventId: newID(), OccurredAt: timestamppb.Now(), PaymentId: id, OrderId: p.OrderID, AmountVnd: p.Amount, Reason: reason})
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }

func wrap(what string, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}
