package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository/sqlcdb"
)

// orderOf is the status an order takes when its live shipment takes a status; none for the statuses that leave it be.
var orderOf = map[string]string{
	"PICKED_UP": model.Shipped, "IN_TRANSIT": model.Shipped, "DELIVERED": model.Delivered,
	"DELIVERY_FAILED": model.DeliveryFailed, "RETURNING_TO_SENDER": model.Returning, "RETURNED": model.Returned,
}

// CreateShipment records the waybill of a CONFIRMED order (one live shipment per order and per tracking code) and returns it;
// asked again with the same carrier and tracking code it returns the shipment it made. The audit row has no tracking code:
// the log is kept for good and the code opens the carrier's public page for the receiver.
func (r *Order) CreateShipment(ctx context.Context, staff uuid.UUID, orderID string, s model.Shipment) (model.Shipment, error) {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		o, err := load(ctx, q, orderID, true)
		if err != nil {
			return err
		}
		if o.Shipping { // before the status check: a retry after the carrier picked it up is still the same shipment
			live, err := q.LiveShipmentOfOrder(ctx, orderID)
			if err != nil {
				return fmt.Errorf("live shipment: %w", err)
			}
			if live.Carrier != s.Carrier || live.TrackingCode == nil || *live.TrackingCode != s.Tracking {
				return model.ErrShipmentExists
			}
			s.ID, s.CODAmount = live.ID, live.CodAmount
			return nil
		}
		if o.Status != model.Confirmed {
			return model.ErrNotShippable
		}
		if o.Method == "COD" {
			s.CODAmount = o.Total
		}
		s.ID = newID()
		if err := q.InsertShipment(ctx, sqlcdb.InsertShipmentParams{ID: s.ID, OrderID: orderID, Carrier: s.Carrier, TrackingCode: &s.Tracking,
			Fee: s.Fee, CodAmount: s.CODAmount, WeightGrams: s.WeightGrams}); err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "shipments_tracking_idx" {
				return model.ErrTrackingTaken
			}
			return fmt.Errorf("insert shipment: %w", err)
		}
		return audit.Append(ctx, tx, audit.Entry{Actor: staff, Action: "shipment.create", EntityType: "shipment", EntityID: s.ID,
			After: jsonOf(map[string]any{"order_id": orderID, "carrier": s.Carrier, "weight_grams": s.WeightGrams, "fee": s.Fee})})
	})
	return s, err
}

// RecordShipmentEvent applies a carrier's status to the live shipment with that tracking code, and the order follows when it
// may. The order is locked first, then the shipment, as everywhere. An event already recorded, older than the last applied
// one or arriving at a shipment that is over is recorded and changes nothing (Applied false).
func (r *Order) RecordShipmentEvent(ctx context.Context, staff uuid.UUID, ev model.ShipmentEvent) (model.ShipmentResult, error) {
	var res model.ShipmentResult
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		found, err := q.LiveShipmentByTracking(ctx, sqlcdb.LiveShipmentByTrackingParams{Carrier: ev.Carrier, TrackingCode: &ev.Tracking})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrNoLiveShipment
		}
		if err != nil {
			return fmt.Errorf("find shipment: %w", err)
		}
		o, err := load(ctx, q, found.OrderID, true)
		if err != nil {
			return err
		}
		sh, err := q.LockShipment(ctx, found.ID)
		if err != nil {
			return fmt.Errorf("lock shipment: %w", err)
		}
		if sh.Status == "CANCELLED" { // cancelled while this waited for the order
			return model.ErrNoLiveShipment
		}
		if sh.ConfirmedAt == nil || ev.At.Before(*sh.ConfirmedAt) {
			return model.ErrInvalidArgument
		}
		if ev.Status == "CANCELLED" && sh.Status != "CREATED" {
			return model.ErrShipmentInProgress
		}
		res = model.ShipmentResult{Order: o.Status, Shipment: sh.Status}
		key := "staff:" + ev.Status + ":" + ev.At.UTC().Format(time.RFC3339)
		fresh, err := q.InsertShipmentEvent(ctx, sqlcdb.InsertShipmentEventParams{ID: newID(), ShipmentID: found.ID, CarrierEventKey: key, Status: ev.Status, OccurredAt: ev.At})
		if err != nil {
			return fmt.Errorf("insert shipment event: %w", err)
		}
		if fresh == 0 || sh.Status == "DELIVERED" || sh.Status == "RETURNED" {
			return nil
		}
		if n, err := q.ApplyShipmentEvent(ctx, sqlcdb.ApplyShipmentEventParams{ID: found.ID, Status: ev.Status, At: &ev.At}); err != nil {
			return fmt.Errorf("apply shipment event: %w", err)
		} else if n == 0 {
			return nil
		}
		res.Shipment, res.Applied = ev.Status, true
		if to := orderOf[ev.Status]; to != "" && model.CanMove(o.Status, to) {
			if err := r.settle(ctx, tx, o, model.Move{To: to}, "admin:"+staff.String(), ev.At); err != nil {
				return err
			}
			res.Order = to
		}
		return audit.Append(ctx, tx, audit.Entry{Actor: staff, Action: "shipment.event", EntityType: "shipment", EntityID: found.ID,
			Before: jsonOf(map[string]any{"status": sh.Status}), After: jsonOf(map[string]any{"status": ev.Status, "occurred_at": ev.At.UTC().Format(time.RFC3339)})})
	})
	return res, err
}
