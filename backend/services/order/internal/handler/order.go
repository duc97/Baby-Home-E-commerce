// Package handler serves order.v1.OrderService over connect-go: parse, call the service, map the
// result or the error. No business logic.
package handler

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1/orderv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

// Allow says which callers may call what (go-common/authn): only the gateway calls order, for the
// shopper it forwards. Default deny: a procedure missing here is refused for everyone.
var Allow = authn.Allow{
	orderv1connect.OrderServiceCreateOrderProcedure:  {"gateway"},
	orderv1connect.OrderServiceGetMyOrderProcedure:   {"gateway"},
	orderv1connect.OrderServiceListMyOrdersProcedure: {"gateway"},
	orderv1connect.OrderServiceGetMyLoyaltyProcedure: {"gateway"},
	// catalog checks that a reviewer bought the product, for the shopper whose token it forwards.
	orderv1connect.OrderServiceCheckPurchaseProcedure: {"catalog"},
	// notification tells the shopper about an order when it sends (B8.2).
	orderv1connect.OrderNoticeServiceGetOrderNoticeProcedure: {"notification"},
	// The staff API (B6.6b): authn.RequireRole(ADMIN) decides who the admin is; this decides which service may ask.
	orderv1connect.PromotionAdminServiceCreateVoucherProcedure:        {"gateway"},
	orderv1connect.PromotionAdminServiceListVoucherApprovalsProcedure: {"gateway"},
	orderv1connect.PromotionAdminServiceApproveVoucherActionProcedure: {"gateway"},
	orderv1connect.PromotionAdminServiceRejectVoucherActionProcedure:  {"gateway"},
	orderv1connect.PromotionAdminServiceEndVoucherProcedure:           {"gateway"},
	orderv1connect.PromotionAdminServiceSetVoucherUsageLimitProcedure: {"gateway"},
	orderv1connect.PromotionAdminServiceGetVoucherProcedure:           {"gateway"},
	orderv1connect.PromotionAdminServiceListVouchersProcedure:         {"gateway"},
	orderv1connect.PromotionAdminServiceAssignVoucherProcedure:        {"gateway"},
	orderv1connect.PromotionAdminServiceUnassignVoucherProcedure:      {"gateway"},
	orderv1connect.PromotionAdminServiceCreateGiftRuleProcedure:       {"gateway"},
	orderv1connect.PromotionAdminServiceEndGiftRuleProcedure:          {"gateway"},
	orderv1connect.PromotionAdminServiceListGiftRulesProcedure:        {"gateway"},
	orderv1connect.PromotionAdminServiceCreateFlashSaleProcedure:      {"gateway"},
	orderv1connect.PromotionAdminServiceEndFlashSaleProcedure:         {"gateway"},
	orderv1connect.PromotionAdminServiceGetFlashSaleProcedure:         {"gateway"},
	orderv1connect.PromotionAdminServiceListFlashSalesProcedure:       {"gateway"},
	orderv1connect.OrderAdminServiceCancelOrderProcedure:              {"gateway"},
	orderv1connect.OrderAdminServiceCreateShipmentProcedure:           {"gateway"},
	orderv1connect.OrderAdminServiceRecordShipmentEventProcedure:      {"gateway"},
	orderv1connect.OrderAdminServiceListOrdersProcedure:               {"gateway"},
	orderv1connect.OrderAdminServiceGetOrderProcedure:                 {"gateway"},
	orderv1connect.OrderAdminServiceGetOrderContactProcedure:          {"gateway"},
	orderv1connect.OrderAdminServiceImportCODStatementProcedure:       {"gateway"},
}

// UseCases is what the handler needs from the service layer — declared here, by its consumer.
type UseCases interface {
	Create(ctx context.Context, userID, token string, in model.Request) (model.Result, error)
	// MyOrder is model.ErrNotFound for an order that is not the shopper's; MyOrders' next is "" at the last page.
	MyOrder(ctx context.Context, userID, id string) (*model.Order, error)
	MyOrders(ctx context.Context, userID string, size int32, token string) (orders []model.Order, next string, err error)
	MyLoyalty(ctx context.Context, userID string) (int64, error)
	CheckPurchase(ctx context.Context, userID, orderID, productID string) error
	Notice(ctx context.Context, orderID string) (model.OrderNotice, error)
}

// Server implements order.v1.OrderService.
type Server struct {
	uc  UseCases
	log *slog.Logger
}

var _ orderv1connect.OrderServiceHandler = (*Server)(nil)

// NewServer returns the handler.
func NewServer(uc UseCases, logger *slog.Logger) *Server { return &Server{uc: uc, log: logger} }

const methodPrefix = "PAYMENT_METHOD_" // the enum's names are "PAYMENT_METHOD_COD" and so on; UNSPECIFIED fails validation

var refusals = map[model.Refusal]orderv1.Refusal{
	model.RefusalNone:                 orderv1.Refusal_REFUSAL_UNSPECIFIED,
	model.RefusalPriceChanged:         orderv1.Refusal_REFUSAL_PRICE_CHANGED,
	model.RefusalSkuUnavailable:       orderv1.Refusal_REFUSAL_SKU_UNAVAILABLE,
	model.RefusalOutOfStock:           orderv1.Refusal_REFUSAL_OUT_OF_STOCK,
	model.RefusalAddressNotFound:      orderv1.Refusal_REFUSAL_ADDRESS_NOT_FOUND,
	model.RefusalInProgress:           orderv1.Refusal_REFUSAL_IDEMPOTENCY_IN_PROGRESS,
	model.RefusalKeyReused:            orderv1.Refusal_REFUSAL_IDEMPOTENCY_KEY_REUSED,
	model.RefusalVoucherNotFound:      orderv1.Refusal_REFUSAL_VOUCHER_NOT_FOUND,
	model.RefusalVoucherExpired:       orderv1.Refusal_REFUSAL_VOUCHER_EXPIRED,
	model.RefusalVoucherMinOrder:      orderv1.Refusal_REFUSAL_VOUCHER_MIN_ORDER,
	model.RefusalVoucherNotApplicable: orderv1.Refusal_REFUSAL_VOUCHER_NOT_APPLICABLE,
	model.RefusalVoucherLimitReached:  orderv1.Refusal_REFUSAL_VOUCHER_LIMIT_REACHED,
	model.RefusalPurchaseLimit:        orderv1.Refusal_REFUSAL_PURCHASE_LIMIT_EXCEEDED,
	model.RefusalPointsInsufficient:   orderv1.Refusal_REFUSAL_POINTS_INSUFFICIENT,
	model.RefusalPointsNotApplicable:  orderv1.Refusal_REFUSAL_POINTS_NOT_APPLICABLE,
}

// CreateOrder implements OrderService.CreateOrder.
func (s *Server) CreateOrder(ctx context.Context, req *connect.Request[orderv1.CreateOrderRequest]) (*connect.Response[orderv1.CreateOrderResponse], error) {
	who, ok := authn.CallerFrom(ctx)
	if !ok {
		return nil, s.toConnect(ctx, model.ErrUnauthenticated)
	}
	m := req.Msg
	in := model.Request{Key: m.GetIdempotencyKey(), AddressID: m.GetAddressId(), Method: strings.TrimPrefix(m.GetPaymentMethod().String(), methodPrefix), Note: m.GetCustomerNote(), Locale: m.GetLocale(), VoucherCode: m.GetVoucherCode(), Points: m.GetPoints(), ClientIP: m.GetClientIp()}
	for _, l := range m.GetLines() {
		in.Lines = append(in.Lines, model.Line{SkuID: l.GetSkuId(), Qty: l.GetQty(), ExpectedPrice: l.GetExpectedUnitPriceVnd()})
	}
	res, err := s.uc.Create(ctx, who.ID, who.Token, in)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&orderv1.CreateOrderResponse{Order: orderMsg(res.Order), Refusal: refusals[res.Refusal], SkuId: res.SkuID, CurrentPriceVnd: res.Price, PaymentRedirectUrl: res.RedirectURL}), nil
}

func tsOrNil(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return ts(*t)
}

// GetMyOrder implements OrderService.GetMyOrder.
func (s *Server) GetMyOrder(ctx context.Context, req *connect.Request[orderv1.GetMyOrderRequest]) (*connect.Response[orderv1.GetMyOrderResponse], error) {
	who, ok := authn.CallerFrom(ctx)
	if !ok {
		return nil, s.toConnect(ctx, model.ErrUnauthenticated)
	}
	o, err := s.uc.MyOrder(ctx, who.ID, req.Msg.GetId())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&orderv1.GetMyOrderResponse{Order: orderMsg(o)}), nil
}

// ListMyOrders implements OrderService.ListMyOrders.
func (s *Server) ListMyOrders(ctx context.Context, req *connect.Request[orderv1.ListMyOrdersRequest]) (*connect.Response[orderv1.ListMyOrdersResponse], error) {
	who, ok := authn.CallerFrom(ctx)
	if !ok {
		return nil, s.toConnect(ctx, model.ErrUnauthenticated)
	}
	orders, next, err := s.uc.MyOrders(ctx, who.ID, req.Msg.GetPageSize(), req.Msg.GetPageToken())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	res := &orderv1.ListMyOrdersResponse{NextPageToken: next}
	for i := range orders {
		res.Orders = append(res.Orders, orderMsg(&orders[i]))
	}
	return connect.NewResponse(res), nil
}

// CheckPurchase implements OrderService.CheckPurchase.
func (s *Server) CheckPurchase(ctx context.Context, req *connect.Request[orderv1.CheckPurchaseRequest]) (*connect.Response[orderv1.CheckPurchaseResponse], error) {
	who, ok := authn.CallerFrom(ctx)
	if !ok {
		return nil, s.toConnect(ctx, model.ErrUnauthenticated)
	}
	if err := s.uc.CheckPurchase(ctx, who.ID, req.Msg.GetOrderId(), req.Msg.GetProductId()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&orderv1.CheckPurchaseResponse{}), nil
}

// GetOrderNotice implements OrderService.GetOrderNotice.
func (s *Server) GetOrderNotice(ctx context.Context, req *connect.Request[orderv1.GetOrderNoticeRequest]) (*connect.Response[orderv1.GetOrderNoticeResponse], error) {
	n, err := s.uc.Notice(ctx, req.Msg.GetOrderId())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&orderv1.GetOrderNoticeResponse{UserId: n.UserID, OrderNumber: n.Number, Status: n.Status, Locale: n.Locale, TotalVnd: n.TotalVND}), nil
}

// GetMyLoyalty implements OrderService.GetMyLoyalty.
func (s *Server) GetMyLoyalty(ctx context.Context, _ *connect.Request[orderv1.GetMyLoyaltyRequest]) (*connect.Response[orderv1.GetMyLoyaltyResponse], error) {
	who, ok := authn.CallerFrom(ctx)
	if !ok {
		return nil, s.toConnect(ctx, model.ErrUnauthenticated)
	}
	points, err := s.uc.MyLoyalty(ctx, who.ID)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&orderv1.GetMyLoyaltyResponse{Points: points}), nil
}

func orderMsg(o *model.Order) *orderv1.Order {
	if o == nil {
		return nil
	}
	out := &orderv1.Order{Id: o.ID, OrderNumber: o.Number, Status: o.Status, SubtotalVnd: o.Subtotal, TotalVnd: o.Total, VoucherDiscountVnd: o.Voucher, PointsDiscountVnd: o.Points,
		CancelReason: o.CancelReason, RecipientName: o.Recipient, RecipientPhone: o.Phone, Address: o.Address, Carrier: o.Carrier, TrackingCode: o.Tracking, ShipmentStatus: o.ShipStatus}
	if !o.PlacedAt.IsZero() {
		out.PlacedAt = ts(o.PlacedAt)
	}
	out.DeliveredAt, out.CancelledAt = tsOrNil(o.DeliveredAt), tsOrNil(o.CancelledAt)
	out.PaymentMethod = orderv1.PaymentMethod(orderv1.PaymentMethod_value[methodPrefix+o.Method])
	for _, l := range o.Lines {
		out.Lines = append(out.Lines, &orderv1.OrderLine{SkuId: l.SkuID, ProductName: l.Name, VariantLabel: l.Variant, UnitPriceVnd: l.Price, Qty: l.Qty, LineTotalVnd: l.Price*int64(l.Qty) - l.Voucher - l.Points, IsGift: l.Gift, VoucherDiscountVnd: l.Voucher, PointsDiscountVnd: l.Points, ProductId: l.ProductID})
	}
	return out
}

// toConnect maps a service error to a connect error. Only what the shopper or the gateway can act on is
// named; anything else is logged here and answered as INTERNAL.
func (s *Server) toConnect(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, model.ErrUnauthenticated):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated"))
	case errors.Is(err, model.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, model.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, errors.New("not found"))
	case errors.Is(err, context.Canceled): // the caller gave up: not a server failure
		return connect.NewError(connect.CodeCanceled, errors.New("request canceled"))
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, model.ErrUnavailable), postgres.Unreachable(err):
		s.log.WarnContext(ctx, "order rpc: unavailable", "error", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("unavailable"))
	default:
		s.log.ErrorContext(ctx, "order rpc failed", "error", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}
