// Package catalog is cart's client of the catalog service: price and stock of SKUs, asked
// together. Every call has a deadline; catalog is told it so it stops its own work too.
// shortcut: no circuit breaker or bulkhead (the gateway has both in front of cart and bounds its
// calls); add them here, as in gateway/internal/catalog, if cart gets callers of its own.
package catalog

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/sync/errgroup"

	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
)

// Client calls the catalog service.
type Client struct {
	rpc     catalogv1connect.CatalogServiceClient
	timeout time.Duration
}

// New returns a client of the catalog service at baseURL. opts are connect client options, e.g.
// the service-token interceptor.
func New(httpClient *http.Client, baseURL string, timeout time.Duration, opts ...connect.ClientOption) *Client {
	opts = append([]connect.ClientOption{connect.WithGRPC()}, opts...)
	return &Client{rpc: catalogv1connect.NewCatalogServiceClient(httpClient, baseURL, opts...), timeout: timeout}
}

// Quote returns what catalog says about each SKU (at most 100): its price now and how many can be
// bought. A SKU catalog does not know is left out. Any failure is model.ErrUnavailable.
func (c *Client) Quote(ctx context.Context, skuIDs []string) (map[string]model.Quote, error) {
	quotes := make(map[string]model.Quote, len(skuIDs))
	if len(skuIDs) == 0 {
		return quotes, nil
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	var prices *connect.Response[catalogv1.GetPricesResponse]
	var stock *connect.Response[catalogv1.GetAvailabilityResponse]
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		prices, err = c.rpc.GetPrices(gctx, connect.NewRequest(&catalogv1.GetPricesRequest{SkuIds: skuIDs}))
		return err
	})
	g.Go(func() (err error) {
		stock, err = c.rpc.GetAvailability(gctx, connect.NewRequest(&catalogv1.GetAvailabilityRequest{SkuIds: skuIDs}))
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("%w: catalog: %w", model.ErrUnavailable, err)
	}
	for _, p := range prices.Msg.GetPrices() {
		quotes[p.GetSkuId()] = model.Quote{Price: p.GetPriceVnd(), Buyable: p.GetIsActive(), ProductID: p.GetProductId()}
	}
	for _, a := range stock.Msg.GetAvailability() {
		if q, ok := quotes[a.GetSkuId()]; ok {
			q.Available = a.GetAvailableQty()
			quotes[a.GetSkuId()] = q
		}
	}
	return quotes, nil
}

// ProductExists reports whether catalog has an active product with this id. Any failure is model.ErrUnavailable.
func (c *Client) ProductExists(ctx context.Context, productID string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	// en always exists (the proto says so): the locale only picks the text, and the answer is the same in either.
	res, err := c.rpc.GetProducts(ctx, connect.NewRequest(&catalogv1.GetProductsRequest{Ids: []string{productID}, Locale: catalogv1.Locale_LOCALE_EN}))
	if err != nil {
		return false, fmt.Errorf("%w: catalog: %w", model.ErrUnavailable, err)
	}
	return len(res.Msg.GetProducts()) > 0, nil
}
