package handler

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// CatalogUseCases is what the gRPC handler needs from the service layer — declared here, by
// its consumer, so handler tests use a fake.
type CatalogUseCases interface {
	GetProduct(ctx context.Context, id string, locale model.Locale) (model.Product, error)
	GetProductBySlug(ctx context.Context, slug string, locale model.Locale) (model.Product, error)
	GetProducts(ctx context.Context, ids []string, locale model.Locale) ([]model.Product, error)
	ListProducts(ctx context.Context, r model.ListRequest) (model.ProductPage, error)
	SearchProducts(ctx context.Context, locale model.Locale, query string) ([]model.Product, error)
	GetCategories(ctx context.Context, ids []string, locale model.Locale) ([]model.Category, error)
	ListCategories(ctx context.Context, locale model.Locale) ([]model.Category, error)
	GetPrices(ctx context.Context, skuIDs []string) ([]model.SkuPrice, error)
	GetAvailability(ctx context.Context, skuIDs []string) ([]model.StockLine, error)
	GetRatingSummary(ctx context.Context) (model.RatingSummary, error)
	GetProductImages(ctx context.Context, ids []string) (map[string][]string, error)
	Reserve(ctx context.Context, orderID string, lines []model.StockLine) error
	Release(ctx context.Context, orderID string) error
	Commit(ctx context.Context, orderID string) error
	Restock(ctx context.Context, orderID string) error
	ScheduleFlashSale(ctx context.Context, id string, items []model.FlashPrice, start, end time.Time) error
	EndFlashSale(ctx context.Context, id, skuID string) error
}

// CatalogServer implements catalog.v1.CatalogService over connect-go: parse, call the
// service, map the result or the error. No business logic.
type CatalogServer struct {
	uc  CatalogUseCases
	log *slog.Logger
}

var _ catalogv1connect.CatalogServiceHandler = (*CatalogServer)(nil)

// NewCatalogServer returns the handler.
func NewCatalogServer(uc CatalogUseCases, logger *slog.Logger) *CatalogServer {
	return &CatalogServer{uc: uc, log: logger}
}

// GetProductImages implements CatalogService.GetProductImages.
func (s *CatalogServer) GetProductImages(ctx context.Context, req *connect.Request[catalogv1.GetProductImagesRequest]) (*connect.Response[catalogv1.GetProductImagesResponse], error) {
	m, err := s.uc.GetProductImages(ctx, req.Msg.GetProductIds())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	res := &catalogv1.GetProductImagesResponse{}
	for id, keys := range m {
		res.Images = append(res.Images, &catalogv1.ProductImages{ProductId: id, StorageKeys: keys})
	}
	return connect.NewResponse(res), nil
}

// GetRatingSummary implements CatalogService.GetRatingSummary.
func (s *CatalogServer) GetRatingSummary(ctx context.Context, _ *connect.Request[catalogv1.GetRatingSummaryRequest]) (*connect.Response[catalogv1.GetRatingSummaryResponse], error) {
	r, err := s.uc.GetRatingSummary(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.GetRatingSummaryResponse{RatingSum: r.Sum, RatingCount: r.Count}), nil
}

// GetProduct implements CatalogService.GetProduct.
func (s *CatalogServer) GetProduct(ctx context.Context, req *connect.Request[catalogv1.GetProductRequest]) (*connect.Response[catalogv1.GetProductResponse], error) {
	p, err := s.uc.GetProduct(ctx, req.Msg.GetId(), locale(req.Msg.GetLocale()))
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.GetProductResponse{Product: toProduct(p)}), nil
}

// GetProductBySlug implements CatalogService.GetProductBySlug.
func (s *CatalogServer) GetProductBySlug(ctx context.Context, req *connect.Request[catalogv1.GetProductBySlugRequest]) (*connect.Response[catalogv1.GetProductBySlugResponse], error) {
	p, err := s.uc.GetProductBySlug(ctx, req.Msg.GetSlug(), locale(req.Msg.GetLocale()))
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.GetProductBySlugResponse{Product: toProduct(p)}), nil
}

// GetProducts implements CatalogService.GetProducts.
func (s *CatalogServer) GetProducts(ctx context.Context, req *connect.Request[catalogv1.GetProductsRequest]) (*connect.Response[catalogv1.GetProductsResponse], error) {
	ps, err := s.uc.GetProducts(ctx, req.Msg.GetIds(), locale(req.Msg.GetLocale()))
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.GetProductsResponse{Products: toProducts(ps)}), nil
}

// ListProducts implements CatalogService.ListProducts.
func (s *CatalogServer) ListProducts(ctx context.Context, req *connect.Request[catalogv1.ListProductsRequest]) (*connect.Response[catalogv1.ListProductsResponse], error) {
	m := req.Msg
	page, err := s.uc.ListProducts(ctx, model.ListRequest{
		Locale: locale(m.GetLocale()), CategoryID: m.GetCategoryId(), PageSize: int(m.GetPageSize()), PageToken: m.GetPageToken(),
		Sort: sortOf(m.GetSort()), PriceFacets: m.GetIncludePriceFacets(),
		Filter: model.ProductFilter{MinPrice: m.MinPriceVnd, MaxPrice: m.MaxPriceVnd, AgeFrom: m.AgeFromMonths, AgeTo: m.AgeToMonths, Audience: audienceOf(m.GetAudience())},
	})
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	facets := make([]*catalogv1.PriceFacet, len(page.PriceFacets))
	for i, f := range page.PriceFacets {
		facets[i] = &catalogv1.PriceFacet{MinVnd: f.Min, MaxVnd: f.Max, Count: f.Count}
	}
	return connect.NewResponse(&catalogv1.ListProductsResponse{
		Products: toProducts(page.Products), NextPageToken: page.NextPageToken, PriceFacets: facets,
	}), nil
}

// SearchProducts implements CatalogService.SearchProducts.
func (s *CatalogServer) SearchProducts(ctx context.Context, req *connect.Request[catalogv1.SearchProductsRequest]) (*connect.Response[catalogv1.SearchProductsResponse], error) {
	ps, err := s.uc.SearchProducts(ctx, locale(req.Msg.GetLocale()), req.Msg.GetQuery())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.SearchProductsResponse{Products: toProducts(ps)}), nil
}

// GetCategories implements CatalogService.GetCategories.
func (s *CatalogServer) GetCategories(ctx context.Context, req *connect.Request[catalogv1.GetCategoriesRequest]) (*connect.Response[catalogv1.GetCategoriesResponse], error) {
	cats, err := s.uc.GetCategories(ctx, req.Msg.GetIds(), locale(req.Msg.GetLocale()))
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.GetCategoriesResponse{Categories: toCategories(cats)}), nil
}

// ListCategories implements CatalogService.ListCategories.
func (s *CatalogServer) ListCategories(ctx context.Context, req *connect.Request[catalogv1.ListCategoriesRequest]) (*connect.Response[catalogv1.ListCategoriesResponse], error) {
	cats, err := s.uc.ListCategories(ctx, locale(req.Msg.GetLocale()))
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&catalogv1.ListCategoriesResponse{Categories: toCategories(cats)}), nil
}

// GetPrices implements CatalogService.GetPrices.
func (s *CatalogServer) GetPrices(ctx context.Context, req *connect.Request[catalogv1.GetPricesRequest]) (*connect.Response[catalogv1.GetPricesResponse], error) {
	prices, err := s.uc.GetPrices(ctx, req.Msg.GetSkuIds())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	out := make([]*catalogv1.SkuPrice, len(prices))
	for i, p := range prices {
		out[i] = toSkuPrice(p)
	}
	return connect.NewResponse(&catalogv1.GetPricesResponse{Prices: out}), nil
}

// toConnect maps domain errors to gRPC codes. Unexpected errors are logged and returned as a
// bare INTERNAL: their text (hosts, SQL, driver messages) is for us, not for the caller.
// NOT_FOUND carries a fixed message: the detail says whether a product exists as a draft,
// which shoppers must not be able to tell from "does not exist" (B1.6).
func (s *CatalogServer) toConnect(ctx context.Context, err error) error {
	return toConnect(ctx, s.log, err)
}

// reasonHeader carries the machine-readable reason of an admin refusal (the gateway reads it).
const reasonHeader = "Error-Reason"

func toConnect(ctx context.Context, log *slog.Logger, err error) error {
	var reason *model.Reason
	switch {
	case errors.As(err, &reason): // the admin's refusals: a code per kind, the reason in a header
		code := connect.CodeInvalidArgument
		if errors.Is(err, model.ErrAlreadyExists) {
			code = connect.CodeAlreadyExists
		} else if errors.Is(err, model.ErrFailedPrecondition) {
			code = connect.CodeFailedPrecondition
		}
		e := connect.NewError(code, errors.New(reason.Code))
		e.Meta().Set(reasonHeader, reason.Code)
		return e
	case errors.Is(err, model.ErrUnauthenticated):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated"))
	case errors.Is(err, model.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, model.ErrBusy):
		return connect.NewError(connect.CodeResourceExhausted, errors.New("busy"))
	// Stock (order is the caller): out of stock is a business answer, an expired hold means "Reserve
	// again, then Commit", a deadlock means "send the same call again" and counts as UNAVAILABLE.
	case errors.Is(err, model.ErrOutOfStock):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("out of stock"))
	case errors.Is(err, model.ErrReservationExpired):
		return connect.NewError(connect.CodeAborted, errors.New("reservation expired"))
	case errors.Is(err, model.ErrRetryable):
		return connect.NewError(connect.CodeUnavailable, errors.New("retry"))
	case errors.Is(err, model.ErrNotFound):
		log.DebugContext(ctx, "catalog rpc: not found", "error", err)
		return connect.NewError(connect.CodeNotFound, errors.New("not found"))
	// The caller gave up (disconnect, its own deadline): not a server failure, no ERROR line.
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, errors.New("request canceled"))
	case errors.Is(err, context.DeadlineExceeded):
		log.WarnContext(ctx, "catalog rpc: deadline exceeded", "error", err)
		return connect.NewError(connect.CodeDeadlineExceeded, errors.New("deadline exceeded"))
	// The database cannot be reached: the caller's circuit breaker counts UNAVAILABLE, not INTERNAL.
	case postgres.Unreachable(err):
		log.ErrorContext(ctx, "catalog rpc: database unreachable", "error", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("unavailable"))
	default:
		log.ErrorContext(ctx, "catalog rpc failed", "error", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}
