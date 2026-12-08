package handler

import (
	"context"

	"connectrpc.com/connect"

	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

func flashMsg(f model.FlashSale) *orderv1.FlashSale {
	m := &orderv1.FlashSale{Id: f.ID, Name: f.Name, StartsAt: ts(f.StartsAt), EndsAt: ts(f.EndsAt), Ended: f.Ended}
	for _, it := range f.Items {
		m.Items = append(m.Items, &orderv1.FlashSaleItem{SkuId: it.SkuID, SalePriceVnd: it.SalePrice, Quota: it.Quota, Sold: it.Sold, PerUserLimit: it.PerUserLimit})
	}
	return m
}

// CreateFlashSale implements PromotionAdminService.
func (s *AdminServer) CreateFlashSale(ctx context.Context, req *connect.Request[orderv1.CreateFlashSaleRequest]) (*connect.Response[orderv1.CreateFlashSaleResponse], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	m := req.Msg
	f := model.FlashSale{ID: m.GetId(), Name: m.GetName(), StartsAt: m.GetStartsAt().AsTime(), EndsAt: m.GetEndsAt().AsTime()}
	for _, it := range m.GetItems() {
		f.Items = append(f.Items, model.FlashItem{SkuID: it.GetSkuId(), SalePrice: it.GetSalePriceVnd(), Quota: it.GetQuota(), PerUserLimit: it.GetPerUserLimit()})
	}
	got, err := s.uc.CreateFlashSale(ctx, a, f)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.CreateFlashSaleResponse{Sale: flashMsg(got)}), nil
}

// EndFlashSale implements PromotionAdminService.
func (s *AdminServer) EndFlashSale(ctx context.Context, req *connect.Request[orderv1.EndFlashSaleRequest]) (*connect.Response[orderv1.EndFlashSaleResponse], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	got, err := s.uc.EndFlashSale(ctx, a, req.Msg.GetId())
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.EndFlashSaleResponse{Sale: flashMsg(got)}), nil
}

// GetFlashSale implements PromotionAdminService.
func (s *AdminServer) GetFlashSale(ctx context.Context, req *connect.Request[orderv1.GetFlashSaleRequest]) (*connect.Response[orderv1.GetFlashSaleResponse], error) {
	got, err := s.uc.FlashSale(ctx, req.Msg.GetId())
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return connect.NewResponse(&orderv1.GetFlashSaleResponse{Sale: flashMsg(got)}), nil
}

// ListFlashSales implements PromotionAdminService.
func (s *AdminServer) ListFlashSales(ctx context.Context, _ *connect.Request[orderv1.ListFlashSalesRequest]) (*connect.Response[orderv1.ListFlashSalesResponse], error) {
	sales, err := s.uc.FlashSales(ctx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	res := &orderv1.ListFlashSalesResponse{}
	for _, f := range sales {
		res.Sales = append(res.Sales, flashMsg(f))
	}
	return connect.NewResponse(res), nil
}
