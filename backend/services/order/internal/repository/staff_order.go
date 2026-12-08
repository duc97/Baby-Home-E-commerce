package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository/sqlcdb"
)

func deref[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

// StaffOrders returns a page of the orders in a status, newest first; next is the token of the page after it ("" at the end).
func (r *Order) StaffOrders(ctx context.Context, status, token string) (out []model.StaffOrder, next string, err error) {
	p := sqlcdb.ListOrdersParams{Status: status, MaxRows: PageSize + 1}
	if p.AfterAt, p.AfterID, err = cursorOf(token); err != nil {
		return nil, "", err
	}
	rows, err := r.q.ListOrders(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("list orders: %w", err)
	}
	if len(rows) > PageSize {
		next, rows = tokenOf(rows[PageSize-1].PlacedAt, rows[PageSize-1].ID), rows[:PageSize]
	}
	for _, o := range rows {
		out = append(out, model.StaffOrder{ID: o.ID, Number: o.OrderNumber, Status: o.Status, Method: o.PaymentMethod, Total: o.Total, PlacedAt: o.PlacedAt,
			DeliveredAt: o.DeliveredAt, Carrier: deref(o.Carrier), ShipmentStatus: deref(o.ShipmentStatus)})
	}
	return out, next, nil
}

// StaffOrder returns one order with its lines and history; model.ErrNotFound when there is none.
func (r *Order) StaffOrder(ctx context.Context, id string) (*model.StaffOrder, error) {
	o, err := r.q.StaffOrder(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, model.ErrNotFound
	} else if err != nil {
		return nil, fmt.Errorf("staff order: %w", err)
	}
	items, err := r.q.GetOrderItems(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get order items: %w", err)
	}
	hist, err := r.q.OrderHistory(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("order history: %w", err)
	}
	out := &model.StaffOrder{ID: o.ID, Number: o.OrderNumber, Status: o.Status, Method: o.PaymentMethod, Total: o.Total, PlacedAt: o.PlacedAt, DeliveredAt: o.DeliveredAt,
		Carrier: deref(o.Carrier), ShipmentStatus: deref(o.ShipmentStatus), Tracking: deref(o.TrackingCode), CODAmount: deref(o.CodAmount),
		Recipient: deref(o.ShipRecipientName), Phone: deref(o.ShipPhoneE164), Address: deref(o.ShipAddressText)}
	for _, it := range items {
		out.Lines = append(out.Lines, model.OrderLine{Code: it.SkuCode, Name: it.ProductName, Variant: it.VariantLabel, Price: it.UnitPrice, Qty: it.Qty, Gift: it.IsGift})
	}
	for _, h := range hist {
		out.History = append(out.History, model.Transition{From: deref(h.FromStatus), To: h.ToStatus, Actor: h.Actor, Reason: deref(h.Reason), At: h.CreatedAt})
	}
	return out, nil
}

// AuditReveal appends the pii.reveal row of an order's contact read.
func (r *Order) AuditReveal(ctx context.Context, staff uuid.UUID, id string) error {
	return audit.Append(ctx, r.pool, audit.Entry{Actor: staff, Action: "pii.reveal", EntityType: "order", EntityID: id})
}

// CODOrders returns the orders the live waybills of a carrier belong to.
func (r *Order) CODOrders(ctx context.Context, carrier string, tracking []string) ([]model.CODRow, error) {
	rows, err := r.q.CODOrdersByTracking(ctx, sqlcdb.CODOrdersByTrackingParams{Carrier: carrier, TrackingCodes: tracking})
	if err != nil {
		return nil, fmt.Errorf("cod orders: %w", err)
	}
	out := make([]model.CODRow, len(rows))
	for i, o := range rows {
		out[i] = model.CODRow{Tracking: deref(o.TrackingCode), OrderID: o.ID, Number: o.OrderNumber, Method: o.PaymentMethod, Status: o.Status}
	}
	return out, nil
}

// DeliveredCOD returns the id and number of the COD orders delivered between 90 and 7 days ago, oldest first, at most 1001.
func (r *Order) DeliveredCOD(ctx context.Context) (ids, numbers []string, err error) {
	rows, err := r.q.DeliveredCODOrders(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("delivered cod orders: %w", err)
	}
	for _, o := range rows {
		ids, numbers = append(ids, o.ID), append(numbers, o.OrderNumber)
	}
	return ids, numbers, nil
}
