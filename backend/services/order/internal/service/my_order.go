package service

import (
	"context"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

const (
	defaultPage = 20 // orders in a shopper's page when they do not say
	maxPage     = 50
)

// MyOrder is one of the shopper's orders; model.ErrNotFound when it is not theirs or there is none.
func (o *Order) MyOrder(ctx context.Context, userID, id string) (*model.Order, error) {
	if !canonical(id) {
		return nil, invalid("id")
	}
	return o.store.MyOrder(ctx, userID, id)
}

// MyOrders is a page of the shopper's orders, newest first; next is the token of the page after it ("" at the end).
func (o *Order) MyOrders(ctx context.Context, userID string, size int32, token string) ([]model.Order, string, error) {
	if size == 0 {
		size = defaultPage
	}
	if size < 1 || size > maxPage {
		return nil, "", invalid("page size")
	}
	return o.store.MyOrders(ctx, userID, size, token)
}

// MyLoyalty is the points the shopper could spend now.
func (o *Order) MyLoyalty(ctx context.Context, userID string) (int64, error) {
	return o.store.SpendablePoints(ctx, userID)
}

// Notice is what notification tells the shopper about the order; model.ErrNotFound when there is none.
func (o *Order) Notice(ctx context.Context, orderID string) (model.OrderNotice, error) {
	if !canonical(orderID) {
		return model.OrderNotice{}, invalid("order_id")
	}
	return o.store.Notice(ctx, orderID)
}

// CheckPurchase is nil when the shopper may review the product from the order; model.ErrNotFound when not.
func (o *Order) CheckPurchase(ctx context.Context, userID, orderID, productID string) error {
	if !canonical(orderID) || !canonical(productID) {
		return invalid("order_id or product_id")
	}
	return o.store.Purchased(ctx, userID, orderID, productID)
}
