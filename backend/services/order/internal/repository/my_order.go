package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository/sqlcdb"
)

// MyOrder returns one of the user's orders; model.ErrNotFound when there is none with this id for them.
func (r *Order) MyOrder(ctx context.Context, userID, id string) (*model.Order, error) {
	orders, _, err := r.myOrders(ctx, sqlcdb.MyOrdersParams{UserID: userID, ID: &id}, 1)
	if err != nil {
		return nil, err
	}
	if len(orders) == 0 {
		return nil, model.ErrNotFound
	}
	return &orders[0], nil
}

// Purchased is nil when the user bought the product in the delivered order lately (it may be reviewed); model.ErrNotFound otherwise.
func (r *Order) Purchased(ctx context.Context, userID, orderID, productID string) error {
	_, err := r.q.PurchasedLine(ctx, sqlcdb.PurchasedLineParams{OrderID: orderID, UserID: userID, ProductID: productID})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.ErrNotFound
	}
	return wrap("purchased line", err)
}

// Notice returns what notification tells the shopper about the order; model.ErrNotFound if there is none.
func (r *Order) Notice(ctx context.Context, orderID string) (model.OrderNotice, error) {
	n, err := r.q.OrderNotice(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.OrderNotice{}, model.ErrNotFound
	}
	out := model.OrderNotice{Number: n.OrderNumber, Status: n.Status, Locale: n.Locale, TotalVND: n.Total}
	if n.UserID != nil {
		out.UserID = *n.UserID
	}
	return out, wrap("order notice", err)
}

// MyOrders returns a page of size of the user's orders, newest first; next is the token of the page after it ("" at the end).
func (r *Order) MyOrders(ctx context.Context, userID string, size int32, token string) (out []model.Order, next string, err error) {
	p := sqlcdb.MyOrdersParams{UserID: userID}
	if p.AfterAt, p.AfterID, err = cursorOf(token); err != nil {
		return nil, "", err
	}
	return r.myOrders(ctx, p, size)
}

func (r *Order) myOrders(ctx context.Context, p sqlcdb.MyOrdersParams, size int32) (out []model.Order, next string, err error) {
	p.MaxRows = size + 1
	rows, err := r.q.MyOrders(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("my orders: %w", err)
	}
	if len(rows) > int(size) {
		next, rows = tokenOf(rows[size-1].PlacedAt, rows[size-1].ID), rows[:size]
	}
	if len(rows) == 0 {
		return nil, "", nil
	}
	ids, at := make([]string, len(rows)), make(map[string]int, len(rows))
	for i, o := range rows {
		ids[i], at[o.ID] = o.ID, i
		out = append(out, model.Order{ID: o.ID, Number: o.OrderNumber, Status: o.Status, Method: o.PaymentMethod, Subtotal: o.Subtotal, Voucher: o.VoucherDiscount, Points: o.PointsDiscount, Total: o.Total,
			PlacedAt: o.PlacedAt.UTC(), DeliveredAt: o.DeliveredAt, CancelledAt: o.CancelledAt, CancelReason: deref(o.CancelReason), Recipient: deref(o.ShipRecipientName),
			Phone: deref(o.ShipPhoneE164), Address: deref(o.ShipAddressText), Carrier: deref(o.Carrier), Tracking: deref(o.TrackingCode), ShipStatus: deref(o.ShipmentStatus)})
	}
	items, err := r.q.OrderItemsOf(ctx, ids)
	if err != nil {
		return nil, "", fmt.Errorf("order items of: %w", err)
	}
	for _, it := range items {
		o := &out[at[it.OrderID]]
		o.Lines = append(o.Lines, model.OrderLine{SkuID: it.SkuID, ProductID: it.ProductID, Name: it.ProductName, Variant: it.VariantLabel, Price: it.UnitPrice, Qty: it.Qty, Gift: it.IsGift, Voucher: it.LineVoucherDiscount, Points: it.LinePointsDiscount})
	}
	return out, next, nil
}
