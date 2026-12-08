package handler

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"strings"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1/orderv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

// PromotionUseCases is what the staff handler needs from the service layer (service.PromotionAdmin).
type PromotionUseCases interface {
	CreateVoucher(ctx context.Context, actor uuid.UUID, v model.Voucher) (model.Voucher, error)
	Approvals(ctx context.Context) ([]model.PendingVoucher, error)
	Approve(ctx context.Context, actor uuid.UUID, id string) (model.Voucher, error)
	Reject(ctx context.Context, actor uuid.UUID, id string) error
	EndVoucher(ctx context.Context, actor uuid.UUID, id string) (model.Voucher, error)
	SetUsageLimit(ctx context.Context, actor uuid.UUID, id string, limit int32) (model.Voucher, error)
	Voucher(ctx context.Context, id, code string) (model.Voucher, error)
	Vouchers(ctx context.Context, status, token string) ([]model.Voucher, string, error)
	Assign(ctx context.Context, actor uuid.UUID, id string, userIDs []string) (int32, error)
	Unassign(ctx context.Context, actor uuid.UUID, id string, userIDs []string) (int32, error)
	CreateGiftRule(ctx context.Context, actor uuid.UUID, g model.GiftRule) (model.GiftRule, error)
	EndGiftRule(ctx context.Context, actor uuid.UUID, id string) (model.GiftRule, error)
	GiftRules(ctx context.Context, status string) ([]model.GiftRule, error)
	CreateFlashSale(ctx context.Context, actor uuid.UUID, s model.FlashSale) (model.FlashSale, error)
	EndFlashSale(ctx context.Context, actor uuid.UUID, id string) (model.FlashSale, error)
	FlashSale(ctx context.Context, id string) (model.FlashSale, error)
	FlashSales(ctx context.Context) ([]model.FlashSale, error)
}

// reasonHeader carries the machine-readable reason of a staff refusal (the gateway reads it).
const reasonHeader = "Error-Reason"

// AdminServer implements order.v1.PromotionAdminService. It runs behind authn.RequireRole, which puts the admin's
// account in the context, so it acts as that account; a shopper's token is not looked at.
type AdminServer struct {
	uc   PromotionUseCases
	base *Server // the mapping of the errors that are not a staff refusal
}

var _ orderv1connect.PromotionAdminServiceHandler = (*AdminServer)(nil)

// NewAdminServer returns the staff handler; s maps what is not a refusal.
func NewAdminServer(uc PromotionUseCases, s *Server) *AdminServer {
	return &AdminServer{uc: uc, base: s}
}

// actor is the admin the call acts as.
func actor(ctx context.Context) (uuid.UUID, error) {
	if a, ok := authn.StaffFrom(ctx); ok {
		return a, nil
	}
	return uuid.Nil, model.ErrUnauthenticated // not behind RequireRole: nothing to act as
}

// fail maps a refusal to a code per kind with the reason in a header; NOT_FOUND for what is not there; the rest as the shopper's API does.
func (s *AdminServer) fail(ctx context.Context, err error) error {
	var reason *model.Reason
	switch {
	case errors.As(err, &reason):
		code := connect.CodeInvalidArgument
		if errors.Is(err, model.ErrAlreadyExists) {
			code = connect.CodeAlreadyExists
		} else if errors.Is(err, model.ErrFailedPrecondition) {
			code = connect.CodeFailedPrecondition
		}
		e := connect.NewError(code, errors.New(reason.Code))
		e.Meta().Set(reasonHeader, reason.Code)
		return e
	case errors.Is(err, model.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, errors.New("not found"))
	}
	return s.base.toConnect(ctx, err)
}

func ts(t time.Time) *timestamppb.Timestamp { return timestamppb.New(t) }

func voucherMsg(v model.Voucher) *orderv1.Voucher {
	return &orderv1.Voucher{Id: v.ID, Code: v.Code, Kind: v.Kind, Value: v.Value, MaxDiscountVnd: v.MaxDiscount, MinOrderTotalVnd: v.MinOrder, StartsAt: ts(v.StartsAt), EndsAt: ts(v.EndsAt),
		UsageLimit: v.UsageLimit, PerUserLimit: v.PerUserLimit, UsedCount: v.UsedCount, IsPublic: v.Public, AssignedCount: v.AssignedCount, PendingId: v.PendingID}
}

func ruleMsg(g model.GiftRule) *orderv1.GiftRule {
	return &orderv1.GiftRule{Id: g.ID, Name: g.Name, TriggerSkuId: g.TriggerSku, MinOrderTotalVnd: g.MinOrder, GiftSkuId: g.GiftSku, GiftQty: g.Qty, StartsAt: ts(g.StartsAt), EndsAt: ts(g.EndsAt)}
}

// CreateVoucher implements PromotionAdminService.
func (s *AdminServer) CreateVoucher(ctx context.Context, req *connect.Request[orderv1.CreateVoucherRequest]) (*connect.Response[orderv1.CreateVoucherResponse], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	m := req.Msg
	v, err := s.uc.CreateVoucher(ctx, a, model.Voucher{ID: m.GetId(), Code: m.GetCode(), Kind: m.GetKind(), Value: m.GetValue(), MaxDiscount: m.GetMaxDiscountVnd(), MinOrder: m.GetMinOrderTotalVnd(),
		StartsAt: m.GetStartsAt().AsTime(), EndsAt: m.GetEndsAt().AsTime(), UsageLimit: m.GetUsageLimit(), PerUserLimit: m.GetPerUserLimit(), Public: m.GetIsPublic()})
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	requested(ctx, v)
	return connect.NewResponse(&orderv1.CreateVoucherResponse{Voucher: voucherMsg(v)}), nil
}

// ListVoucherApprovals implements PromotionAdminService.
func (s *AdminServer) ListVoucherApprovals(ctx context.Context, _ *connect.Request[orderv1.ListVoucherApprovalsRequest]) (*connect.Response[orderv1.ListVoucherApprovalsResponse], error) {
	if _, err := actor(ctx); err != nil {
		return nil, s.fail(ctx, err)
	}
	ps, err := s.uc.Approvals(ctx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	out := make([]*orderv1.VoucherApproval, len(ps))
	for i, p := range ps {
		out[i] = &orderv1.VoucherApproval{Id: p.ID, Action: p.Action, VoucherId: p.VoucherID, Voucher: voucherMsg(p.Voucher), RequestedBy: p.RequestedBy, RequestedAt: ts(p.RequestedAt), ExpiresAt: ts(p.ExpiresAt)}
	}
	return connect.NewResponse(&orderv1.ListVoucherApprovalsResponse{Approvals: out}), nil
}

// ApproveVoucherAction implements PromotionAdminService.
func (s *AdminServer) ApproveVoucherAction(ctx context.Context, req *connect.Request[orderv1.ApproveVoucherActionRequest]) (*connect.Response[orderv1.ApproveVoucherActionResponse], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	v, err := s.uc.Approve(ctx, a, req.Msg.GetId())
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.ApproveVoucherActionResponse{Voucher: voucherMsg(v)}), nil
}

// RejectVoucherAction implements PromotionAdminService.
func (s *AdminServer) RejectVoucherAction(ctx context.Context, req *connect.Request[orderv1.RejectVoucherActionRequest]) (*connect.Response[orderv1.RejectVoucherActionResponse], error) {
	a, err := actor(ctx)
	if err == nil {
		err = s.uc.Reject(ctx, a, req.Msg.GetId())
	}
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.RejectVoucherActionResponse{}), nil
}

// EndVoucher implements PromotionAdminService.
func (s *AdminServer) EndVoucher(ctx context.Context, req *connect.Request[orderv1.EndVoucherRequest]) (*connect.Response[orderv1.EndVoucherResponse], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	v, err := s.uc.EndVoucher(ctx, a, req.Msg.GetId())
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.EndVoucherResponse{Voucher: voucherMsg(v)}), nil
}

// SetVoucherUsageLimit implements PromotionAdminService.
func (s *AdminServer) SetVoucherUsageLimit(ctx context.Context, req *connect.Request[orderv1.SetVoucherUsageLimitRequest]) (*connect.Response[orderv1.SetVoucherUsageLimitResponse], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	v, err := s.uc.SetUsageLimit(ctx, a, req.Msg.GetId(), req.Msg.GetUsageLimit())
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	requested(ctx, v)
	return connect.NewResponse(&orderv1.SetVoucherUsageLimitResponse{Voucher: voucherMsg(v)}), nil
}

// requested counts a voucher change that was only filed for a second ADMIN (the StaffRoleChanged alert).
func requested(ctx context.Context, v model.Voucher) {
	if v.PendingID != "" {
		telemetry.Count(ctx, "staff_change_total", "action", "voucher_request")
	}
}

// GetVoucher implements PromotionAdminService.
func (s *AdminServer) GetVoucher(ctx context.Context, req *connect.Request[orderv1.GetVoucherRequest]) (*connect.Response[orderv1.GetVoucherResponse], error) {
	v, err := s.uc.Voucher(ctx, req.Msg.GetId(), req.Msg.GetCode())
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.GetVoucherResponse{Voucher: voucherMsg(v)}), nil
}

// ListVouchers implements PromotionAdminService.
func (s *AdminServer) ListVouchers(ctx context.Context, req *connect.Request[orderv1.ListVouchersRequest]) (*connect.Response[orderv1.ListVouchersResponse], error) {
	vs, next, err := s.uc.Vouchers(ctx, req.Msg.GetStatus(), req.Msg.GetPageToken())
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	res := &orderv1.ListVouchersResponse{NextPageToken: next}
	for _, v := range vs {
		res.Vouchers = append(res.Vouchers, voucherMsg(v))
	}
	return connect.NewResponse(res), nil
}

// AssignVoucher implements PromotionAdminService.
func (s *AdminServer) AssignVoucher(ctx context.Context, req *connect.Request[orderv1.AssignVoucherRequest]) (*connect.Response[orderv1.AssignVoucherResponse], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	n, err := s.uc.Assign(ctx, a, req.Msg.GetVoucherId(), req.Msg.GetUserIds())
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.AssignVoucherResponse{Changed: n}), nil
}

// UnassignVoucher implements PromotionAdminService.
func (s *AdminServer) UnassignVoucher(ctx context.Context, req *connect.Request[orderv1.UnassignVoucherRequest]) (*connect.Response[orderv1.UnassignVoucherResponse], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	n, err := s.uc.Unassign(ctx, a, req.Msg.GetVoucherId(), req.Msg.GetUserIds())
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.UnassignVoucherResponse{Changed: n}), nil
}

// CreateGiftRule implements PromotionAdminService.
func (s *AdminServer) CreateGiftRule(ctx context.Context, req *connect.Request[orderv1.CreateGiftRuleRequest]) (*connect.Response[orderv1.CreateGiftRuleResponse], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	m := req.Msg
	g, err := s.uc.CreateGiftRule(ctx, a, model.GiftRule{ID: m.GetId(), Name: m.GetName(), TriggerSku: m.GetTriggerSkuId(), MinOrder: m.GetMinOrderTotalVnd(), GiftSku: m.GetGiftSkuId(),
		Qty: m.GetGiftQty(), StartsAt: m.GetStartsAt().AsTime(), EndsAt: m.GetEndsAt().AsTime()})
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.CreateGiftRuleResponse{Rule: ruleMsg(g)}), nil
}

// EndGiftRule implements PromotionAdminService.
func (s *AdminServer) EndGiftRule(ctx context.Context, req *connect.Request[orderv1.EndGiftRuleRequest]) (*connect.Response[orderv1.EndGiftRuleResponse], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	g, err := s.uc.EndGiftRule(ctx, a, req.Msg.GetId())
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.EndGiftRuleResponse{Rule: ruleMsg(g)}), nil
}

// ListGiftRules implements PromotionAdminService.
func (s *AdminServer) ListGiftRules(ctx context.Context, req *connect.Request[orderv1.ListGiftRulesRequest]) (*connect.Response[orderv1.ListGiftRulesResponse], error) {
	rules, err := s.uc.GiftRules(ctx, req.Msg.GetStatus())
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	res := &orderv1.ListGiftRulesResponse{}
	for _, g := range rules {
		res.Rules = append(res.Rules, ruleMsg(g))
	}
	return connect.NewResponse(res), nil
}

// OrderUseCases is what the staff order handler needs from the service layer (service.Order).
type OrderUseCases interface {
	Cancel(ctx context.Context, staff uuid.UUID, id string) (string, error)
	CreateShipment(ctx context.Context, staff uuid.UUID, orderID string, s model.Shipment) (model.Shipment, error)
	RecordShipmentEvent(ctx context.Context, staff uuid.UUID, ev model.ShipmentEvent) (model.ShipmentResult, error)
	Orders(ctx context.Context, status, token string) ([]model.StaffOrder, string, error)
	StaffOrder(ctx context.Context, id string) (*model.StaffOrder, error)
	StaffContact(ctx context.Context, staff uuid.UUID, id string) (*model.StaffOrder, error)
	ImportCODStatement(ctx context.Context, staff uuid.UUID, st model.CODStatement) (model.CODImport, error)
}

// OrderAdminServer implements order.v1.OrderAdminService; like AdminServer it acts as the admin RequireRole found.
type OrderAdminServer struct {
	uc OrderUseCases
	a  *AdminServer // maps the refusals as for the promotion API
}

var _ orderv1connect.OrderAdminServiceHandler = (*OrderAdminServer)(nil)

// NewOrderAdminServer returns the handler.
func NewOrderAdminServer(uc OrderUseCases, a *AdminServer) *OrderAdminServer {
	return &OrderAdminServer{uc: uc, a: a}
}

// CancelOrder implements OrderAdminService.
func (s *OrderAdminServer) CancelOrder(ctx context.Context, req *connect.Request[orderv1.CancelOrderRequest]) (*connect.Response[orderv1.CancelOrderResponse], error) {
	staff, err := actor(ctx)
	if err != nil {
		return nil, s.a.fail(ctx, err)
	}
	status, err := s.uc.Cancel(ctx, staff, req.Msg.GetId())
	if err != nil {
		return nil, s.a.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.CancelOrderResponse{Status: status}), nil
}

// CreateShipment implements OrderAdminService.
func (s *OrderAdminServer) CreateShipment(ctx context.Context, req *connect.Request[orderv1.CreateShipmentRequest]) (*connect.Response[orderv1.CreateShipmentResponse], error) {
	staff, err := actor(ctx)
	if err != nil {
		return nil, s.a.fail(ctx, err)
	}
	m := req.Msg
	sh, err := s.uc.CreateShipment(ctx, staff, m.GetOrderId(), model.Shipment{Carrier: m.GetCarrier(), Tracking: m.GetTrackingCode(), WeightGrams: m.GetWeightGrams(), Fee: m.GetFee()})
	if err != nil {
		return nil, s.a.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.CreateShipmentResponse{ShipmentId: sh.ID, CodAmount: sh.CODAmount}), nil
}

// RecordShipmentEvent implements OrderAdminService.
func (s *OrderAdminServer) RecordShipmentEvent(ctx context.Context, req *connect.Request[orderv1.RecordShipmentEventRequest]) (*connect.Response[orderv1.RecordShipmentEventResponse], error) {
	staff, err := actor(ctx)
	if err != nil {
		return nil, s.a.fail(ctx, err)
	}
	m := req.Msg
	res, err := s.uc.RecordShipmentEvent(ctx, staff, model.ShipmentEvent{Carrier: m.GetCarrier(), Tracking: m.GetTrackingCode(), Status: m.GetStatus(), At: m.GetOccurredAt().AsTime()})
	if err != nil {
		return nil, s.a.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.RecordShipmentEventResponse{OrderStatus: res.Order, ShipmentStatus: res.Shipment, Applied: res.Applied}), nil
}

func summary(o model.StaffOrder) *orderv1.OrderSummary {
	m := &orderv1.OrderSummary{Id: o.ID, OrderNumber: o.Number, Status: o.Status, PaymentMethod: o.Method, Total: o.Total, PlacedAt: timestamppb.New(o.PlacedAt),
		Carrier: o.Carrier, ShipmentStatus: o.ShipmentStatus}
	if o.DeliveredAt != nil {
		m.DeliveredAt = timestamppb.New(*o.DeliveredAt)
	}
	return m
}

// ListOrders implements OrderAdminService.
func (s *OrderAdminServer) ListOrders(ctx context.Context, req *connect.Request[orderv1.ListOrdersRequest]) (*connect.Response[orderv1.ListOrdersResponse], error) {
	orders, next, err := s.uc.Orders(ctx, req.Msg.GetStatus(), req.Msg.GetPageToken())
	if err != nil {
		return nil, s.a.fail(ctx, err)
	}
	res := &orderv1.ListOrdersResponse{NextPageToken: next}
	for _, o := range orders {
		res.Orders = append(res.Orders, summary(o))
	}
	return connect.NewResponse(res), nil
}

// maskPhone keeps the first 4 and the last 3 characters: +849****567.
func maskPhone(p string) string {
	if len(p) < 8 {
		return strings.Repeat("*", len(p))
	}
	return p[:4] + strings.Repeat("*", len(p)-7) + p[len(p)-3:]
}

// maskName keeps the first letter of every word: N*** V*** A***.
func maskName(n string) string {
	w := strings.Fields(n)
	for i, x := range w {
		w[i] = string([]rune(x)[:1]) + "***"
	}
	return strings.Join(w, " ")
}

// provinceOf is the last comma-separated part of an address: the province or city.
func provinceOf(a string) string {
	if i := strings.LastIndex(a, ","); i >= 0 {
		return strings.TrimSpace(a[i+1:])
	}
	return ""
}

// GetOrderContact implements OrderAdminService.
func (s *OrderAdminServer) GetOrderContact(ctx context.Context, req *connect.Request[orderv1.GetOrderContactRequest]) (*connect.Response[orderv1.GetOrderContactResponse], error) {
	staff, err := actor(ctx)
	if err != nil {
		return nil, s.a.fail(ctx, err)
	}
	o, err := s.uc.StaffContact(ctx, staff, req.Msg.GetId())
	if err != nil {
		return nil, s.a.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.GetOrderContactResponse{RecipientName: o.Recipient, Phone: o.Phone, Address: o.Address}), nil
}

// GetOrder implements OrderAdminService.
func (s *OrderAdminServer) GetOrder(ctx context.Context, req *connect.Request[orderv1.GetOrderRequest]) (*connect.Response[orderv1.GetOrderResponse], error) {
	o, err := s.uc.StaffOrder(ctx, req.Msg.GetId())
	if err != nil {
		return nil, s.a.fail(ctx, err)
	}
	res := &orderv1.GetOrderResponse{Order: summary(*o), RecipientName: maskName(o.Recipient), Phone: maskPhone(o.Phone), Address: provinceOf(o.Address), TrackingCode: o.Tracking, CodAmount: o.CODAmount}
	for _, l := range o.Lines {
		res.Lines = append(res.Lines, &orderv1.StaffOrderLine{SkuCode: l.Code, ProductName: l.Name, VariantLabel: l.Variant, UnitPrice: l.Price, Qty: l.Qty, IsGift: l.Gift})
	}
	for _, h := range o.History {
		res.History = append(res.History, &orderv1.OrderTransition{FromStatus: h.From, ToStatus: h.To, Actor: h.Actor, Reason: h.Reason, At: timestamppb.New(h.At)})
	}
	return connect.NewResponse(res), nil
}

// ImportCODStatement implements OrderAdminService.
func (s *OrderAdminServer) ImportCODStatement(ctx context.Context, req *connect.Request[orderv1.ImportCODStatementRequest]) (*connect.Response[orderv1.ImportCODStatementResponse], error) {
	staff, err := actor(ctx)
	if err != nil {
		return nil, s.a.fail(ctx, err)
	}
	m := req.Msg
	st := model.CODStatement{Carrier: m.GetCarrier(), Ref: m.GetStatementRef(), Start: m.GetPeriodStart(), End: m.GetPeriodEnd(), Total: m.GetTotalAmount()}
	for _, l := range m.GetLines() {
		st.Lines = append(st.Lines, model.CODEntry{Tracking: l.GetTrackingCode(), Amount: l.GetAmount()})
	}
	res, err := s.uc.ImportCODStatement(ctx, staff, st)
	if err != nil {
		return nil, s.a.fail(ctx, err)
	}
	out := &orderv1.ImportCODStatementResponse{StatementId: res.ID, AlreadyImported: res.Already, Collected: res.Collected}
	for _, c := range res.Short {
		out.Short = append(out.Short, &orderv1.CODShortfall{OrderNumber: c.Number, Expected: c.Expected, Settled: c.Settled})
	}
	for _, c := range res.Overpaid {
		out.Overpaid = append(out.Overpaid, &orderv1.CODShortfall{OrderNumber: c.Number, Expected: c.Expected, Settled: c.Settled})
	}
	for _, r := range res.Rejected {
		out.RejectedLines = append(out.RejectedLines, &orderv1.RejectedCODLine{TrackingCode: r.Tracking, Problem: r.Problem})
	}
	return connect.NewResponse(out), nil
}
