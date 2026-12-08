package service

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

var orderStatuses = []string{model.Pending, model.Confirmed, model.Cancelled, model.Shipped, model.Delivered, model.DeliveryFailed, model.Returning, model.Returned, "RETURN_REQUESTED"}

// Orders is a page of the orders in a status, for the staff.
func (o *Order) Orders(ctx context.Context, status, token string) ([]model.StaffOrder, string, error) {
	if !slices.Contains(orderStatuses, status) {
		return nil, "", invalid("status")
	}
	return o.store.StaffOrders(ctx, status, token)
}

// StaffContact is one order with its recipient in full, after the pii.reveal audit row is written: no row, no data.
func (o *Order) StaffContact(ctx context.Context, staff uuid.UUID, id string) (*model.StaffOrder, error) {
	ord, err := o.StaffOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := o.store.AuditReveal(ctx, staff, id); err != nil {
		return nil, err
	}
	return ord, nil
}

// StaffOrder is one order with its lines and history; model.ErrNotFound when there is none.
func (o *Order) StaffOrder(ctx context.Context, id string) (*model.StaffOrder, error) {
	if !canonical(id) {
		return nil, invalid("id")
	}
	return o.store.StaffOrder(ctx, id)
}
