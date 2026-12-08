package service

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

const (
	maxWeightGrams = 50_000
	maxShipmentFee = 10_000_000
	clockSkew      = 5 * time.Minute // how far ahead of our clock a staff member's time may be
)

var (
	carriers   = map[string]bool{"GHN": true, "GHTK": true, "VIETTEL_POST": true}
	trackingRE = regexp.MustCompile(`^[A-Z0-9.-]{1,40}$`)
	// What a carrier (or the staff, for it) may say about the live shipment of a tracking code.
	shipmentStatuses = map[string]bool{"PICKED_UP": true, "IN_TRANSIT": true, "DELIVERED": true, "DELIVERY_FAILED": true,
		"RETURNING_TO_SENDER": true, "RETURNED": true, "CANCELLED": true}
)

// CreateShipment records the waybill the staff booked on the carrier's portal for a CONFIRMED order.
func (o *Order) CreateShipment(ctx context.Context, staff uuid.UUID, orderID string, s model.Shipment) (model.Shipment, error) {
	s.Tracking = strings.ToUpper(s.Tracking)
	switch {
	case !canonical(orderID):
		return s, invalid("order_id")
	case !carriers[s.Carrier]:
		return s, invalid("carrier")
	case !trackingRE.MatchString(s.Tracking):
		return s, invalid("tracking_code")
	case s.WeightGrams < 1 || s.WeightGrams > maxWeightGrams:
		return s, invalid("weight_grams")
	case s.Fee < 0 || s.Fee > maxShipmentFee:
		return s, invalid("fee")
	}
	return o.store.CreateShipment(ctx, staff, orderID, s)
}

// RecordShipmentEvent applies a carrier's status, as the staff read it off the carrier's portal.
func (o *Order) RecordShipmentEvent(ctx context.Context, staff uuid.UUID, ev model.ShipmentEvent) (model.ShipmentResult, error) {
	ev.Tracking = strings.ToUpper(ev.Tracking)
	switch {
	case !carriers[ev.Carrier]:
		return model.ShipmentResult{}, invalid("carrier")
	case !trackingRE.MatchString(ev.Tracking):
		return model.ShipmentResult{}, invalid("tracking_code")
	case !shipmentStatuses[ev.Status]:
		return model.ShipmentResult{}, invalid("status")
	case ev.At.After(time.Now().Add(clockSkew)):
		return model.ShipmentResult{}, invalid("occurred_at")
	}
	return o.store.RecordShipmentEvent(ctx, staff, ev)
}
