package staffapi

import (
	"context"
	"net/http"

	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/rest"
)

// Promotion routes (B6.6b, B6.7), on the staff-api listener: vouchers, gift rules and flash sales. Like the catalog routes the bodies are
// the proto messages of order.v1.PromotionAdminService in JSON form, and a request passes RequireStaff, user's
// AuthorizeStaff, and then order checks the token's ADMIN role again. A private voucher is given to customers by
// phone number: the phones are turned into account ids by user, and order never sees them.
const promoRoute = "/admin/api/v1/promotions/"

// StaffPromotion is the promotion API as these routes need it (order.Client made for staff calls).
type StaffPromotion interface {
	CreateVoucher(ctx context.Context, r *orderv1.CreateVoucherRequest) (*orderv1.CreateVoucherResponse, error)
	ListVoucherApprovals(ctx context.Context, r *orderv1.ListVoucherApprovalsRequest) (*orderv1.ListVoucherApprovalsResponse, error)
	ApproveVoucherAction(ctx context.Context, r *orderv1.ApproveVoucherActionRequest) (*orderv1.ApproveVoucherActionResponse, error)
	RejectVoucherAction(ctx context.Context, r *orderv1.RejectVoucherActionRequest) (*orderv1.RejectVoucherActionResponse, error)
	EndVoucher(ctx context.Context, r *orderv1.EndVoucherRequest) (*orderv1.EndVoucherResponse, error)
	SetVoucherUsageLimit(ctx context.Context, r *orderv1.SetVoucherUsageLimitRequest) (*orderv1.SetVoucherUsageLimitResponse, error)
	GetVoucher(ctx context.Context, r *orderv1.GetVoucherRequest) (*orderv1.GetVoucherResponse, error)
	ListVouchers(ctx context.Context, r *orderv1.ListVouchersRequest) (*orderv1.ListVouchersResponse, error)
	AssignVoucher(ctx context.Context, r *orderv1.AssignVoucherRequest) (*orderv1.AssignVoucherResponse, error)
	UnassignVoucher(ctx context.Context, r *orderv1.UnassignVoucherRequest) (*orderv1.UnassignVoucherResponse, error)
	CreateGiftRule(ctx context.Context, r *orderv1.CreateGiftRuleRequest) (*orderv1.CreateGiftRuleResponse, error)
	EndGiftRule(ctx context.Context, r *orderv1.EndGiftRuleRequest) (*orderv1.EndGiftRuleResponse, error)
	ListGiftRules(ctx context.Context, r *orderv1.ListGiftRulesRequest) (*orderv1.ListGiftRulesResponse, error)
	CreateFlashSale(ctx context.Context, r *orderv1.CreateFlashSaleRequest) (*orderv1.CreateFlashSaleResponse, error)
	EndFlashSale(ctx context.Context, r *orderv1.EndFlashSaleRequest) (*orderv1.EndFlashSaleResponse, error)
	GetFlashSale(ctx context.Context, r *orderv1.GetFlashSaleRequest) (*orderv1.GetFlashSaleResponse, error)
	ListFlashSales(ctx context.Context, r *orderv1.ListFlashSalesRequest) (*orderv1.ListFlashSalesResponse, error)
}

// CustomerResolver turns phones into the ids of the ACTIVE accounts that have them (user.Client).
type CustomerResolver interface {
	ResolveCustomers(ctx context.Context, phones []string) (ids, unmatched []string, err error)
}

// WithPromotions adds the promotion routes to the handler.
func (h *StaffAdminHandler) WithPromotions(p StaffPromotion, c CustomerResolver) *StaffAdminHandler {
	h.promo, h.customers = p, c
	return h
}

func (h *StaffAdminHandler) registerPromotions(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	read, write := h.routes(require)
	step := h.step(write)
	mux.Handle("GET "+promoRoute+"vouchers", read(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if code := q.Get("code"); code != "" { // customer support has the code the shopper typed, not an id
			answer[*orderv1.GetVoucherResponse](h, w, r)(h.promo.GetVoucher(r.Context(), &orderv1.GetVoucherRequest{Code: code}))
			return
		}
		answer[*orderv1.ListVouchersResponse](h, w, r)(h.promo.ListVouchers(r.Context(), &orderv1.ListVouchersRequest{Status: q.Get("status"), PageToken: q.Get("pageToken")}))
	}))
	mux.Handle("GET "+promoRoute+"voucher-approvals", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*orderv1.ListVoucherApprovalsResponse](h, w, r)(h.promo.ListVoucherApprovals(r.Context(), &orderv1.ListVoucherApprovalsRequest{}))
	}))
	mux.Handle("POST "+promoRoute+"voucher-approvals/{id}/approve", step(h.requesterHoldsAdmin(h.voucherRequester, change(h, maxEmptyBody, func() *orderv1.ApproveVoucherActionRequest { return &orderv1.ApproveVoucherActionRequest{} },
		func(m *orderv1.ApproveVoucherActionRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.promo.ApproveVoucherAction))))
	mux.Handle("POST "+promoRoute+"voucher-approvals/{id}/reject", step(change(h, maxEmptyBody, func() *orderv1.RejectVoucherActionRequest { return &orderv1.RejectVoucherActionRequest{} },
		func(m *orderv1.RejectVoucherActionRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.promo.RejectVoucherAction)))
	mux.Handle("POST "+promoRoute+"vouchers", step(change(h, maxAdminBody, func() *orderv1.CreateVoucherRequest { return &orderv1.CreateVoucherRequest{} }, nil, h.promo.CreateVoucher)))
	mux.Handle("GET "+promoRoute+"vouchers/{id}", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*orderv1.GetVoucherResponse](h, w, r)(h.promo.GetVoucher(r.Context(), &orderv1.GetVoucherRequest{Id: r.PathValue("id")}))
	}))
	mux.Handle("POST "+promoRoute+"vouchers/{id}/end", write(change(h, maxAdminBody, func() *orderv1.EndVoucherRequest { return &orderv1.EndVoucherRequest{} },
		func(m *orderv1.EndVoucherRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.promo.EndVoucher)))
	mux.Handle("POST "+promoRoute+"vouchers/{id}/usage-limit", step(change(h, maxAdminBody, func() *orderv1.SetVoucherUsageLimitRequest { return &orderv1.SetVoucherUsageLimitRequest{} },
		func(m *orderv1.SetVoucherUsageLimitRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.promo.SetVoucherUsageLimit)))
	mux.Handle("POST "+promoRoute+"vouchers/{id}/assignments", step(h.byPhone(func(ctx context.Context, id string, ids []string) (int32, error) {
		m, err := h.promo.AssignVoucher(ctx, &orderv1.AssignVoucherRequest{VoucherId: id, UserIds: ids})
		return m.GetChanged(), err
	})))
	// Taking it back is a POST too: the account ids would be in the URL, and so in the access log.
	mux.Handle("POST "+promoRoute+"vouchers/{id}/assignments/remove", step(h.byPhone(func(ctx context.Context, id string, ids []string) (int32, error) {
		m, err := h.promo.UnassignVoucher(ctx, &orderv1.UnassignVoucherRequest{VoucherId: id, UserIds: ids})
		return m.GetChanged(), err
	})))
	mux.Handle("GET "+promoRoute+"gift-rules", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*orderv1.ListGiftRulesResponse](h, w, r)(h.promo.ListGiftRules(r.Context(), &orderv1.ListGiftRulesRequest{Status: r.URL.Query().Get("status")}))
	}))
	mux.Handle("POST "+promoRoute+"gift-rules", step(change(h, maxAdminBody, func() *orderv1.CreateGiftRuleRequest { return &orderv1.CreateGiftRuleRequest{} }, nil, h.promo.CreateGiftRule)))
	mux.Handle("POST "+promoRoute+"gift-rules/{id}/end", write(change(h, maxAdminBody, func() *orderv1.EndGiftRuleRequest { return &orderv1.EndGiftRuleRequest{} },
		func(m *orderv1.EndGiftRuleRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.promo.EndGiftRule)))
	mux.Handle("GET "+promoRoute+"flash-sales", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*orderv1.ListFlashSalesResponse](h, w, r)(h.promo.ListFlashSales(r.Context(), &orderv1.ListFlashSalesRequest{}))
	}))
	mux.Handle("POST "+promoRoute+"flash-sales", step(change(h, maxAdminBody, func() *orderv1.CreateFlashSaleRequest { return &orderv1.CreateFlashSaleRequest{} }, nil, h.promo.CreateFlashSale)))
	mux.Handle("GET "+promoRoute+"flash-sales/{id}", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*orderv1.GetFlashSaleResponse](h, w, r)(h.promo.GetFlashSale(r.Context(), &orderv1.GetFlashSaleRequest{Id: r.PathValue("id")}))
	}))
	mux.Handle("POST "+promoRoute+"flash-sales/{id}/end", write(change(h, maxAdminBody, func() *orderv1.EndFlashSaleRequest { return &orderv1.EndFlashSaleRequest{} },
		func(m *orderv1.EndFlashSaleRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.promo.EndFlashSale)))
}

// byPhone reads {"phones": [...]}, resolves them to accounts and calls act with the voucher of the path; it answers how
// many accounts changed and how many phones matched no account: a count, never the phones, so a hijacked tab cannot test numbers one by one.
func (h *StaffAdminHandler) byPhone(act func(ctx context.Context, voucherID string, userIDs []string) (int32, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Phones []string `json:"phones"`
		}
		if !rest.Decode(w, r, maxAdminBody, &b) {
			return
		}
		ids, unmatched, err := h.customers.ResolveCustomers(r.Context(), b.Phones)
		var changed int32
		if err == nil && len(ids) > 0 {
			changed, err = act(r.Context(), r.PathValue("id"), ids)
		} else if err == nil { // nothing matched: order need not act, but a voucher that does not exist is still the admin's mistake
			_, err = h.promo.GetVoucher(r.Context(), &orderv1.GetVoucherRequest{Id: r.PathValue("id")})
		}
		if err != nil {
			h.fail(w, r, err)
			return
		}
		rest.OK(w, map[string]any{"changed": changed, "unmatched": len(unmatched)})
	}
}

// voucherRequester is who filed the open voucher request id, "" when there is none.
func (h *StaffAdminHandler) voucherRequester(ctx context.Context, id string) (string, error) {
	l, err := h.promo.ListVoucherApprovals(ctx, &orderv1.ListVoucherApprovalsRequest{})
	for _, a := range l.GetApprovals() {
		if a.GetId() == id {
			return a.GetRequestedBy(), err
		}
	}
	return "", err
}
