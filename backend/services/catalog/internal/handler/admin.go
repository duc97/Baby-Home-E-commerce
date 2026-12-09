package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

func actor(ctx context.Context) (uuid.UUID, error) {
	if a, ok := authn.StaffFrom(ctx); ok {
		return a, nil
	}
	return uuid.Nil, model.ErrUnauthenticated // not behind RequireRole: nothing to act as
}

// AdminUseCases is what the admin handler needs from the service layer (service.Admin).
type AdminUseCases interface {
	GetProduct(ctx context.Context, id string) (model.AdminProduct, error)
	ListProducts(ctx context.Context, f model.AdminProductFilter, token string) ([]model.ProductRow, string, error)
	Taxonomy(ctx context.Context) ([]model.AdminBrand, []model.AdminCategory, error)
	FindSkus(ctx context.Context, q string) ([]model.SkuHit, error)
	CreateProduct(ctx context.Context, actor uuid.UUID, p model.NewProduct) (model.AdminProduct, error)
	UpdateProduct(ctx context.Context, actor uuid.UUID, id string, version int32, f model.ProductFields, tr map[model.Locale]model.TranslationInput) (model.AdminProduct, error)
	SetProductStatus(ctx context.Context, actor uuid.UUID, id string, version int32, to model.ProductStatus) (model.AdminProduct, error)
	AddOptionValue(ctx context.Context, actor uuid.UUID, productID, optionID string, version int32, labels map[model.Locale]string) (model.AdminProduct, error)
	AddSku(ctx context.Context, actor uuid.UUID, productID string, version int32, s model.NewSku) (model.AdminProduct, error)
	UpdateSku(ctx context.Context, actor uuid.UUID, productID, skuID string, version int32, p model.SkuPatch) (model.AdminProduct, error)
	SetSkuPrice(ctx context.Context, actor uuid.UUID, productID, skuID string, version int32, p model.PriceChange) (model.AdminProduct, error)
	PendingPrices(ctx context.Context) ([]model.PendingPrice, error)
	ApprovePrice(ctx context.Context, actor uuid.UUID, id string) (model.AdminProduct, error)
	RejectPrice(ctx context.Context, actor uuid.UUID, id string) error
	CreatePriceSchedule(ctx context.Context, actor uuid.UUID, productID, skuID string, version int32, c model.Campaign) (model.AdminProduct, error)
	EndPriceSchedule(ctx context.Context, actor uuid.UUID, productID, skuID, scheduleID string, version int32) (model.AdminProduct, error)
	CreateBundle(ctx context.Context, actor uuid.UUID, productID string, version int32, b model.NewBundle) (model.AdminProduct, error)
	GetProductStock(ctx context.Context, productID string) ([]model.SkuStock, error)
	ReceiveStock(ctx context.Context, actor uuid.UUID, receiptID, note string, lines []model.ReceiptLine) ([]model.SkuStock, error)
	AdjustStock(ctx context.Context, actor uuid.UUID, adjustmentID, note string, lines []model.StockCount) ([]model.SkuStock, error)
}

// AdminServer implements catalog.v1.CatalogAdminService: parse, call the service, map the result or the error.
type AdminServer struct {
	uc  AdminUseCases
	log *slog.Logger
}

var _ catalogv1connect.CatalogAdminServiceHandler = (*AdminServer)(nil)

// NewAdminServer returns the handler; serve it behind AdminOnly.
func NewAdminServer(uc AdminUseCases, logger *slog.Logger) *AdminServer {
	return &AdminServer{uc: uc, log: logger}
}

// act runs one write as the verified account and maps its outcome; the result is the product, as the admin sees it.
func act[Resp any](ctx context.Context, s *AdminServer, wrap func(*catalogv1.AdminProduct) *Resp, do func(uuid.UUID) (model.AdminProduct, error)) (*connect.Response[Resp], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	p, err := do(a)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(wrap(toAdminProduct(p))), nil
}

// GetAdminProduct implements CatalogAdminService.GetAdminProduct.
func (s *AdminServer) GetAdminProduct(ctx context.Context, req *connect.Request[catalogv1.GetAdminProductRequest]) (*connect.Response[catalogv1.GetAdminProductResponse], error) {
	return act(ctx, s, func(p *catalogv1.AdminProduct) *catalogv1.GetAdminProductResponse {
		return &catalogv1.GetAdminProductResponse{Product: p}
	},
		func(uuid.UUID) (model.AdminProduct, error) { return s.uc.GetProduct(ctx, req.Msg.GetId()) })
}

// ListAdminProducts implements CatalogAdminService.ListAdminProducts.
func (s *AdminServer) ListAdminProducts(ctx context.Context, req *connect.Request[catalogv1.ListAdminProductsRequest]) (*connect.Response[catalogv1.ListAdminProductsResponse], error) {
	if _, err := actor(ctx); err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	m := req.Msg
	rows, next, err := s.uc.ListProducts(ctx, model.AdminProductFilter{Statuses: m.GetStatuses(), Q: m.GetQ(), BrandID: m.GetBrandId(),
		CategoryID: m.GetCategoryId(), OnlyOutOfStock: m.GetOnlyOutOfStock()}, m.GetPageToken())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	out := make([]*catalogv1.AdminProductRow, len(rows))
	for i, p := range rows {
		out[i] = &catalogv1.AdminProductRow{Id: p.ID, Status: string(p.Status), Name: p.Name, UpdatedAt: timestamppb.New(p.UpdatedAt),
			SellingPriceVnd: p.SellingPrice, OnSchedule: p.OnSchedule, ActiveSkus: p.ActiveSkus, TotalSkus: p.TotalSkus,
			OutOfStockSkus: p.OutOfStock, Available: p.Available, MatchedSkuCode: p.MatchedSku, Version: p.Version}
	}
	return connect.NewResponse(&catalogv1.ListAdminProductsResponse{Products: out, NextPageToken: next}), nil
}

// ListAdminTaxonomy implements CatalogAdminService.ListAdminTaxonomy.
func (s *AdminServer) ListAdminTaxonomy(ctx context.Context, _ *connect.Request[catalogv1.ListAdminTaxonomyRequest]) (*connect.Response[catalogv1.ListAdminTaxonomyResponse], error) {
	if _, err := actor(ctx); err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	brands, cats, err := s.uc.Taxonomy(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	out := &catalogv1.ListAdminTaxonomyResponse{}
	for _, b := range brands {
		out.Brands = append(out.Brands, &catalogv1.AdminBrand{Id: b.ID, Name: b.Name})
	}
	for _, c := range cats {
		out.Categories = append(out.Categories, &catalogv1.AdminCategory{Id: c.ID, Name: c.Name, Depth: c.Depth})
	}
	return connect.NewResponse(out), nil
}

// ListAdminSkus implements CatalogAdminService.ListAdminSkus.
func (s *AdminServer) ListAdminSkus(ctx context.Context, req *connect.Request[catalogv1.ListAdminSkusRequest]) (*connect.Response[catalogv1.ListAdminSkusResponse], error) {
	if _, err := actor(ctx); err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	hits, err := s.uc.FindSkus(ctx, req.Msg.GetQ())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	out := make([]*catalogv1.AdminSkuRow, len(hits))
	for i, h := range hits {
		out[i] = &catalogv1.AdminSkuRow{Id: h.ID, SkuCode: h.Code, ProductId: h.ProductID, ProductName: h.ProductName}
	}
	return connect.NewResponse(&catalogv1.ListAdminSkusResponse{Skus: out}), nil
}

// CreateProduct implements CatalogAdminService.CreateProduct.
func (s *AdminServer) CreateProduct(ctx context.Context, req *connect.Request[catalogv1.CreateProductRequest]) (*connect.Response[catalogv1.CreateProductResponse], error) {
	m := req.Msg
	f, err := fieldsOf(m.GetProduct())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	p := model.NewProduct{Fields: f, Translations: translationsOf(m.GetTranslations()),
		Price: m.GetSkuDefaults().GetPriceVnd(), WeightGrams: m.GetSkuDefaults().GetWeightGrams(), CodePrefix: m.GetSkuDefaults().GetSkuCodePrefix()}
	for _, o := range m.GetOptions() {
		opt := model.OptionInput{Names: byLocale(o.GetNames())}
		for _, v := range o.GetValues() {
			opt.Values = append(opt.Values, byLocale(v.GetLabels()))
		}
		p.Options = append(p.Options, opt)
	}
	return act(ctx, s, func(p *catalogv1.AdminProduct) *catalogv1.CreateProductResponse {
		return &catalogv1.CreateProductResponse{Product: p}
	},
		func(a uuid.UUID) (model.AdminProduct, error) { return s.uc.CreateProduct(ctx, a, p) })
}

// UpdateProduct implements CatalogAdminService.UpdateProduct.
func (s *AdminServer) UpdateProduct(ctx context.Context, req *connect.Request[catalogv1.UpdateProductRequest]) (*connect.Response[catalogv1.UpdateProductResponse], error) {
	m := req.Msg
	f, err := fieldsOf(m.GetProduct())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return act(ctx, s, func(p *catalogv1.AdminProduct) *catalogv1.UpdateProductResponse {
		return &catalogv1.UpdateProductResponse{Product: p}
	},
		func(a uuid.UUID) (model.AdminProduct, error) {
			return s.uc.UpdateProduct(ctx, a, m.GetId(), m.GetVersion(), f, translationsOf(m.GetTranslations()))
		})
}

// SetProductStatus implements CatalogAdminService.SetProductStatus.
func (s *AdminServer) SetProductStatus(ctx context.Context, req *connect.Request[catalogv1.SetProductStatusRequest]) (*connect.Response[catalogv1.SetProductStatusResponse], error) {
	m := req.Msg
	return act(ctx, s, func(p *catalogv1.AdminProduct) *catalogv1.SetProductStatusResponse {
		return &catalogv1.SetProductStatusResponse{Product: p}
	},
		func(a uuid.UUID) (model.AdminProduct, error) {
			return s.uc.SetProductStatus(ctx, a, m.GetId(), m.GetVersion(), model.ProductStatus(m.GetStatus()))
		})
}

// AddOptionValue implements CatalogAdminService.AddOptionValue.
func (s *AdminServer) AddOptionValue(ctx context.Context, req *connect.Request[catalogv1.AddOptionValueRequest]) (*connect.Response[catalogv1.AddOptionValueResponse], error) {
	m := req.Msg
	return act(ctx, s, func(p *catalogv1.AdminProduct) *catalogv1.AddOptionValueResponse {
		return &catalogv1.AddOptionValueResponse{Product: p}
	},
		func(a uuid.UUID) (model.AdminProduct, error) {
			return s.uc.AddOptionValue(ctx, a, m.GetProductId(), m.GetOptionId(), m.GetVersion(), byLocale(m.GetLabels()))
		})
}

// AddSku implements CatalogAdminService.AddSku.
func (s *AdminServer) AddSku(ctx context.Context, req *connect.Request[catalogv1.AddSkuRequest]) (*connect.Response[catalogv1.AddSkuResponse], error) {
	m := req.Msg
	sku := model.NewSku{ValueIDs: m.GetValueIds(), Code: m.GetSkuCode(), Barcode: m.GetBarcode(), Price: m.GetPriceVnd(), CompareAt: m.GetCompareAtPriceVnd(), WeightGrams: m.GetWeightGrams()}
	return act(ctx, s, func(p *catalogv1.AdminProduct) *catalogv1.AddSkuResponse {
		return &catalogv1.AddSkuResponse{Product: p}
	},
		func(a uuid.UUID) (model.AdminProduct, error) {
			return s.uc.AddSku(ctx, a, m.GetProductId(), m.GetVersion(), sku)
		})
}

// UpdateSku implements CatalogAdminService.UpdateSku.
func (s *AdminServer) UpdateSku(ctx context.Context, req *connect.Request[catalogv1.UpdateSkuRequest]) (*connect.Response[catalogv1.UpdateSkuResponse], error) {
	m := req.Msg
	patch := model.SkuPatch{Code: m.SkuCode, Barcode: m.Barcode, CompareAt: m.CompareAtPriceVnd, WeightGrams: m.WeightGrams, Active: m.IsActive, SortOrder: m.SortOrder}
	return act(ctx, s, func(p *catalogv1.AdminProduct) *catalogv1.UpdateSkuResponse {
		return &catalogv1.UpdateSkuResponse{Product: p}
	},
		func(a uuid.UUID) (model.AdminProduct, error) {
			return s.uc.UpdateSku(ctx, a, m.GetProductId(), m.GetSkuId(), m.GetVersion(), patch)
		})
}

// SetSkuPrice implements CatalogAdminService.SetSkuPrice.
func (s *AdminServer) SetSkuPrice(ctx context.Context, req *connect.Request[catalogv1.SetSkuPriceRequest]) (*connect.Response[catalogv1.SetSkuPriceResponse], error) {
	m := req.Msg
	p := model.PriceChange{Price: m.GetPriceVnd(), CompareAt: m.GetCompareAtPriceVnd(), Confirm: m.GetConfirmLargeChange()}
	return act(ctx, s, func(p *catalogv1.AdminProduct) *catalogv1.SetSkuPriceResponse {
		return &catalogv1.SetSkuPriceResponse{Product: p}
	},
		func(a uuid.UUID) (model.AdminProduct, error) {
			prod, err := s.uc.SetSkuPrice(ctx, a, m.GetProductId(), m.GetSkuId(), m.GetVersion(), p)
			if err == nil && prod.PendingID != "" {
				telemetry.Count(ctx, "staff_change_total", "action", "price_request") // the StaffRoleChanged alert
			}
			return prod, err
		})
}

// ListPriceApprovals implements CatalogAdminService.ListPriceApprovals.
func (s *AdminServer) ListPriceApprovals(ctx context.Context, _ *connect.Request[catalogv1.ListPriceApprovalsRequest]) (*connect.Response[catalogv1.ListPriceApprovalsResponse], error) {
	if _, err := actor(ctx); err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	ps, err := s.uc.PendingPrices(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	out := make([]*catalogv1.PriceApproval, len(ps))
	for i, p := range ps {
		out[i] = &catalogv1.PriceApproval{Id: p.ID, ProductId: p.ProductID, SkuId: p.SkuID, PriceVnd: p.Price, CompareAtPriceVnd: p.CompareAt,
			RequestedBy: p.RequestedBy, RequestedAt: timestamppb.New(p.RequestedAt), ExpiresAt: timestamppb.New(p.ExpiresAt)}
	}
	return connect.NewResponse(&catalogv1.ListPriceApprovalsResponse{Approvals: out}), nil
}

// ApprovePriceChange implements CatalogAdminService.ApprovePriceChange.
func (s *AdminServer) ApprovePriceChange(ctx context.Context, req *connect.Request[catalogv1.ApprovePriceChangeRequest]) (*connect.Response[catalogv1.ApprovePriceChangeResponse], error) {
	return act(ctx, s, func(p *catalogv1.AdminProduct) *catalogv1.ApprovePriceChangeResponse {
		return &catalogv1.ApprovePriceChangeResponse{Product: p}
	},
		func(a uuid.UUID) (model.AdminProduct, error) { return s.uc.ApprovePrice(ctx, a, req.Msg.GetId()) })
}

// RejectPriceChange implements CatalogAdminService.RejectPriceChange.
func (s *AdminServer) RejectPriceChange(ctx context.Context, req *connect.Request[catalogv1.RejectPriceChangeRequest]) (*connect.Response[catalogv1.RejectPriceChangeResponse], error) {
	a, err := actor(ctx)
	if err == nil {
		err = s.uc.RejectPrice(ctx, a, req.Msg.GetId())
	}
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&catalogv1.RejectPriceChangeResponse{}), nil
}

// CreatePriceSchedule implements CatalogAdminService.CreatePriceSchedule.
func (s *AdminServer) CreatePriceSchedule(ctx context.Context, req *connect.Request[catalogv1.CreatePriceScheduleRequest]) (*connect.Response[catalogv1.CreatePriceScheduleResponse], error) {
	m := req.Msg
	if m.GetStartsAt() == nil || m.GetEndsAt() == nil {
		return nil, toConnect(ctx, s.log, model.ErrInvalidArgument)
	}
	c := model.Campaign{Price: m.GetPriceVnd(), Start: m.GetStartsAt().AsTime(), End: m.GetEndsAt().AsTime()}
	return act(ctx, s, func(p *catalogv1.AdminProduct) *catalogv1.CreatePriceScheduleResponse {
		return &catalogv1.CreatePriceScheduleResponse{Product: p}
	},
		func(a uuid.UUID) (model.AdminProduct, error) {
			return s.uc.CreatePriceSchedule(ctx, a, m.GetProductId(), m.GetSkuId(), m.GetVersion(), c)
		})
}

// EndPriceSchedule implements CatalogAdminService.EndPriceSchedule.
func (s *AdminServer) EndPriceSchedule(ctx context.Context, req *connect.Request[catalogv1.EndPriceScheduleRequest]) (*connect.Response[catalogv1.EndPriceScheduleResponse], error) {
	m := req.Msg
	return act(ctx, s, func(p *catalogv1.AdminProduct) *catalogv1.EndPriceScheduleResponse {
		return &catalogv1.EndPriceScheduleResponse{Product: p}
	},
		func(a uuid.UUID) (model.AdminProduct, error) {
			return s.uc.EndPriceSchedule(ctx, a, m.GetProductId(), m.GetSkuId(), m.GetScheduleId(), m.GetVersion())
		})
}

// CreateBundle implements CatalogAdminService.CreateBundle.
func (s *AdminServer) CreateBundle(ctx context.Context, req *connect.Request[catalogv1.CreateBundleRequest]) (*connect.Response[catalogv1.CreateBundleResponse], error) {
	m := req.Msg
	b := model.NewBundle{Code: m.GetSkuCode(), Price: m.GetPriceVnd(), CompareAt: m.GetCompareAtPriceVnd(), WeightGrams: m.GetWeightGrams()}
	for _, c := range m.GetComponents() {
		b.Components = append(b.Components, model.BundleComponent{SkuID: c.GetSkuId(), Qty: c.GetQty()})
	}
	return act(ctx, s, func(p *catalogv1.AdminProduct) *catalogv1.CreateBundleResponse {
		return &catalogv1.CreateBundleResponse{Product: p}
	},
		func(a uuid.UUID) (model.AdminProduct, error) {
			return s.uc.CreateBundle(ctx, a, m.GetProductId(), m.GetVersion(), b)
		})
}

// stock runs one stock call as the verified account and maps its outcome.
func stock[Resp any](ctx context.Context, s *AdminServer, wrap func([]*catalogv1.SkuStock) *Resp, do func(uuid.UUID) ([]model.SkuStock, error)) (*connect.Response[Resp], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	out, err := do(a)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	skus := make([]*catalogv1.SkuStock, len(out))
	for i, k := range out {
		skus[i] = &catalogv1.SkuStock{SkuId: k.SkuID, OnHand: k.OnHand, Reserved: k.Reserved}
		for _, l := range k.Lots {
			skus[i].Lots = append(skus[i].Lots, &catalogv1.StockLot{Id: l.ID, LotCode: l.Code, ExpiresOn: l.ExpiresOn, OnHand: l.OnHand, ReceivedAt: timestamppb.New(l.ReceivedAt)})
		}
	}
	return connect.NewResponse(wrap(skus)), nil
}

// GetProductStock implements CatalogAdminService.GetProductStock.
func (s *AdminServer) GetProductStock(ctx context.Context, req *connect.Request[catalogv1.GetProductStockRequest]) (*connect.Response[catalogv1.GetProductStockResponse], error) {
	return stock(ctx, s, func(k []*catalogv1.SkuStock) *catalogv1.GetProductStockResponse {
		return &catalogv1.GetProductStockResponse{Skus: k}
	},
		func(uuid.UUID) ([]model.SkuStock, error) { return s.uc.GetProductStock(ctx, req.Msg.GetProductId()) })
}

// ReceiveStock implements CatalogAdminService.ReceiveStock.
func (s *AdminServer) ReceiveStock(ctx context.Context, req *connect.Request[catalogv1.ReceiveStockRequest]) (*connect.Response[catalogv1.ReceiveStockResponse], error) {
	m := req.Msg
	lines := make([]model.ReceiptLine, len(m.GetLines()))
	for i, l := range m.GetLines() {
		lines[i] = model.ReceiptLine{SkuID: l.GetSkuId(), LotCode: l.GetLotCode(), ExpiresOn: l.GetExpiresOn(), Qty: l.GetQty()}
	}
	return stock(ctx, s, func(k []*catalogv1.SkuStock) *catalogv1.ReceiveStockResponse {
		return &catalogv1.ReceiveStockResponse{Skus: k}
	},
		func(a uuid.UUID) ([]model.SkuStock, error) {
			return s.uc.ReceiveStock(ctx, a, m.GetReceiptId(), m.GetNote(), lines)
		})
}

// AdjustStock implements CatalogAdminService.AdjustStock.
func (s *AdminServer) AdjustStock(ctx context.Context, req *connect.Request[catalogv1.AdjustStockRequest]) (*connect.Response[catalogv1.AdjustStockResponse], error) {
	m := req.Msg
	lines := make([]model.StockCount, len(m.GetLines()))
	for i, l := range m.GetLines() {
		lines[i] = model.StockCount{LotID: l.GetLotId(), Counted: l.GetCountedQty(), Expected: l.GetExpectedOnHand()}
	}
	return stock(ctx, s, func(k []*catalogv1.SkuStock) *catalogv1.AdjustStockResponse {
		return &catalogv1.AdjustStockResponse{Skus: k}
	},
		func(a uuid.UUID) ([]model.SkuStock, error) {
			return s.uc.AdjustStock(ctx, a, m.GetAdjustmentId(), m.GetNote(), lines)
		})
}

func byLocale[V any](in map[string]V) map[model.Locale]V {
	out := make(map[model.Locale]V, len(in))
	for l, v := range in {
		out[model.Locale(l)] = v
	}
	return out
}

func translationsOf(in map[string]*catalogv1.TranslationInput) map[model.Locale]model.TranslationInput {
	out := make(map[model.Locale]model.TranslationInput, len(in))
	for l, t := range in {
		out[model.Locale(l)] = model.TranslationInput{Name: t.Name, Slug: t.Slug, Description: t.Description}
	}
	return out
}

func fieldsOf(f *catalogv1.ProductFields) (model.ProductFields, error) {
	if f == nil {
		return model.ProductFields{}, nil
	}
	out := model.ProductFields{BrandID: f.BrandId, CategoryID: f.CategoryId, Audience: f.Audience, AgeMin: f.AgeMinMonths, AgeMax: f.AgeMaxMonths,
		IsVietnamese: f.IsVietnamese, IsOrganic: f.IsOrganic, IsBpaFree: f.IsBpaFree, PromotionRestricted: f.PromotionRestricted}
	if f.Attributes != nil {
		b, err := json.Marshal(f.Attributes.AsMap())
		if err != nil {
			return out, errors.Join(model.ErrInvalidArgument, err)
		}
		out.Attributes = b
	}
	return out, nil
}

func toAdminProduct(p model.AdminProduct) *catalogv1.AdminProduct {
	attrs := map[string]any{}
	_ = json.Unmarshal(p.Attributes, &attrs) // jsonb holds an object: Postgres validated it
	st, _ := structpb.NewStruct(attrs)       // fails only for values JSON cannot hold
	out := &catalogv1.AdminProduct{
		Id: p.ID, Version: p.Version, Status: string(p.Status), BrandId: p.BrandID, CategoryId: p.CategoryID, Audience: p.Audience,
		AgeMinMonths: p.AgeMin, AgeMaxMonths: p.AgeMax, IsVietnamese: p.IsVietnamese, IsOrganic: p.IsOrganic, IsBpaFree: p.IsBpaFree,
		PromotionRestricted: p.Restricted, Attributes: st, ListingPriceVnd: p.ListingPrice, PendingId: p.PendingID, Translations: map[string]*catalogv1.AdminTranslation{},
	}
	for l, t := range p.Translations {
		out.Translations[string(l)] = &catalogv1.AdminTranslation{Name: t.Name, Slug: t.Slug, Description: t.Description}
	}
	for _, o := range p.Options {
		ao := &catalogv1.AdminOption{Id: o.ID, Position: o.Position, Names: plain(o.Names)}
		for _, v := range o.Values {
			ao.Values = append(ao.Values, &catalogv1.AdminValue{Id: v.ID, Position: v.Position, Labels: plain(v.Labels)})
		}
		out.Options = append(out.Options, ao)
	}
	for _, s := range p.Skus {
		var comps []*catalogv1.BundleComponent
		for _, c := range s.Components {
			comps = append(comps, &catalogv1.BundleComponent{SkuId: c.SkuID, Qty: c.Qty})
		}
		out.Skus = append(out.Skus, &catalogv1.AdminSku{Components: comps, Id: s.ID, SkuCode: s.Code, Barcode: s.Barcode, PriceVnd: s.Price, CompareAtPriceVnd: s.CompareAt,
			WeightGrams: s.WeightGrams, IsBundle: s.IsBundle, IsActive: s.Active, SortOrder: s.SortOrder, ValueIds: s.ValueIDs, VariantLabels: plain(s.Labels)})
	}
	for _, c := range p.Schedules {
		out.Schedules = append(out.Schedules, &catalogv1.AdminSchedule{Id: c.ID, SkuId: c.SkuID, PriceVnd: c.Price, StartsAt: timestamppb.New(c.Start), EndsAt: timestamppb.New(c.End), Source: c.Source})
	}
	for _, h := range p.SlugHistory {
		out.SlugHistory = append(out.SlugHistory, &catalogv1.AdminSlug{Locale: string(h.Locale), Slug: h.Slug})
	}
	return out
}

// plain is a locale-keyed text as the proto's string-keyed map.
func plain(in map[model.Locale]string) map[string]string {
	out := make(map[string]string, len(in))
	for l, v := range in {
		out[string(l)] = v
	}
	return out
}
