// Package events turns the order and payment events notification listens to into queued messages. An event holds ids and a
// reason only; the shopper's phone and the order's details are asked for when the message is sent.
package events

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/consume"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	paymentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/payment/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/model"
)

// Queue is where a message goes (repository.Notifications).
type Queue interface {
	Enqueue(ctx context.Context, tx pgx.Tx, n model.New) error
}

// Listener queues messages for the events it is given. An event older than MaxAge is recorded as skipped (STALE): a consumer
// starting for the first time, or after a long outage, is handed days of events, and "your order is confirmed" about last
// week's order is worse than nothing.
type Listener struct {
	Queue  Queue
	MaxAge time.Duration
	Now    func() time.Time
}

func (l Listener) queue(ctx context.Context, tx pgx.Tx, id string, at *timestamppb.Timestamp, n model.New) error {
	if uuid.Validate(id) != nil || uuid.Validate(n.OrderID) != nil || at == nil { // a missing time would read as 1970 and look stale
		return fmt.Errorf("%s event without event_id, order_id or occurred_at", n.Template)
	}
	n.EventID = id
	if l.Now().Sub(at.AsTime()) > l.MaxAge {
		n.Skip = "STALE"
	}
	return l.Queue.Enqueue(ctx, tx, n)
}

// Orders handles order.confirmed and order.cancelled. An order cancelled because the shopper never paid (PAYMENT_FAILED,
// PAYMENT_EXPIRED) gets no message: they walked away from it, and every message costs money.
func (l Listener) Orders() consume.Handler {
	return func(ctx context.Context, tx pgx.Tx, msg jetstream.Msg) error {
		switch msg.Subject() {
		case "order.confirmed":
			var ev orderv1.OrderConfirmed
			if err := proto.Unmarshal(msg.Data(), &ev); err != nil {
				return fmt.Errorf("order.confirmed payload: %w", err)
			}
			return l.queue(ctx, tx, ev.GetEventId(), ev.GetOccurredAt(), model.New{OrderID: ev.GetOrderId(), Template: model.OrderConfirmed})
		case "order.cancelled":
			var ev orderv1.OrderCancelled
			if err := proto.Unmarshal(msg.Data(), &ev); err != nil {
				return fmt.Errorf("order.cancelled payload: %w", err)
			}
			if r := ev.GetReason(); r == "PAYMENT_FAILED" || r == "PAYMENT_EXPIRED" {
				return nil
			}
			return l.queue(ctx, tx, ev.GetEventId(), ev.GetOccurredAt(), model.New{OrderID: ev.GetOrderId(), Template: model.OrderCancelled, Params: map[string]string{"reason": ev.GetReason()}})
		}
		return fmt.Errorf("unexpected subject %q", msg.Subject())
	}
}

// Payments handles payment.refunded: the amount that was given back is the event's, not the order's total.
func (l Listener) Payments() consume.Handler {
	return func(ctx context.Context, tx pgx.Tx, msg jetstream.Msg) error {
		var ev paymentv1.PaymentRefunded
		if err := proto.Unmarshal(msg.Data(), &ev); err != nil {
			return fmt.Errorf("payment.refunded payload: %w", err)
		}
		return l.queue(ctx, tx, ev.GetEventId(), ev.GetOccurredAt(), model.New{OrderID: ev.GetOrderId(), Template: model.PaymentRefunded,
			Params: map[string]string{"reason": ev.GetReason(), "amount_vnd": strconv.FormatInt(ev.GetAmountVnd(), 10)}})
	}
}
