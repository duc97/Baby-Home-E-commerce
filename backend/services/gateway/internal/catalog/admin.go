package catalog

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

// The staff writes (B4.7a) go through a Client of their own, made for them: its bulkhead and breaker
// are not the shoppers'. Failures are catalog's raw connect errors, so the staff routes can read its
// codes and reasons; a call the bulkhead or the breaker refused is model.ErrShed.

// ForwardStaffToken is the client option that adds the admin's X-Staff-Token (user.WithStaffToken) to the
// staff calls (product admin and review moderation) and to nothing else.
func ForwardStaffToken() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if tok := user.StaffToken(ctx); tok != "" && (strings.HasPrefix(req.Spec().Procedure, "/"+catalogv1connect.CatalogAdminServiceName+"/") || strings.HasPrefix(req.Spec().Procedure, "/"+catalogv1connect.ReviewAdminServiceName+"/")) {
				req.Header().Set(authn.StaffTokenHeader, tok)
			}
			return next(ctx, req)
		}
	})
}

// ListPendingReviews returns a page of the reviews waiting for a decision.
func (c *Client) ListPendingReviews(ctx context.Context, r *catalogv1.ListPendingReviewsRequest) (*catalogv1.ListPendingReviewsResponse, error) {
	return callAs(ctx, c, c.reviewAdmin.ListPendingReviews, r, nil)
}

// SetReviewStatus publishes or rejects a review.
func (c *Client) SetReviewStatus(ctx context.Context, r *catalogv1.SetReviewStatusRequest) (*catalogv1.SetReviewStatusResponse, error) {
	return callAs(ctx, c, c.reviewAdmin.SetReviewStatus, r, nil)
}

// GetAdminProduct returns a product in any status, as the admin sees it.
func (c *Client) GetAdminProduct(ctx context.Context, r *catalogv1.GetAdminProductRequest) (*catalogv1.AdminProduct, error) {
	m, err := callAs(ctx, c, c.admin.GetAdminProduct, r, nil)
	return m.GetProduct(), err
}

// ListAdminProducts returns one page of the product list.
func (c *Client) ListAdminProducts(ctx context.Context, r *catalogv1.ListAdminProductsRequest) (*catalogv1.ListAdminProductsResponse, error) {
	return callAs(ctx, c, c.admin.ListAdminProducts, r, nil)
}

// ListAdminSkus returns the SKUs a search finds.
func (c *Client) ListAdminSkus(ctx context.Context, r *catalogv1.ListAdminSkusRequest) (*catalogv1.ListAdminSkusResponse, error) {
	return callAs(ctx, c, c.admin.ListAdminSkus, r, nil)
}

// ListAdminTaxonomy returns every brand and category.
func (c *Client) ListAdminTaxonomy(ctx context.Context, r *catalogv1.ListAdminTaxonomyRequest) (*catalogv1.ListAdminTaxonomyResponse, error) {
	return callAs(ctx, c, c.admin.ListAdminTaxonomy, r, nil)
}

// CreateProduct creates a DRAFT product with its SKUs.
func (c *Client) CreateProduct(ctx context.Context, r *catalogv1.CreateProductRequest) (*catalogv1.AdminProduct, error) {
	m, err := callAs(ctx, c, c.admin.CreateProduct, r, nil)
	return m.GetProduct(), err
}

// UpdateProduct changes a product's fields and translations.
func (c *Client) UpdateProduct(ctx context.Context, r *catalogv1.UpdateProductRequest) (*catalogv1.AdminProduct, error) {
	m, err := callAs(ctx, c, c.admin.UpdateProduct, r, nil)
	return m.GetProduct(), err
}

// SetProductStatus publishes, archives or reverts a product.
func (c *Client) SetProductStatus(ctx context.Context, r *catalogv1.SetProductStatusRequest) (*catalogv1.AdminProduct, error) {
	m, err := callAs(ctx, c, c.admin.SetProductStatus, r, nil)
	return m.GetProduct(), err
}

// AddOptionValue appends a value to a variant axis.
func (c *Client) AddOptionValue(ctx context.Context, r *catalogv1.AddOptionValueRequest) (*catalogv1.AdminProduct, error) {
	m, err := callAs(ctx, c, c.admin.AddOptionValue, r, nil)
	return m.GetProduct(), err
}

// AddSku adds a SKU for one value of each axis.
func (c *Client) AddSku(ctx context.Context, r *catalogv1.AddSkuRequest) (*catalogv1.AdminProduct, error) {
	m, err := callAs(ctx, c, c.admin.AddSku, r, nil)
	return m.GetProduct(), err
}

// UpdateSku changes a SKU's code, barcode, compare-at price, weight, activity and order.
func (c *Client) UpdateSku(ctx context.Context, r *catalogv1.UpdateSkuRequest) (*catalogv1.AdminProduct, error) {
	m, err := callAs(ctx, c, c.admin.UpdateSku, r, nil)
	return m.GetProduct(), err
}

// SetSkuPrice changes a SKU's regular price.
func (c *Client) SetSkuPrice(ctx context.Context, r *catalogv1.SetSkuPriceRequest) (*catalogv1.AdminProduct, error) {
	m, err := callAs(ctx, c, c.admin.SetSkuPrice, r, nil)
	return m.GetProduct(), err
}

// ListPriceApprovals lists the price drops that wait for a second ADMIN.
func (c *Client) ListPriceApprovals(ctx context.Context, r *catalogv1.ListPriceApprovalsRequest) (*catalogv1.ListPriceApprovalsResponse, error) {
	return callAs(ctx, c, c.admin.ListPriceApprovals, r, nil)
}

// ApprovePriceChange applies a waiting price drop.
func (c *Client) ApprovePriceChange(ctx context.Context, r *catalogv1.ApprovePriceChangeRequest) (*catalogv1.ApprovePriceChangeResponse, error) {
	return callAs(ctx, c, c.admin.ApprovePriceChange, r, nil)
}

// RejectPriceChange closes a waiting price drop without applying it.
func (c *Client) RejectPriceChange(ctx context.Context, r *catalogv1.RejectPriceChangeRequest) (*catalogv1.RejectPriceChangeResponse, error) {
	return callAs(ctx, c, c.admin.RejectPriceChange, r, nil)
}

// CreatePriceSchedule adds a campaign price for a period.
func (c *Client) CreatePriceSchedule(ctx context.Context, r *catalogv1.CreatePriceScheduleRequest) (*catalogv1.AdminProduct, error) {
	m, err := callAs(ctx, c, c.admin.CreatePriceSchedule, r, nil)
	return m.GetProduct(), err
}

// EndPriceSchedule deletes a schedule that has not started or ends a running one.
func (c *Client) EndPriceSchedule(ctx context.Context, r *catalogv1.EndPriceScheduleRequest) (*catalogv1.AdminProduct, error) {
	m, err := callAs(ctx, c, c.admin.EndPriceSchedule, r, nil)
	return m.GetProduct(), err
}

// CreateBundle adds a combo SKU.
func (c *Client) CreateBundle(ctx context.Context, r *catalogv1.CreateBundleRequest) (*catalogv1.AdminProduct, error) {
	m, err := callAs(ctx, c, c.admin.CreateBundle, r, nil)
	return m.GetProduct(), err
}

// GetProductStock returns the stock of a product's SKUs, lot by lot.
func (c *Client) GetProductStock(ctx context.Context, r *catalogv1.GetProductStockRequest) (*catalogv1.GetProductStockResponse, error) {
	return callAs(ctx, c, c.admin.GetProductStock, r, nil)
}

// ReceiveStock books a goods receipt.
func (c *Client) ReceiveStock(ctx context.Context, r *catalogv1.ReceiveStockRequest) (*catalogv1.ReceiveStockResponse, error) {
	return callAs(ctx, c, c.admin.ReceiveStock, r, nil)
}

// AdjustStock books a stock count.
func (c *Client) AdjustStock(ctx context.Context, r *catalogv1.AdjustStockRequest) (*catalogv1.AdjustStockResponse, error) {
	return callAs(ctx, c, c.admin.AdjustStock, r, nil)
}
