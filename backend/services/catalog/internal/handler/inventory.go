package handler

import (
	"context"
	"fmt"

	"connectrpc.com/connect"

	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// Allow says which service may call which procedure (go-common/authn: a procedure with no entry
// is refused). Reads are for the gateway and for order, which re-prices at checkout; stock and flash sale prices are
// order's alone, the gateway never touches it; the staff writes (CatalogAdminService) are the gateway's
// alone. TestEveryProcedureHasAnAllowEntry keeps this complete.
var Allow = map[string][]string{
	catalogv1connect.CatalogServiceGetProductProcedure:        {"gateway", "order"},
	catalogv1connect.CatalogServiceGetProductBySlugProcedure:  {"gateway", "order"},
	catalogv1connect.CatalogServiceGetProductsProcedure:       {"gateway", "order", "cart"},
	catalogv1connect.CatalogServiceListProductsProcedure:      {"gateway", "order"},
	catalogv1connect.CatalogServiceSearchProductsProcedure:    {"gateway", "order"},
	catalogv1connect.CatalogServiceGetCategoriesProcedure:     {"gateway", "order"},
	catalogv1connect.CatalogServiceListCategoriesProcedure:    {"gateway", "order"},
	catalogv1connect.CatalogServiceGetRatingSummaryProcedure:  {"gateway", "order"},
	catalogv1connect.CatalogServiceGetProductImagesProcedure:  {"gateway"},
	catalogv1connect.CatalogServiceGetPricesProcedure:         {"gateway", "order", "cart"},
	catalogv1connect.CatalogServiceGetAvailabilityProcedure:   {"cart"},
	catalogv1connect.CatalogServiceReserveProcedure:           {"order"},
	catalogv1connect.CatalogServiceReleaseProcedure:           {"order"},
	catalogv1connect.CatalogServiceCommitProcedure:            {"order"},
	catalogv1connect.CatalogServiceRestockProcedure:           {"order"},
	catalogv1connect.CatalogServiceScheduleFlashSaleProcedure: {"order"},
	catalogv1connect.CatalogServiceEndFlashSaleProcedure:      {"order"},

	catalogv1connect.ReviewServiceCreateReviewProcedure:            {"gateway"},
	catalogv1connect.ReviewReadServiceGetProductRatingsProcedure:   {"gateway"},
	catalogv1connect.ReviewReadServiceListProductReviewsProcedure:  {"gateway"},
	catalogv1connect.ReviewAdminServiceListPendingReviewsProcedure: {"gateway"},
	catalogv1connect.ReviewAdminServiceSetReviewStatusProcedure:    {"gateway"},

	catalogv1connect.CatalogAdminServiceGetAdminProductProcedure:     {"gateway"},
	catalogv1connect.CatalogAdminServiceListAdminProductsProcedure:   {"gateway"},
	catalogv1connect.CatalogAdminServiceListAdminSkusProcedure:       {"gateway"},
	catalogv1connect.CatalogAdminServiceListAdminTaxonomyProcedure:   {"gateway"},
	catalogv1connect.CatalogAdminServiceCreateProductProcedure:       {"gateway"},
	catalogv1connect.CatalogAdminServiceUpdateProductProcedure:       {"gateway"},
	catalogv1connect.CatalogAdminServiceSetProductStatusProcedure:    {"gateway"},
	catalogv1connect.CatalogAdminServiceAddOptionValueProcedure:      {"gateway"},
	catalogv1connect.CatalogAdminServiceAddSkuProcedure:              {"gateway"},
	catalogv1connect.CatalogAdminServiceUpdateSkuProcedure:           {"gateway"},
	catalogv1connect.CatalogAdminServiceSetSkuPriceProcedure:         {"gateway"},
	catalogv1connect.CatalogAdminServiceListPriceApprovalsProcedure:  {"gateway"},
	catalogv1connect.CatalogAdminServiceApprovePriceChangeProcedure:  {"gateway"},
	catalogv1connect.CatalogAdminServiceRejectPriceChangeProcedure:   {"gateway"},
	catalogv1connect.CatalogAdminServiceCreatePriceScheduleProcedure: {"gateway"},
	catalogv1connect.CatalogAdminServiceEndPriceScheduleProcedure:    {"gateway"},
	catalogv1connect.CatalogAdminServiceGetProductStockProcedure:     {"gateway"},
	catalogv1connect.CatalogAdminServiceReceiveStockProcedure:        {"gateway"},
	catalogv1connect.CatalogAdminServiceAdjustStockProcedure:         {"gateway"},
	catalogv1connect.CatalogAdminServiceCreateBundleProcedure:        {"gateway"},
}

// GetAvailability implements CatalogService.GetAvailability.
func (s *CatalogServer) GetAvailability(ctx context.Context, req *connect.Request[catalogv1.GetAvailabilityRequest]) (*connect.Response[catalogv1.GetAvailabilityResponse], error) {
	got, err := s.uc.GetAvailability(ctx, req.Msg.GetSkuIds())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	out := make([]*catalogv1.SkuAvailability, len(got))
	for i, a := range got {
		out[i] = &catalogv1.SkuAvailability{SkuId: a.SkuID, AvailableQty: int32(a.Qty)} //nolint:gosec // capped at 99
	}
	return connect.NewResponse(&catalogv1.GetAvailabilityResponse{Availability: out}), nil
}

// Reserve implements CatalogService.Reserve.
func (s *CatalogServer) Reserve(ctx context.Context, req *connect.Request[catalogv1.ReserveRequest]) (*connect.Response[catalogv1.ReserveResponse], error) {
	lines := make([]model.StockLine, len(req.Msg.GetLines()))
	for i, l := range req.Msg.GetLines() {
		lines[i] = model.StockLine{SkuID: l.GetSkuId(), Qty: int(l.GetQty())}
	}
	if err := s.uc.Reserve(ctx, req.Msg.GetOrderId(), lines); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.ReserveResponse{}), nil
}

// Release implements CatalogService.Release.
func (s *CatalogServer) Release(ctx context.Context, req *connect.Request[catalogv1.ReleaseRequest]) (*connect.Response[catalogv1.ReleaseResponse], error) {
	if err := s.uc.Release(ctx, req.Msg.GetOrderId()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.ReleaseResponse{}), nil
}

// Commit implements CatalogService.Commit.
func (s *CatalogServer) Commit(ctx context.Context, req *connect.Request[catalogv1.CommitRequest]) (*connect.Response[catalogv1.CommitResponse], error) {
	if err := s.uc.Commit(ctx, req.Msg.GetOrderId()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.CommitResponse{}), nil
}

// Restock implements CatalogService.Restock.
func (s *CatalogServer) Restock(ctx context.Context, req *connect.Request[catalogv1.RestockRequest]) (*connect.Response[catalogv1.RestockResponse], error) {
	if err := s.uc.Restock(ctx, req.Msg.GetOrderId()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.RestockResponse{}), nil
}

// ScheduleFlashSale implements CatalogService.ScheduleFlashSale.
func (s *CatalogServer) ScheduleFlashSale(ctx context.Context, req *connect.Request[catalogv1.ScheduleFlashSaleRequest]) (*connect.Response[catalogv1.ScheduleFlashSaleResponse], error) {
	if req.Msg.GetStartsAt() == nil || req.Msg.GetEndsAt() == nil {
		return nil, s.toConnect(ctx, fmt.Errorf("%w: starts_at and ends_at are required", model.ErrInvalidArgument))
	}
	items := make([]model.FlashPrice, len(req.Msg.GetItems()))
	for i, it := range req.Msg.GetItems() {
		items[i] = model.FlashPrice{SkuID: it.GetSkuId(), Price: it.GetPriceVnd()}
	}
	if err := s.uc.ScheduleFlashSale(ctx, req.Msg.GetFlashSaleId(), items, req.Msg.GetStartsAt().AsTime(), req.Msg.GetEndsAt().AsTime()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.ScheduleFlashSaleResponse{}), nil
}

// EndFlashSale implements CatalogService.EndFlashSale.
func (s *CatalogServer) EndFlashSale(ctx context.Context, req *connect.Request[catalogv1.EndFlashSaleRequest]) (*connect.Response[catalogv1.EndFlashSaleResponse], error) {
	if err := s.uc.EndFlashSale(ctx, req.Msg.GetFlashSaleId(), req.Msg.GetSkuId()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.EndFlashSaleResponse{}), nil
}
