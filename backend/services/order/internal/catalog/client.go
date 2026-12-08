// Package catalog is order's client of the catalog service: the prices and names to put on an
// order, and the stock holds. Every call has a deadline; catalog is told it so it stops its own work too.
// shortcut: no circuit breaker or bulkhead (the gateway has both in front of order and bounds its
// calls); add them here, as in gateway/internal/catalog, if order gets callers of its own.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

// Client calls the catalog service.
type Client struct {
	rpc     catalogv1connect.CatalogServiceClient
	timeout time.Duration
}

// New returns a client of the catalog service at baseURL; timeout bounds each method. opts are
// connect client options, e.g. the service-token interceptor.
func New(httpClient *http.Client, baseURL string, timeout time.Duration, opts ...connect.ClientOption) *Client {
	opts = append([]connect.ClientOption{connect.WithGRPC()}, opts...)
	return &Client{rpc: catalogv1connect.NewCatalogServiceClient(httpClient, baseURL, opts...), timeout: timeout}
}

var locales = map[string]catalogv1.Locale{"vi": catalogv1.Locale_LOCALE_VI, "en": catalogv1.Locale_LOCALE_EN}

// Quote returns, for each SKU that can be sold now, the price to charge and the names an order keeps
// (in the locale; en when the product has no translation). A SKU that is unknown or inactive is left out.
// Any failure is model.ErrUnavailable.
func (c *Client) Quote(ctx context.Context, skuIDs []string, locale string) (map[string]model.Quote, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	prices, err := c.rpc.GetPrices(ctx, connect.NewRequest(&catalogv1.GetPricesRequest{SkuIds: skuIDs}))
	if err != nil {
		return nil, fmt.Errorf("%w: catalog prices: %w", model.ErrUnavailable, err)
	}
	var productIDs []string
	for _, p := range prices.Msg.GetPrices() {
		productIDs = append(productIDs, p.GetProductId())
	}
	products, err := c.rpc.GetProducts(ctx, connect.NewRequest(&catalogv1.GetProductsRequest{Ids: productIDs, Locale: locales[locale]}))
	if err != nil {
		return nil, fmt.Errorf("%w: catalog products: %w", model.ErrUnavailable, err)
	}
	skus := map[string]*catalogv1.Sku{}
	names := map[string]string{}
	for _, p := range products.Msg.GetProducts() {
		names[p.GetId()] = p.GetName()
		for _, s := range p.GetSkus() {
			skus[s.GetId()] = s
		}
	}
	quotes := make(map[string]model.Quote, len(skuIDs))
	for _, p := range prices.Msg.GetPrices() {
		name, sku := names[p.GetProductId()], skus[p.GetSkuId()]
		if !p.GetIsActive() || name == "" || sku == nil {
			continue
		}
		q := model.Quote{Price: p.GetPriceVnd(), ProductID: p.GetProductId(), Name: name, Variant: sku.GetVariantLabel(), Code: sku.GetSkuCode(),
			Restricted: p.GetPromotionRestricted(), Regular: p.GetRegularPriceVnd()}
		if p.GetSource() == catalogv1.PriceSource_PRICE_SOURCE_FLASH_SALE {
			q.FlashSaleID = p.GetSourceRef()
		}
		quotes[p.GetSkuId()] = q
	}
	return quotes, nil
}

// Reserve holds the lines' stock for the order for 20 minutes (catalog: all or nothing, and the same
// order again holds nothing twice). Too little stock is model.ErrOutOfStock.
func (c *Client) Reserve(ctx context.Context, orderID string, lines []model.Line) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	stock := make([]*catalogv1.StockLine, len(lines))
	for i, l := range lines {
		stock[i] = &catalogv1.StockLine{SkuId: l.SkuID, Qty: l.Qty}
	}
	_, err := c.rpc.Reserve(ctx, connect.NewRequest(&catalogv1.ReserveRequest{OrderId: orderID, Lines: stock}))
	if c := connect.CodeOf(err); c == connect.CodeFailedPrecondition || c == connect.CodeInvalidArgument { // too little stock, or a SKU no longer for sale
		return model.ErrOutOfStock
	}
	return unavailable("reserve", err)
}

// Restricted says, of the SKUs that exist (any status), whether each is promotion_restricted; an unknown SKU is
// left out. Unlike Quote it does not mind whether the SKU can be sold now: a rule may be made for a product not yet on sale.
func (c *Client) Restricted(ctx context.Context, skuIDs []string) (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	prices, err := c.rpc.GetPrices(ctx, connect.NewRequest(&catalogv1.GetPricesRequest{SkuIds: skuIDs}))
	if err != nil {
		return nil, fmt.Errorf("%w: catalog prices: %w", model.ErrUnavailable, err)
	}
	out := map[string]bool{}
	for _, p := range prices.Msg.GetPrices() {
		out[p.GetSkuId()] = p.GetPromotionRestricted()
	}
	return out, nil
}

// Release frees what Reserve held for the order; for an order with nothing held it does nothing.
func (c *Client) Release(ctx context.Context, orderID string) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	_, err := c.rpc.Release(ctx, connect.NewRequest(&catalogv1.ReleaseRequest{OrderId: orderID}))
	return unavailable("release", err)
}

// Commit sells the stock held for the order, which is paid or to be collected. model.ErrHoldExpired: the
// hold is gone (released, or past its 20 minutes): Reserve it again, then Commit. model.ErrOutOfStock:
// only expired lots remain.
func (c *Client) Commit(ctx context.Context, orderID string) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	_, err := c.rpc.Commit(ctx, connect.NewRequest(&catalogv1.CommitRequest{OrderId: orderID}))
	switch connect.CodeOf(err) {
	case connect.CodeAborted, connect.CodeNotFound:
		return model.ErrHoldExpired
	case connect.CodeFailedPrecondition:
		return model.ErrOutOfStock
	}
	return unavailable("commit", err)
}

func unavailable(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: catalog %s: %w", model.ErrUnavailable, what, err)
}

// ScheduleFlashSale has catalog show the sale prices over [start, end). A refusal is the model.Reason catalog names
// in its Error-Reason header; anything else is model.ErrUnavailable and the call can be sent again.
func (c *Client) ScheduleFlashSale(ctx context.Context, id string, items []model.FlashItem, start, end time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req := &catalogv1.ScheduleFlashSaleRequest{FlashSaleId: id, StartsAt: timestamppb.New(start), EndsAt: timestamppb.New(end)}
	for _, it := range items {
		req.Items = append(req.Items, &catalogv1.FlashSalePrice{SkuId: it.SkuID, PriceVnd: it.SalePrice})
	}
	_, err := c.rpc.ScheduleFlashSale(ctx, connect.NewRequest(req))
	var ce *connect.Error
	if errors.As(err, &ce) {
		for _, r := range []*model.Reason{model.ErrRestrictedSku, model.ErrSalePriceNotLower, model.ErrSkuNotFound, model.ErrScheduleOverlap, model.ErrFlashSaleIDReused} {
			if ce.Meta().Get("Error-Reason") == r.Code {
				return r
			}
		}
		if ce.Code() == connect.CodeInvalidArgument {
			return fmt.Errorf("%w: catalog: %s", model.ErrInvalidArgument, ce.Message())
		}
	}
	return unavailable("schedule flash sale", err)
}
