package service_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

func TestAShopperReadsTheirOrderWithItsShipmentAndCancelReasonAndNobodyElseDoes(t *testing.T) {
	e := newEnv(t).sub(t)
	o := e.place("COD")
	if _, err := e.ship(uuid.New(), o.ID, "T1"); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.MyOrder(ctx, e.user, o.ID)
	if err != nil || got.Number != o.Number || got.Total != o.Total || len(got.Lines) != len(o.Lines) || got.Lines[0].Name != o.Lines[0].Name || got.PlacedAt.IsZero() ||
		got.Carrier != "GHN" || got.Tracking != "T1" || got.ShipStatus != "CREATED" || got.Recipient == "" || got.Phone == "" || got.Address == "" || got.DeliveredAt != nil {
		t.Fatalf("order %+v, %v", got, err)
	}
	if _, err := e.svc.MyOrder(ctx, uuid.NewString(), o.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("another shopper: %v, want NOT_FOUND", err)
	}
	if _, err := e.svc.MyOrder(ctx, e.user, uuid.NewString()); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown id: %v", err)
	}
	if _, err := e.svc.MyOrder(ctx, e.user, "x"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("bad id: %v", err)
	}
	e.exec(`UPDATE shipments SET status = 'CANCELLED' WHERE order_id = $1`, o.ID)
	e.exec(`UPDATE orders SET status = 'CANCELLED', cancelled_at = now(), cancel_reason = 'STAFF_CANCELLED' WHERE id = $1`, o.ID)
	if got, err = e.svc.MyOrder(ctx, e.user, o.ID); err != nil || got.CancelReason != "STAFF_CANCELLED" || got.CancelledAt == nil || got.Carrier != "" {
		t.Errorf("cancelled order %+v, %v", got, err)
	}
	e.exec(`UPDATE orders SET ship_recipient_name = NULL, ship_phone_e164 = NULL, ship_province_code = NULL, ship_ward_code = NULL, ship_street_line = NULL, ship_address_text = NULL, anonymized_at = now() WHERE id = $1`, o.ID)
	if got, err = e.svc.MyOrder(ctx, e.user, o.ID); err != nil || got.Recipient != "" || got.Phone != "" || got.Address != "" { // anonymised, still the shopper's
		t.Errorf("anonymised order %+v, %v", got, err)
	}
	e.exec(`UPDATE orders SET user_id = NULL WHERE id = $1`, o.ID) // what an account's deletion does
	if _, err = e.svc.MyOrder(ctx, e.user, o.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("after the account's deletion: %v", err)
	}
}

func TestMyOrdersPageThroughOrdersOfOneInstantWithoutAnotherShoppersAndCarryTheirLines(t *testing.T) {
	e := newEnv(t).sub(t)
	insert := `INSERT INTO orders (id, order_number, user_id, status, payment_method, subtotal, total, ship_recipient_name, ship_phone_e164, ship_province_code,
	             ship_ward_code, ship_street_line, ship_address_text, locale, placed_at)
	           SELECT gen_random_uuid(), 'M' || g || substr(md5(random()::text), 1, 6), $1, 'CONFIRMED', 'COD', 1000, 1000, 'n', '+84900000000', '01', '001', 's', 'a', 'vi', '2026-01-01'
	           FROM generate_series(1, $2) g`
	e.exec(insert, e.user, 45) // one placed_at, so only the id tells them apart
	e.exec(insert, uuid.NewString(), 5)
	seen, sizes, token := map[string]bool{}, []int{}, ""
	for range 4 {
		page, next, err := e.svc.MyOrders(ctx, e.user, 0, token) // 0: the default of 20
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range page {
			if seen[o.ID] {
				t.Fatalf("order %s on two pages", o.ID)
			}
			seen[o.ID] = true
		}
		sizes = append(sizes, len(page))
		if token = next; token == "" {
			break
		}
	}
	if len(seen) != 45 || len(sizes) != 3 || sizes[0] != 20 || sizes[2] != 5 {
		t.Errorf("pages %v hold %d orders, want 20, 20, 5", sizes, len(seen))
	}
	if page, next, err := e.svc.MyOrders(ctx, uuid.NewString(), 20, ""); err != nil || len(page) != 0 || next != "" {
		t.Errorf("a shopper with no order: %v, %q, %v", page, next, err)
	}
	for _, bad := range []struct {
		size  int32
		token string
	}{{51, ""}, {-1, ""}, {20, "garbage"}} {
		if _, _, err := e.svc.MyOrders(ctx, e.user, bad.size, bad.token); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%+v: %v, want INVALID_ARGUMENT", bad, err)
		}
	}

	f := newEnv(t).sub(t) // a shopper whose orders have lines
	a, b := f.place("COD"), f.place("COD")
	page, _, err := f.svc.MyOrders(ctx, f.user, 20, "")
	if err != nil || len(page) != 2 || len(page[0].Lines) != 1 || len(page[1].Lines) != 1 || page[0].ID == page[1].ID || page[0].ID != b.ID && page[0].ID != a.ID {
		t.Errorf("orders with lines: %+v, %v", page, err)
	}
}

func TestMyLoyaltyIsTheSpendablePoints(t *testing.T) {
	e := newEnv(t).sub(t)
	if n, err := e.svc.MyLoyalty(ctx, e.user); err != nil || n != 0 {
		t.Fatalf("no points: %d, %v", n, err)
	}
	e.givePoints(300, 30)
	e.givePoints(200, -1) // past its date
	if n, err := e.svc.MyLoyalty(ctx, e.user); err != nil || n != 300 {
		t.Errorf("points = %d, %v, want 300", n, err)
	}
}

func TestOnlyTheBuyerOfADeliveredOrderMayReviewItsProducts(t *testing.T) {
	e := newEnv(t).sub(t)
	o, _ := e.delivered("COD")
	product := o.Lines[0].ProductID
	if err := e.svc.CheckPurchase(ctx, e.user, o.ID, product); err != nil {
		t.Fatalf("buyer: %v", err)
	}
	pending := e.place("COD") // CONFIRMED, not delivered
	gift := e.place("COD")
	e.exec(`UPDATE order_items SET is_gift = true, unit_price = 0, line_total = 0 WHERE order_id = $1`, gift.ID)
	e.exec(`UPDATE orders SET status = 'DELIVERED', delivered_at = now() WHERE id = $1`, gift.ID)
	old := e.place("COD")
	e.exec(`UPDATE orders SET status = 'DELIVERED', delivered_at = now() - interval '91 days' WHERE id = $1`, old.ID)
	returned := e.place("COD")
	e.exec(`UPDATE orders SET status = 'RETURNED', delivered_at = now() WHERE id = $1`, returned.ID)
	for name, tc := range map[string]struct{ user, order, product string }{
		"another shopper": {uuid.NewString(), o.ID, product},
		"returned":        {e.user, returned.ID, returned.Lines[0].ProductID},
		"not delivered":   {e.user, pending.ID, pending.Lines[0].ProductID},
		"a gift":          {e.user, gift.ID, gift.Lines[0].ProductID},
		"too long ago":    {e.user, old.ID, old.Lines[0].ProductID},
		"another product": {e.user, o.ID, uuid.NewString()},
		"unknown order":   {e.user, uuid.NewString(), product},
	} {
		if err := e.svc.CheckPurchase(ctx, tc.user, tc.order, tc.product); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s: %v, want NOT_FOUND", name, err)
		}
	}
	if err := e.svc.CheckPurchase(ctx, e.user, "x", product); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("bad id: %v", err)
	}
}
