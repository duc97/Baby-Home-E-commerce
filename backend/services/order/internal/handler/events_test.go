package handler_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/payment/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/handler"
)

type fakePayments struct{ calls []string }

func (f *fakePayments) PaymentSucceeded(_ context.Context, paymentID, orderID string, amount int64) error {
	f.calls = append(f.calls, fmt.Sprintf("succeeded %s %s %d", paymentID, orderID, amount))
	return nil
}

func (f *fakePayments) PaymentFailed(_ context.Context, orderID string) error {
	f.calls = append(f.calls, "failed "+orderID)
	return nil
}

// msg is a message with only what the handler reads.
type msg struct {
	jetstream.Msg
	subject string
	data    []byte
}

func (m msg) Subject() string { return m.subject }
func (m msg) Data() []byte    { return m.data }

func TestPaymentEventsReachTheUseCases(t *testing.T) {
	succeeded, _ := proto.Marshal(&eventsv1.PaymentSucceeded{PaymentId: "p1", OrderId: "o1", AmountVnd: 7})
	failed, _ := proto.Marshal(&eventsv1.PaymentFailed{PaymentId: "p1", OrderId: "o2"})
	f := new(fakePayments)
	h := handler.PaymentEvents(f)
	for _, m := range []msg{{subject: "payment.succeeded", data: succeeded}, {subject: "payment.failed", data: failed}} {
		if err := h(context.Background(), nil, m); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.calls) != 2 || f.calls[0] != "succeeded p1 o1 7" || f.calls[1] != "failed o2" {
		t.Errorf("calls = %q", f.calls)
	}
}

func TestAnEventThatCannotBeReadIsAnError(t *testing.T) {
	empty, _ := proto.Marshal(&eventsv1.PaymentSucceeded{})
	f := new(fakePayments)
	for name, m := range map[string]msg{
		"garbage":          {subject: "payment.succeeded", data: []byte{0xff, 0xff}},
		"no ids":           {subject: "payment.succeeded", data: empty},
		"a failure, no id": {subject: "payment.failed", data: empty},
		"another subject":  {subject: "payment.refunded", data: empty},
	} {
		if err := handler.PaymentEvents(f)(context.Background(), nil, m); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("calls = %q", f.calls)
	}
}
