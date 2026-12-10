package service_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

// returnType reads the return_type of the order's one order.returned event.
func (e *env) returnType(orderID string) string {
	e.t.Helper()
	var payload []byte
	if err := e.pool.QueryRow(ctx, `SELECT payload FROM outbox WHERE aggregate_id = $1 AND event_type = 'order.returned'`, orderID).Scan(&payload); err != nil {
		e.t.Fatal(err)
	}
	var ev eventsv1.OrderReturned
	if err := proto.Unmarshal(payload, &ev); err != nil {
		e.t.Fatal(err)
	}
	return ev.GetReturnType()
}

// ship records a waybill for the order and returns its id.
func (e *env) ship(staff uuid.UUID, orderID, tracking string) (model.Shipment, error) {
	e.t.Helper()
	return e.svc.CreateShipment(ctx, staff, orderID, model.Shipment{Carrier: "GHN", Tracking: tracking, WeightGrams: 500, Fee: 20000})
}

// carrier says what the carrier did to the tracking code, minutes after the order was confirmed.
func (e *env) carrier(staff uuid.UUID, tracking, status string, minutes int) (model.ShipmentResult, error) {
	e.t.Helper()
	return e.svc.RecordShipmentEvent(ctx, staff, model.ShipmentEvent{Carrier: "GHN", Tracking: tracking, Status: status, At: time.Now().Add(time.Duration(minutes-60) * time.Minute)})
}

// backdate moves the confirmation of an order an hour back, so the carrier's events may have happened since.
func (e *env) backdate(id string) {
	e.t.Helper()
	if _, err := e.pool.Exec(ctx, `UPDATE orders SET confirmed_at = now() - interval '1 hour' WHERE id = $1`, id); err != nil {
		e.t.Fatal(err)
	}
}

func TestAReturnedOrderWalksTheShippingStatuses(t *testing.T) {
	e := newEnv(t).sub(t)
	staff := uuid.New()
	o := e.place("COD")
	e.backdate(o.ID)
	sh, err := e.ship(staff, o.ID, "gh123.a")
	if err != nil || sh.CODAmount != o.Total {
		t.Fatalf("ship: %+v, %v (order total %d)", sh, err, o.Total)
	}
	if again, err := e.ship(staff, o.ID, "GH123.A"); err != nil || again.ID != sh.ID {
		t.Errorf("the same waybill again: %+v, %v, want the same shipment", again, err)
	}
	if _, err := e.ship(staff, o.ID, "OTHER"); !errors.Is(err, model.ErrShipmentExists) {
		t.Errorf("a second live shipment: %v", err)
	}
	for i, want := range []struct{ status, order string }{{"PICKED_UP", "SHIPPED"}, {"IN_TRANSIT", "SHIPPED"}, {"DELIVERY_FAILED", "DELIVERY_FAILED"}, {"IN_TRANSIT", "DELIVERY_FAILED"}, {"RETURNING_TO_SENDER", "RETURNING_TO_SENDER"}} {
		if res, err := e.carrier(staff, "GH123.A", want.status, 10+i); err != nil || !res.Applied || res.Order != want.order {
			t.Fatalf("%s: %+v, %v, want the order %s", want.status, res, err, want.order)
		}
	}
	if e.events(o.ID, "order.returned") != 0 {
		t.Fatal("returned before it came back")
	}
	for range 3 { // the staff's double click, and then some
		if _, err := e.carrier(staff, "GH123.A", "RETURNED", 20); err != nil {
			t.Fatal(err)
		}
	}
	if e.status(o.ID) != "RETURNED" || e.events(o.ID, "order.returned") != 1 || e.events(o.ID, "order.cancelled") != 0 {
		t.Errorf("status %s, %d order.returned, %d order.cancelled", e.status(o.ID), e.events(o.ID, "order.returned"), e.events(o.ID, "order.cancelled"))
	}
	if got := e.returnType(o.ID); got != model.ReturnDeliveryFailed {
		t.Errorf("return_type %q, want %q: the goods came back undelivered", got, model.ReturnDeliveryFailed)
	}
	if n := e.events(o.ID, "order.delivered"); n != 0 {
		t.Errorf("%d order.delivered for an order that never arrived", n)
	}
	if n := e.count(`SELECT count(*) FROM shipment_events WHERE shipment_id = $1`, sh.ID); n != 6 {
		t.Errorf("%d shipment events, want 6 (the repeats are recorded once)", n)
	}
	if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE entity_id = $1 AND actor_user_id = $2 AND action = 'shipment.event' AND after::text NOT LIKE '%GH123%'`, sh.ID, staff); n != 6 {
		t.Errorf("%d audit rows for the events, want 6, none holding the tracking code", n)
	}
}

func TestADeliveredOrderEarnsItsPointsOnce(t *testing.T) {
	e := newEnv(t).sub(t)
	staff := uuid.New()
	o := e.place("COD")
	e.backdate(o.ID)
	if _, err := e.ship(staff, o.ID, "D1"); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-30 * time.Minute).Truncate(time.Microsecond)
	if res, err := e.svc.RecordShipmentEvent(ctx, staff, model.ShipmentEvent{Carrier: "GHN", Tracking: "D1", Status: "DELIVERED", At: at}); err != nil || res.Order != "DELIVERED" {
		t.Fatalf("deliver straight from CREATED: %+v, %v", res, err)
	}
	var got time.Time
	if err := e.pool.QueryRow(ctx, `SELECT delivered_at FROM orders WHERE id = $1`, o.ID).Scan(&got); err != nil || !got.Equal(at) {
		t.Errorf("delivered_at %v, %v, want the time the staff gave, %v", got, err, at)
	}
	if n := e.count(`SELECT count(*) FROM loyalty_lots WHERE order_id = $1`, o.ID); n != 1 {
		t.Errorf("%d lots, want 1", n)
	}
	if n := e.events(o.ID, "order.delivered"); n != 1 {
		t.Errorf("%d order.delivered, want 1", n)
	}
	// the shipment is over: a later word from the carrier, and the same one again, change nothing
	if res, err := e.carrier(staff, "D1", "DELIVERED", 55); err != nil || res.Applied {
		t.Errorf("a second DELIVERED: %+v, %v", res, err)
	}
	if res, err := e.carrier(staff, "D1", "IN_TRANSIT", 58); err != nil || res.Applied || res.Order != "DELIVERED" || res.Shipment != "DELIVERED" {
		t.Errorf("IN_TRANSIT after DELIVERED: %+v, %v", res, err)
	}
	if n := e.events(o.ID, "order.delivered"); n != 1 {
		t.Errorf("%d order.delivered after the repeats, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM loyalty_lots WHERE order_id = $1`, o.ID); n != 1 {
		t.Errorf("%d lots after the repeats, want 1", n)
	}
}

func TestAnOldEventNeverOverwritesANewerOne(t *testing.T) {
	e := newEnv(t).sub(t)
	staff := uuid.New()
	o := e.place("COD")
	e.backdate(o.ID)
	if _, err := e.ship(staff, o.ID, "O1"); err != nil {
		t.Fatal(err)
	}
	if res, err := e.carrier(staff, "O1", "DELIVERY_FAILED", 40); err != nil || !res.Applied {
		t.Fatal(res, err)
	}
	if res, err := e.carrier(staff, "O1", "IN_TRANSIT", 30); err != nil || res.Applied || res.Shipment != "DELIVERY_FAILED" || res.Order != "DELIVERY_FAILED" {
		t.Errorf("an older event: %+v, %v", res, err)
	}
	if n := e.count(`SELECT count(*) FROM shipment_events WHERE shipment_id = (SELECT id FROM shipments WHERE order_id = $1)`, o.ID); n != 2 {
		t.Errorf("%d events, want both recorded", n)
	}
	if res, err := e.carrier(staff, "O1", "IN_TRANSIT", 40); err != nil || !res.Applied { // the same minute: the later entry wins
		t.Errorf("the same minute: %+v, %v", res, err)
	}
}

func TestAShipmentHoldsTheOrderUntilItIsCancelled(t *testing.T) {
	e := newEnv(t).sub(t)
	staff := uuid.New()
	o := e.place("COD")
	e.backdate(o.ID)
	if _, err := e.ship(staff, o.ID, "C1"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Cancel(ctx, staff, o.ID); !errors.Is(err, model.ErrHasShipment) || e.status(o.ID) != "CONFIRMED" {
		t.Fatalf("cancel with a live shipment: %v, status %s", err, e.status(o.ID))
	}
	if res, err := e.carrier(staff, "C1", "CANCELLED", 5); err != nil || res.Order != "CONFIRMED" || res.Shipment != "CANCELLED" {
		t.Fatalf("cancel the shipment: %+v, %v", res, err)
	}
	if _, err := e.ship(staff, o.ID, "C1"); err != nil { // the same waybill, recorded again
		t.Errorf("record it again: %v", err)
	}
	if res, err := e.carrier(staff, "C1", "PICKED_UP", 6); err != nil || res.Order != "SHIPPED" {
		t.Fatalf("pick up: %+v, %v", res, err)
	}
	if _, err := e.carrier(staff, "C1", "CANCELLED", 7); !errors.Is(err, model.ErrShipmentInProgress) {
		t.Errorf("cancel a picked up shipment: %v", err)
	}
}

func TestShippingRefusals(t *testing.T) {
	e := newEnv(t).sub(t)
	staff := uuid.New()
	waiting := e.place("VNPAY")
	if _, err := e.ship(staff, waiting.ID, "R0"); !errors.Is(err, model.ErrNotShippable) {
		t.Errorf("a PENDING_PAYMENT order: %v", err)
	}
	a, b := e.place("COD"), e.place("COD")
	e.backdate(a.ID)
	if _, err := e.ship(staff, a.ID, "R1"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ship(staff, b.ID, "R1"); !errors.Is(err, model.ErrTrackingTaken) {
		t.Errorf("a tracking code in use: %v", err)
	}
	if _, err := e.svc.CreateShipment(ctx, staff, b.ID, model.Shipment{Carrier: "DHL", Tracking: "R2", WeightGrams: 1}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a carrier we do not use: %v", err)
	}
	if _, err := e.svc.CreateShipment(ctx, staff, b.ID, model.Shipment{Carrier: "GHN", Tracking: "a b", WeightGrams: 1}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a tracking code with a space: %v", err)
	}
	if _, err := e.carrier(staff, "NOPE", "PICKED_UP", 5); !errors.Is(err, model.ErrNoLiveShipment) {
		t.Errorf("an unknown tracking code: %v", err)
	}
	if _, err := e.carrier(staff, "R1", "LOST", 5); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a status we do not know: %v", err)
	}
	if _, err := e.carrier(staff, "R1", "PICKED_UP", 100); !errors.Is(err, model.ErrInvalidArgument) { // 40 minutes ahead
		t.Errorf("an event from the future: %v", err)
	}
	if _, err := e.carrier(staff, "R1", "PICKED_UP", -10); !errors.Is(err, model.ErrInvalidArgument) { // 70 minutes ago: before the order was confirmed
		t.Errorf("an event from before the confirmation: %v", err)
	}
}

// A cancel that waits for the order's lock sees the shipment the holder of the lock wrote meanwhile.
func TestACancelWaitingForTheLockSeesTheNewShipment(t *testing.T) {
	e := newEnv(t).sub(t)
	staff := uuid.New()
	o := e.place("COD")
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM orders WHERE id = $1 FOR UPDATE`, o.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := e.svc.Cancel(ctx, staff, o.ID); done <- err }()
	time.Sleep(300 * time.Millisecond) // the cancel is now waiting for the lock
	if _, err := tx.Exec(ctx, `INSERT INTO shipments (id, order_id, carrier, tracking_code, status, fee, weight_grams) VALUES ($1, $2, 'GHN', 'RACE', 'CREATED', 0, 1)`, uuid.NewString(), o.ID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, model.ErrHasShipment) || e.status(o.ID) != "CONFIRMED" {
		t.Errorf("cancel: %v, status %s, want ORDER_HAS_SHIPMENT", err, e.status(o.ID))
	}
}

func TestTwoWaybillsForOneOrderAtOnceMakeOneShipment(t *testing.T) {
	e := newEnv(t).sub(t)
	staff := uuid.New()
	o := e.place("COD")
	var wg sync.WaitGroup
	var mu sync.Mutex
	made := 0
	for _, tracking := range []string{"P1", "P2", "P3", "P4"} {
		wg.Go(func() {
			if _, err := e.ship(staff, o.ID, tracking); err == nil {
				mu.Lock()
				made++
				mu.Unlock()
			} else if !errors.Is(err, model.ErrShipmentExists) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := e.count(`SELECT count(*) FROM shipments WHERE order_id = $1`, o.ID); n != 1 || made != 1 {
		t.Errorf("%d shipments, %d successes, want 1 and 1", n, made)
	}
}

func TestAReturnedShipmentMovesItsOrderEvenFromConfirmed(t *testing.T) {
	e := newEnv(t).sub(t)
	staff := uuid.New()
	o := e.place("COD")
	e.backdate(o.ID)
	if _, err := e.ship(staff, o.ID, "J1"); err != nil {
		t.Fatal(err)
	}
	if res, err := e.carrier(staff, "J1", "RETURNED", 10); err != nil || res.Order != "RETURNED" || e.events(o.ID, "order.returned") != 1 {
		t.Fatalf("CREATED to RETURNED: %+v, %v, %d events", res, err, e.events(o.ID, "order.returned"))
	}
	if res, err := e.carrier(staff, "J1", "RETURNED", 20); err != nil || res.Applied || e.events(o.ID, "order.returned") != 1 { // the shipment is over, whatever the time
		t.Errorf("RETURNED again at another time: %+v, %v, %d events", res, err, e.events(o.ID, "order.returned"))
	}
	shipped := e.place("COD")
	e.backdate(shipped.ID)
	if _, err := e.ship(staff, shipped.ID, "J2"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.carrier(staff, "J2", "PICKED_UP", 10); err != nil {
		t.Fatal(err)
	}
	if res, err := e.carrier(staff, "J2", "RETURNED", 20); err != nil || res.Order != "RETURNED" {
		t.Errorf("SHIPPED to RETURNED: %+v, %v", res, err)
	}
}

func TestTheSameWaybillAgainIsTheSameShipmentWhateverBecameOfIt(t *testing.T) {
	e := newEnv(t).sub(t)
	staff := uuid.New()
	o := e.place("COD")
	e.backdate(o.ID)
	sh, err := e.ship(staff, o.ID, "K1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.carrier(staff, "K1", "PICKED_UP", 10); err != nil {
		t.Fatal(err)
	}
	if again, err := e.ship(staff, o.ID, "K1"); err != nil || again.ID != sh.ID { // the order is SHIPPED now
		t.Errorf("a retry after pickup: %+v, %v", again, err)
	}
	if _, err := e.svc.CreateShipment(ctx, staff, o.ID, model.Shipment{Carrier: "GHTK", Tracking: "K1", WeightGrams: 500}); !errors.Is(err, model.ErrShipmentExists) {
		t.Errorf("the same code at another carrier: %v", err)
	}
	if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE entity_id = $1 AND action = 'shipment.create' AND after::text LIKE '%K1%'`, sh.ID); n != 0 {
		t.Errorf("%d create audit rows hold the tracking code", n)
	}
}

func TestADeliveredOrderOfADeletedAccountEarnsNothingAndNoError(t *testing.T) {
	e := newEnv(t).sub(t)
	staff := uuid.New()
	o := e.place("COD")
	e.backdate(o.ID)
	if _, err := e.ship(staff, o.ID, "L1"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE orders SET user_id = NULL WHERE id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	if res, err := e.carrier(staff, "L1", "DELIVERED", 10); err != nil || res.Order != "DELIVERED" || e.count(`SELECT count(*) FROM loyalty_lots WHERE order_id = $1`, o.ID) != 0 {
		t.Errorf("deliver: %+v, %v", res, err)
	}
}
