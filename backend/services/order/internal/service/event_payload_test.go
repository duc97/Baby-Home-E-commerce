package service_test

import (
	"testing"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

// payload decodes the order's one outbox event of the type into msg.
func (e *env) payload(orderID, typ string, msg proto.Message) {
	e.t.Helper()
	var b []byte
	if err := e.pool.QueryRow(ctx, `SELECT payload FROM outbox WHERE aggregate_id = $1 AND event_type = $2`, orderID, typ).Scan(&b); err != nil {
		e.t.Fatalf("%s of %s: %v", typ, orderID, err)
	}
	if err := proto.Unmarshal(b, msg); err != nil {
		e.t.Fatal(err)
	}
}

// shippedTo ships the order and has the carrier say the last word (DELIVERED or RETURNED).
func (e *env) shippedTo(orderID, tracking, last string) {
	e.t.Helper()
	staff := uuid.New()
	e.backdate(orderID)
	if _, err := e.ship(staff, orderID, tracking); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.carrier(staff, tracking, last, 10); err != nil {
		e.t.Fatal(err)
	}
}

func TestOrderEventsCarryTheShopperAndTheLines(t *testing.T) {
	e := newEnv(t).sub(t)
	// A voucher takes 100 off the line, so its total is not unit_price * qty.
	voucher := e.withVoucher(e.user, e.voucher("FIXED", 100, "", ""), "COD", model.Line{SkuID: skuA, Qty: 3, ExpectedPrice: 1000}).Order
	for name, c := range map[string]struct {
		o         *model.Order
		wantTotal int64
	}{"plain": {e.create(e.user, newKey(), 3).Order, 3000}, "with a voucher": {voucher, 2900}} {
		t.Run("order.confirmed has the lines as they were bought, "+name, func(t *testing.T) {
			var ev eventsv1.OrderConfirmed
			e.payload(c.o.ID, "order.confirmed", &ev)
			if ev.GetUserId() != e.user {
				t.Errorf("user_id %q, want %q", ev.GetUserId(), e.user)
			}
			rows, err := e.pool.Query(ctx, `SELECT product_id::text, sku_id::text, qty, unit_price, line_total, is_gift, flash_sale_id IS NOT NULL
				FROM order_items WHERE order_id = $1 ORDER BY line_no`, c.o.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var sum int64
			i := 0
			for ; rows.Next(); i++ {
				var want eventsv1.OrderLine
				if err := rows.Scan(&want.ProductId, &want.SkuId, &want.Quantity, &want.UnitPriceVnd, &want.LineTotalVnd, &want.IsGift, &want.IsFlashSale); err != nil {
					t.Fatal(err)
				}
				if i >= len(ev.GetLines()) || !proto.Equal(ev.GetLines()[i], &want) {
					t.Fatalf("line %d: event has %v, order_items has %v", i, ev.GetLines(), &want)
				}
				sum += want.LineTotalVnd
			}
			if i != 1 || i != len(ev.GetLines()) {
				t.Fatalf("%d lines in order_items, %d in the event, want 1", i, len(ev.GetLines()))
			}
			if sum != c.wantTotal {
				t.Errorf("the line is worth %d, want %d", sum, c.wantTotal)
			}
			// shipping is not on the lines: they add up to what the order's discounts leave of its subtotal
			if left := e.count(`SELECT (subtotal - voucher_discount - points_discount)::int FROM orders WHERE id = $1`, c.o.ID); int64(left) != sum {
				t.Errorf("the lines add up to %d, the subtotal less discounts is %d", sum, left)
			}
		})
	}
	t.Run("order.cancelled, order.delivered and order.returned name the shopper", func(t *testing.T) {
		c := e.place("MOMO")
		if err := e.svc.PaymentFailed(ctx, c.ID); err != nil {
			t.Fatal(err)
		}
		var cancelled eventsv1.OrderCancelled
		e.payload(c.ID, "order.cancelled", &cancelled)
		d, r := e.place("COD"), e.place("COD")
		e.shippedTo(d.ID, "P1", "DELIVERED")
		e.shippedTo(r.ID, "P2", "RETURNED")
		var delivered eventsv1.OrderDelivered
		var returned eventsv1.OrderReturned
		e.payload(d.ID, "order.delivered", &delivered)
		e.payload(r.ID, "order.returned", &returned)
		for name, got := range map[string]string{"cancelled": cancelled.GetUserId(), "delivered": delivered.GetUserId(), "returned": returned.GetUserId()} {
			if got != e.user {
				t.Errorf("order.%s user_id %q, want %q", name, got, e.user)
			}
		}
	})
	t.Run("an order of a deleted account says no one, not a stale id", func(t *testing.T) {
		o := e.place("COD")
		if _, err := e.pool.Exec(ctx, `UPDATE orders SET user_id = NULL WHERE id = $1`, o.ID); err != nil {
			t.Fatal(err)
		}
		e.shippedTo(o.ID, "P3", "DELIVERED")
		var ev eventsv1.OrderDelivered
		e.payload(o.ID, "order.delivered", &ev)
		if ev.GetUserId() != "" {
			t.Errorf("user_id %q, want empty", ev.GetUserId())
		}
	})
}
