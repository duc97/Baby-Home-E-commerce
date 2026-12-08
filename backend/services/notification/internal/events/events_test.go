package events_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/consume"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	paymentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/payment/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/events"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/model"
)

var now = time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)

type queue struct{ got []model.New }

func (q *queue) Enqueue(_ context.Context, _ pgx.Tx, n model.New) error {
	q.got = append(q.got, n)
	return nil
}

// msg is a message with only the parts the handlers read; the rest is the embedded nil interface's.
type msg struct {
	jetstream.Msg
	subject string
	data    []byte
}

func (m msg) Subject() string { return m.subject }
func (m msg) Data() []byte    { return m.data }

func event(t *testing.T, subject string, m proto.Message) msg {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return msg{subject: subject, data: b}
}

func setup() (events.Listener, *queue) {
	q := &queue{}
	return events.Listener{Queue: q, MaxAge: time.Hour, Now: func() time.Time { return now }}, q
}

func at(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(now.Add(-d)) }

func TestOrderAndPaymentEventsBecomeMessagesWithTheirOwnValues(t *testing.T) {
	l, q := setup()
	ev, order := uuid.NewString(), uuid.NewString()
	for _, h := range []struct {
		h consume.Handler
		m msg
	}{
		{l.Orders(), event(t, "order.confirmed", &orderv1.OrderConfirmed{EventId: ev, OccurredAt: at(time.Minute), OrderId: order})},
		{l.Orders(), event(t, "order.cancelled", &orderv1.OrderCancelled{EventId: ev, OccurredAt: at(time.Minute), OrderId: order, Reason: "OUT_OF_STOCK"})},
		{l.Payments(), event(t, "payment.refunded", &paymentv1.PaymentRefunded{EventId: ev, OccurredAt: at(time.Minute), OrderId: order, AmountVnd: 120000, Reason: "ORDER_CANCELLED"})},
	} {
		if err := h.h(context.Background(), nil, h.m); err != nil {
			t.Fatal(err)
		}
	}
	want := []model.New{
		{EventID: ev, OrderID: order, Template: model.OrderConfirmed},
		{EventID: ev, OrderID: order, Template: model.OrderCancelled, Params: map[string]string{"reason": "OUT_OF_STOCK"}},
		{EventID: ev, OrderID: order, Template: model.PaymentRefunded, Params: map[string]string{"reason": "ORDER_CANCELLED", "amount_vnd": "120000"}},
	}
	if len(q.got) != 3 {
		t.Fatalf("%d messages, want 3", len(q.got))
	}
	for i, w := range want {
		g := q.got[i]
		if g.EventID != w.EventID || g.OrderID != w.OrderID || g.Template != w.Template || g.Skip != "" || len(g.Params) != len(w.Params) {
			t.Errorf("%d: %+v, want %+v", i, g, w)
		}
		for k, v := range w.Params {
			if g.Params[k] != v {
				t.Errorf("%d: %s = %q, want %q", i, k, g.Params[k], v)
			}
		}
	}
}

// A shopper who never paid walked away from the order: no message.
func TestAnOrderCancelledForANonPaymentIsNotMessaged(t *testing.T) {
	l, q := setup()
	for _, reason := range []string{"PAYMENT_FAILED", "PAYMENT_EXPIRED"} {
		m := event(t, "order.cancelled", &orderv1.OrderCancelled{EventId: uuid.NewString(), OccurredAt: at(time.Minute), OrderId: uuid.NewString(), Reason: reason})
		if err := l.Orders()(context.Background(), nil, m); err != nil {
			t.Fatal(err)
		}
	}
	if len(q.got) != 0 {
		t.Errorf("%d messages for orders nobody paid for", len(q.got))
	}
}

// A consumer handed last week's events must not send them.
func TestAnOldEventIsRecordedAsStaleNotSent(t *testing.T) {
	l, q := setup()
	m := event(t, "order.confirmed", &orderv1.OrderConfirmed{EventId: uuid.NewString(), OccurredAt: at(2 * time.Hour), OrderId: uuid.NewString()})
	if err := l.Orders()(context.Background(), nil, m); err != nil || len(q.got) != 1 || q.got[0].Skip != "STALE" {
		t.Errorf("%+v, %v", q.got, err)
	}
}

func TestAnEventThatCannotBeUsedIsAnErrorSoItIsNotLost(t *testing.T) {
	l, q := setup()
	for name, m := range map[string]msg{
		"no event id":     event(t, "order.confirmed", &orderv1.OrderConfirmed{OccurredAt: at(time.Minute), OrderId: uuid.NewString()}),
		"no occurred_at":  event(t, "order.confirmed", &orderv1.OrderConfirmed{EventId: uuid.NewString(), OrderId: uuid.NewString()}),
		"no order":        event(t, "order.confirmed", &orderv1.OrderConfirmed{EventId: uuid.NewString(), OccurredAt: at(time.Minute)}),
		"garbage":         {subject: "order.confirmed", data: []byte{0xff, 0xff}},
		"another subject": event(t, "order.created", &orderv1.OrderConfirmed{}),
	} {
		if err := l.Orders()(context.Background(), nil, m); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if len(q.got) != 0 {
		t.Errorf("%d messages from events that are no good", len(q.got))
	}
}
