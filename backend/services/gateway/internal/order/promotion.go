package order

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1/orderv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

// The staff API of vouchers and gift rules (B6.6b) goes through a Client of its own, made for it: its bulkhead and
// breaker are not the shoppers'. Failures are order's raw connect errors, so the staff routes can read its codes and
// reasons; a call the bulkhead or the breaker refused is model.ErrShed.

// ForwardStaffToken is the client option that adds the admin's X-Staff-Token (user.WithStaffToken) to the staff calls
// and to nothing else.
func ForwardStaffToken() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if tok := user.StaffToken(ctx); tok != "" && (strings.HasPrefix(req.Spec().Procedure, "/"+orderv1connect.PromotionAdminServiceName+"/") || strings.HasPrefix(req.Spec().Procedure, "/"+orderv1connect.OrderAdminServiceName+"/")) {
				req.Header().Set(authn.StaffTokenHeader, tok)
			}
			return next(ctx, req)
		}
	})
}

// CancelOrder cancels a CONFIRMED order.
func (c *Client) CancelOrder(ctx context.Context, r *orderv1.CancelOrderRequest) (*orderv1.CancelOrderResponse, error) {
	return callAs(ctx, c, c.orders.CancelOrder, r, nil)
}

// CreateShipment records a waybill for a CONFIRMED order.
func (c *Client) CreateShipment(ctx context.Context, r *orderv1.CreateShipmentRequest) (*orderv1.CreateShipmentResponse, error) {
	return callAs(ctx, c, c.orders.CreateShipment, r, nil)
}

// RecordShipmentEvent applies a carrier status to the live shipment of a tracking code.
func (c *Client) RecordShipmentEvent(ctx context.Context, r *orderv1.RecordShipmentEventRequest) (*orderv1.RecordShipmentEventResponse, error) {
	return callAs(ctx, c, c.orders.RecordShipmentEvent, r, nil)
}

// ListOrders reads a page of the orders in a status.
func (c *Client) ListOrders(ctx context.Context, r *orderv1.ListOrdersRequest) (*orderv1.ListOrdersResponse, error) {
	return callAs(ctx, c, c.orders.ListOrders, r, nil)
}

// GetOrder reads one order for the staff.
func (c *Client) GetOrder(ctx context.Context, r *orderv1.GetOrderRequest) (*orderv1.GetOrderResponse, error) {
	return callAs(ctx, c, c.orders.GetOrder, r, nil)
}

// GetOrderContact reads one order's recipient in full; order audits the read.
func (c *Client) GetOrderContact(ctx context.Context, r *orderv1.GetOrderContactRequest) (*orderv1.GetOrderContactResponse, error) {
	return callAs(ctx, c, c.orders.GetOrderContact, r, nil)
}

// ImportCODStatement records a carrier's COD statement.
func (c *Client) ImportCODStatement(ctx context.Context, r *orderv1.ImportCODStatementRequest) (*orderv1.ImportCODStatementResponse, error) {
	return callAs(ctx, c, c.orders.ImportCODStatement, r, nil)
}

// CreateVoucher makes a voucher.
func (c *Client) CreateVoucher(ctx context.Context, r *orderv1.CreateVoucherRequest) (*orderv1.CreateVoucherResponse, error) {
	return callAs(ctx, c, c.promo.CreateVoucher, r, nil)
}

// EndVoucher ends a voucher now.
func (c *Client) EndVoucher(ctx context.Context, r *orderv1.EndVoucherRequest) (*orderv1.EndVoucherResponse, error) {
	return callAs(ctx, c, c.promo.EndVoucher, r, nil)
}

// ListVoucherApprovals lists the voucher changes that wait for a second ADMIN.
func (c *Client) ListVoucherApprovals(ctx context.Context, r *orderv1.ListVoucherApprovalsRequest) (*orderv1.ListVoucherApprovalsResponse, error) {
	return callAs(ctx, c, c.promo.ListVoucherApprovals, r, nil)
}

// ApproveVoucherAction applies a waiting voucher change.
func (c *Client) ApproveVoucherAction(ctx context.Context, r *orderv1.ApproveVoucherActionRequest) (*orderv1.ApproveVoucherActionResponse, error) {
	return callAs(ctx, c, c.promo.ApproveVoucherAction, r, nil)
}

// RejectVoucherAction closes a waiting voucher change without applying it.
func (c *Client) RejectVoucherAction(ctx context.Context, r *orderv1.RejectVoucherActionRequest) (*orderv1.RejectVoucherActionResponse, error) {
	return callAs(ctx, c, c.promo.RejectVoucherAction, r, nil)
}

// SetVoucherUsageLimit raises a voucher's limit on uses.
func (c *Client) SetVoucherUsageLimit(ctx context.Context, r *orderv1.SetVoucherUsageLimitRequest) (*orderv1.SetVoucherUsageLimitResponse, error) {
	return callAs(ctx, c, c.promo.SetVoucherUsageLimit, r, nil)
}

// GetVoucher reads a voucher by id or code.
func (c *Client) GetVoucher(ctx context.Context, r *orderv1.GetVoucherRequest) (*orderv1.GetVoucherResponse, error) {
	return callAs(ctx, c, c.promo.GetVoucher, r, nil)
}

// ListVouchers reads a page of vouchers.
func (c *Client) ListVouchers(ctx context.Context, r *orderv1.ListVouchersRequest) (*orderv1.ListVouchersResponse, error) {
	return callAs(ctx, c, c.promo.ListVouchers, r, nil)
}

// AssignVoucher gives a private voucher to accounts.
func (c *Client) AssignVoucher(ctx context.Context, r *orderv1.AssignVoucherRequest) (*orderv1.AssignVoucherResponse, error) {
	return callAs(ctx, c, c.promo.AssignVoucher, r, nil)
}

// UnassignVoucher takes a private voucher back from accounts.
func (c *Client) UnassignVoucher(ctx context.Context, r *orderv1.UnassignVoucherRequest) (*orderv1.UnassignVoucherResponse, error) {
	return callAs(ctx, c, c.promo.UnassignVoucher, r, nil)
}

// CreateGiftRule makes a gift rule.
func (c *Client) CreateGiftRule(ctx context.Context, r *orderv1.CreateGiftRuleRequest) (*orderv1.CreateGiftRuleResponse, error) {
	return callAs(ctx, c, c.promo.CreateGiftRule, r, nil)
}

// EndGiftRule ends a gift rule now.
func (c *Client) EndGiftRule(ctx context.Context, r *orderv1.EndGiftRuleRequest) (*orderv1.EndGiftRuleResponse, error) {
	return callAs(ctx, c, c.promo.EndGiftRule, r, nil)
}

// CreateFlashSale makes a flash sale.
func (c *Client) CreateFlashSale(ctx context.Context, r *orderv1.CreateFlashSaleRequest) (*orderv1.CreateFlashSaleResponse, error) {
	return callAs(ctx, c, c.promo.CreateFlashSale, r, nil)
}

// EndFlashSale ends a flash sale now.
func (c *Client) EndFlashSale(ctx context.Context, r *orderv1.EndFlashSaleRequest) (*orderv1.EndFlashSaleResponse, error) {
	return callAs(ctx, c, c.promo.EndFlashSale, r, nil)
}

// GetFlashSale reads a flash sale with its items.
func (c *Client) GetFlashSale(ctx context.Context, r *orderv1.GetFlashSaleRequest) (*orderv1.GetFlashSaleResponse, error) {
	return callAs(ctx, c, c.promo.GetFlashSale, r, nil)
}

// ListFlashSales reads the latest flash sales.
func (c *Client) ListFlashSales(ctx context.Context, r *orderv1.ListFlashSalesRequest) (*orderv1.ListFlashSalesResponse, error) {
	return callAs(ctx, c, c.promo.ListFlashSales, r, nil)
}

// ListGiftRules reads the gift rules.
func (c *Client) ListGiftRules(ctx context.Context, r *orderv1.ListGiftRulesRequest) (*orderv1.ListGiftRulesResponse, error) {
	return callAs(ctx, c, c.promo.ListGiftRules, r, nil)
}
