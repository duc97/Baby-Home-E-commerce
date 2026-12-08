package handler

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/consume"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

const handleTimeout = 20 * time.Second // under the consumer's 30-second AckWait

// FlashSaleEnded handles order.flash_sale_ended. EndFlashSale commits in its own transaction and is
// safe to repeat, so the consumer's transaction only carries the event id.
func FlashSaleEnded(uc interface {
	EndFlashSale(ctx context.Context, id, skuID string) error
}) consume.Handler {
	return func(ctx context.Context, _ pgx.Tx, msg jetstream.Msg) error {
		ctx, cancel := context.WithTimeout(ctx, handleTimeout)
		defer cancel()
		var ev eventsv1.FlashSaleEnded
		if err := proto.Unmarshal(msg.Data(), &ev); err != nil {
			return fmt.Errorf("order.flash_sale_ended payload: %w", err)
		}
		if ev.GetFlashSaleId() == "" {
			return errors.New("order.flash_sale_ended payload: no flash_sale_id")
		}
		return uc.EndFlashSale(ctx, ev.GetFlashSaleId(), ev.GetSkuId())
	}
}

// OrderCancelled handles order.cancelled and OrderReturned order.returned: stock sold to the order goes back (Restock),
// whichever way the order was cancelled. An order that never reached Commit has nothing to put back, which is no failure.
func OrderCancelled(uc restocker) consume.Handler { return restock(uc, &eventsv1.OrderCancelled{}) }

// OrderReturned is the same for order.returned: the goods came back.
func OrderReturned(uc restocker) consume.Handler { return restock(uc, &eventsv1.OrderReturned{}) }

type restocker interface {
	Restock(ctx context.Context, orderID string) error
}

// restock decodes ev, a message whose field 3 is the order id, and puts that order's stock back.
func restock(uc restocker, ev interface {
	proto.Message
	GetOrderId() string
}) consume.Handler {
	return func(ctx context.Context, _ pgx.Tx, msg jetstream.Msg) error {
		ctx, cancel := context.WithTimeout(ctx, handleTimeout)
		defer cancel()
		if err := proto.Unmarshal(msg.Data(), ev); err != nil || ev.GetOrderId() == "" {
			return fmt.Errorf("%T payload: %v", ev, err)
		}
		if err := uc.Restock(ctx, ev.GetOrderId()); err != nil && !errors.Is(err, model.ErrNotFound) {
			return err
		}
		return nil
	}
}
