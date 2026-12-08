package handler

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/consume"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/payment/v1"
)

const handleTimeout = 25 * time.Second

// PaymentUseCases is what the payment events need from the service layer.
type PaymentUseCases interface {
	PaymentSucceeded(ctx context.Context, paymentID, orderID string, amount int64) error
	PaymentFailed(ctx context.Context, orderID string) error
}

// PaymentEvents handles payment.succeeded and payment.failed. The service settles the order in its own
// transaction and is safe to repeat, so the consumer's transaction only carries the event id.
func PaymentEvents(uc PaymentUseCases) consume.Handler {
	return func(ctx context.Context, _ pgx.Tx, msg jetstream.Msg) error {
		ctx, cancel := context.WithTimeout(ctx, handleTimeout) // under the consumer's 30-second AckWait
		defer cancel()
		switch msg.Subject() {
		case "payment.succeeded":
			var ev eventsv1.PaymentSucceeded
			if err := proto.Unmarshal(msg.Data(), &ev); err != nil || ev.GetOrderId() == "" || ev.GetPaymentId() == "" {
				return fmt.Errorf("payment.succeeded payload: %v", err)
			}
			return uc.PaymentSucceeded(ctx, ev.GetPaymentId(), ev.GetOrderId(), ev.GetAmountVnd())
		case "payment.failed":
			var ev eventsv1.PaymentFailed
			if err := proto.Unmarshal(msg.Data(), &ev); err != nil || ev.GetOrderId() == "" {
				return fmt.Errorf("payment.failed payload: %v", err)
			}
			return uc.PaymentFailed(ctx, ev.GetOrderId())
		}
		return fmt.Errorf("unexpected subject %q", msg.Subject())
	}
}
