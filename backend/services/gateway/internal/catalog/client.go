// Package catalog is the gateway's client of the catalog service: gRPC over connect-go with a
// deadline on every call, a bulkhead and a circuit breaker so a dead or slow catalog costs the
// gateway a fast error, not a pile of waiting goroutines. It maps the proto types to graph/model
// and gRPC codes to model errors, so nothing above it sees connect or the proto types.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/sony/gobreaker/v2"
	"golang.org/x/sync/semaphore"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/server"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/resilience"
)

// Client calls the catalog service.
type Client struct {
	rpc         catalogv1connect.CatalogServiceClient
	admin       catalogv1connect.CatalogAdminServiceClient // the staff writes (admin.go); give them a Client of their own
	reviews     catalogv1connect.ReviewServiceClient       // the shopper's reviews (review.go)
	reviewRead  catalogv1connect.ReviewReadServiceClient   // the storefront's reads of them
	reviewAdmin catalogv1connect.ReviewAdminServiceClient  // the moderators' side; give it a Client of its own, like admin
	live        *resilience.Live                           // the call timeout and the breaker's trip rule, read live
	slots       *semaphore.Weighted
	breaker     *gobreaker.CircuitBreaker[struct{}]
}

// Resilience bounds what a struggling catalog can cost the gateway.
type Resilience struct {
	// MaxInFlight is the bulkhead: calls beyond it fail at once instead of queueing, so a slow
	// catalog (which never trips the breaker: slow is not an error) cannot pile up goroutines.
	MaxInFlight int
	// OpenFor is how long the breaker rejects everything before probing; 5 s when zero.
	OpenFor time.Duration
	Logger  *slog.Logger // told only when the breaker changes state, never per rejected call
}

// HTTPClient returns the client for gRPC over cleartext HTTP/2 inside the cluster (server.H2CClient).
func HTTPClient() *http.Client { return server.H2CClient() }

// errIgnored marks a failure that says nothing about catalog's health.
var errIgnored = errors.New("not catalog's fault")

// New returns a client of the catalog service at baseURL. Every call is cut off after timeout,
// and catalog is told the deadline so it stops its own work too.
//
// The breaker opens once, in the last 10 s, at least 10 calls were judged and half of them failed
// (a rate, not "N in a row"; the numbers are tunable, see internal/resilience), then lets 3 probes
// through after OpenFor. Below 10 calls per 10 s nothing can pile up, so it stays closed. opts are
// connect client options, e.g. the service-token interceptor.
func New(httpClient *http.Client, baseURL string, timeout time.Duration, r Resilience, opts ...connect.ClientOption) *Client {
	if r.OpenFor == 0 {
		r.OpenFor = 5 * time.Second
	}
	opts = append([]connect.ClientOption{connect.WithGRPC()}, opts...)
	live := resilience.NewLive(timeout)
	return &Client{
		rpc:         catalogv1connect.NewCatalogServiceClient(httpClient, baseURL, opts...),
		admin:       catalogv1connect.NewCatalogAdminServiceClient(httpClient, baseURL, opts...),
		reviews:     catalogv1connect.NewReviewServiceClient(httpClient, baseURL, opts...),
		reviewRead:  catalogv1connect.NewReviewReadServiceClient(httpClient, baseURL, opts...),
		reviewAdmin: catalogv1connect.NewReviewAdminServiceClient(httpClient, baseURL, opts...),
		live:        live,
		slots:       semaphore.NewWeighted(int64(r.MaxInFlight)),
		breaker: gobreaker.NewCircuitBreaker[struct{}](gobreaker.Settings{
			Name: "catalog", MaxRequests: 3, Interval: 10 * time.Second, BucketPeriod: time.Second, Timeout: r.OpenFor,
			ReadyToTrip: live.Trip,
			IsExcluded:  func(err error) bool { return errors.Is(err, errIgnored) },
			OnStateChange: func(name string, from, to gobreaker.State) {
				r.Logger.Warn("circuit breaker changed state", "breaker", name, "from", from.String(), "to", to.String())
			},
		}),
	}
}

// call runs one RPC through the bulkhead and the breaker, under the client's timeout, and maps
// its error. A call refused by either never reaches catalog and fails with model.ErrShed.
func call[Req, Resp any](ctx context.Context, c *Client,
	rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error), req *Req, ignore ...connect.Code,
) (*Resp, error) {
	return callAs(ctx, c, rpc, req, mapError, ignore...)
}

// callAs is call with the way a failed RPC is reported chosen by the caller (the staff routes read catalog's raw codes and reasons).
func callAs[Req, Resp any](ctx context.Context, c *Client,
	rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error), req *Req, mapErr func(error) error, ignore ...connect.Code,
) (*Resp, error) {
	if !c.slots.TryAcquire(1) {
		return nil, model.ErrShed
	}
	defer c.slots.Release(1)
	var resp *connect.Response[Resp]
	var rpcErr error
	_, err := c.breaker.Execute(func() (struct{}, error) {
		callCtx, cancel := context.WithTimeout(ctx, c.live.Timeout())
		defer cancel()
		resp, rpcErr = rpc(callCtx, connect.NewRequest(req))
		return struct{}{}, verdict(ctx, rpcErr, ignore)
	})
	switch {
	case errors.Is(err, gobreaker.ErrOpenState), errors.Is(err, gobreaker.ErrTooManyRequests):
		return nil, model.ErrShed
	case rpcErr != nil && mapErr == nil:
		return nil, rpcErr
	case rpcErr != nil:
		return nil, mapErr(rpcErr)
	}
	return resp.Msg, nil
}

// verdict is what the breaker learns from an RPC's error: only catalog being unreachable,
// overloaded or too slow is a failure. NOT_FOUND and INVALID_ARGUMENT are answers (anyone can
// send a wrong slug, and that must not take the site down); INTERNAL is a bug in one query.
// A caller that left, or ran out of its own time, is ignored: catalog is not to blame.
//
// ignore lists codes that are not a failure for this particular call (see SearchProducts).
func verdict(parent context.Context, err error, ignore []connect.Code) error {
	if err == nil {
		return nil
	}
	if authn.Refused(err) { // our service token was refused: a deployment fault, so a failure whatever the code
		return err
	}
	if connect.IsWireError(err) && slices.Contains(ignore, connect.CodeOf(err)) {
		return errIgnored
	}
	switch code := connect.CodeOf(err); {
	case code == connect.CodeCanceled:
		return errIgnored
	case code == connect.CodeDeadlineExceeded:
		if parent.Err() == nil { // our own timeout fired: catalog is slow
			return err
		}
		return errIgnored
	case code == connect.CodeUnavailable, code == connect.CodeResourceExhausted, !connect.IsWireError(err):
		// !IsWireError: connect made the error up locally (a response cut off mid-body is
		// reported as INVALID_ARGUMENT or INTERNAL), so catalog did not answer it.
		return err
	}
	return nil
}

// ProductBySlug returns the product a storefront slug points to, with its slugs and SKUs.
func (c *Client) ProductBySlug(ctx context.Context, slug string, l model.Locale) (*model.Product, error) {
	m, err := call(ctx, c, c.rpc.GetProductBySlug, &catalogv1.GetProductBySlugRequest{Slug: slug, Locale: protoLocale(l)})
	if err != nil {
		return nil, err
	}
	return product(m.GetProduct(), l, true), nil
}

// ProductsByIDs returns the active products among ids (at most 100), with their slugs and
// SKUs, by id.
func (c *Client) ProductsByIDs(ctx context.Context, ids []string, l model.Locale) (map[string]*model.Product, error) {
	m, err := call(ctx, c, c.rpc.GetProducts, &catalogv1.GetProductsRequest{Ids: ids, Locale: protoLocale(l)})
	if err != nil {
		return nil, err
	}
	return byID(m.GetProducts(), func(p *catalogv1.Product) (string, *model.Product) { return p.GetId(), product(p, l, true) }), nil
}

// PricesBySkuIDs returns the price to charge now of the SKUs among ids (at most 100), by id.
func (c *Client) PricesBySkuIDs(ctx context.Context, ids []string) (map[string]*model.SkuPrice, error) {
	m, err := call(ctx, c, c.rpc.GetPrices, &catalogv1.GetPricesRequest{SkuIds: ids})
	if err != nil {
		return nil, err
	}
	return byID(m.GetPrices(), func(p *catalogv1.SkuPrice) (string, *model.SkuPrice) {
		was := p.GetCompareAtPriceVnd()
		if p.GetPriceVnd() < p.GetRegularPriceVnd() { // a schedule is on: the regular price is what was
			was = p.GetRegularPriceVnd()
		}
		return p.GetSkuId(), &model.SkuPrice{Price: p.GetPriceVnd(), CompareAt: was}
	}), nil
}

// Products returns one page of active products. Their slugs and SKUs are left nil: catalog does
// not fill them for a list. facets also asks for the price buckets.
func (c *Client) Products(ctx context.Context, l model.Locale, categoryID string, first int, after string, sort model.ProductSort, filter *model.ProductFilter, facets bool) (*model.ProductConnection, error) {
	req := &catalogv1.ListProductsRequest{
		Locale: protoLocale(l), CategoryId: categoryID, PageSize: int32(first), PageToken: after, // #nosec G115 -- the resolver bounds first to 1-100
		Sort: protoSort[sort], IncludePriceFacets: facets,
	}
	if filter != nil {
		req.MinPriceVnd, req.MaxPriceVnd = filter.MinPrice, filter.MaxPrice
		req.AgeFromMonths, req.AgeToMonths = int32Ptr(filter.AgeFromMonths), int32Ptr(filter.AgeToMonths)
		if filter.Audience != nil {
			req.Audience = protoAudience[*filter.Audience]
		}
	}
	m, err := call(ctx, c, c.rpc.ListProducts, req)
	if err != nil {
		return nil, err
	}
	page := &model.ProductConnection{
		Nodes: conv(m.GetProducts(), func(p *catalogv1.Product) *model.Product { return product(p, l, false) }),
		PriceFacets: conv(m.GetPriceFacets(), func(f *catalogv1.PriceFacet) *model.PriceFacet {
			return &model.PriceFacet{Min: f.GetMinVnd(), Max: f.MaxVnd, Count: int(f.GetCount())}
		}),
	}
	if token := m.GetNextPageToken(); token != "" {
		page.PageInfo = &model.PageInfo{HasNextPage: true, EndCursor: &token}
	} else {
		page.PageInfo = &model.PageInfo{}
	}
	return page, nil
}

// SearchProducts returns the products matching query (2-100 characters), best match first. Like
// Products, their slugs and SKUs are left nil.
func (c *Client) SearchProducts(ctx context.Context, l model.Locale, query string) ([]*model.Product, error) {
	// Catalog's own search deadline and its search concurrency limit say the search is busy, not
	// that catalog is down: they must not open the breaker the product pages share.
	m, err := call(ctx, c, c.rpc.SearchProducts, &catalogv1.SearchProductsRequest{Locale: protoLocale(l), Query: query},
		connect.CodeDeadlineExceeded, connect.CodeResourceExhausted)
	if err != nil {
		return nil, err
	}
	return conv(m.GetProducts(), func(p *catalogv1.Product) *model.Product { return product(p, l, false) }), nil
}

// Categories returns every active category, roots first.
func (c *Client) Categories(ctx context.Context, l model.Locale) ([]*model.Category, error) {
	m, err := call(ctx, c, c.rpc.ListCategories, &catalogv1.ListCategoriesRequest{Locale: protoLocale(l)})
	if err != nil {
		return nil, err
	}
	return conv(m.GetCategories(), category), nil
}

// RatingSummary is the average rating over every active product, or nil while there is none.
func (c *Client) RatingSummary(ctx context.Context) (*model.RatingSummary, error) {
	m, err := call(ctx, c, c.rpc.GetRatingSummary, &catalogv1.GetRatingSummaryRequest{})
	if err != nil {
		return nil, err
	}
	return ratingOf(m.GetRatingSum(), m.GetRatingCount()), nil
}

// ratingOf is the average, to one decimal, of count ratings that add up to sum; nil while there is none.
func ratingOf(sum, count int64) *model.RatingSummary {
	if count == 0 {
		return nil
	}
	return &model.RatingSummary{Average: math.Round(float64(sum)/float64(count)*10) / 10, Count: int(count)}
}

// CategoriesByIDs returns the active categories among ids (at most 100), by id.
func (c *Client) CategoriesByIDs(ctx context.Context, ids []string, l model.Locale) (map[string]*model.Category, error) {
	m, err := call(ctx, c, c.rpc.GetCategories, &catalogv1.GetCategoriesRequest{Ids: ids, Locale: protoLocale(l)})
	if err != nil {
		return nil, err
	}
	return byID(m.GetCategories(), func(c *catalogv1.Category) (string, *model.Category) { return c.GetId(), category(c) }), nil
}

// mapError turns a gRPC failure into a model error. Catalog's own messages for NOT_FOUND
// and INVALID_ARGUMENT are fit for clients (it hides which products exist as drafts); for
// everything else the cause is kept for the log and never shown. An error connect made up
// locally (a connection that broke mid-response) is catalog being unavailable, whatever code
// it carries: it must not read as the client's mistake.
func mapError(err error) error {
	var ce *connect.Error // nil unless err is one; CodeInvalidArgument below implies it is not
	errors.As(err, &ce)
	switch code := connect.CodeOf(err); {
	case authn.Refused(err): // before the codes: UNAUTHENTICATED/PERMISSION_DENIED here are not the shopper's
		return fmt.Errorf("%w: catalog refused the service token: %w", model.ErrUnavailable, err)
	case code == connect.CodeNotFound:
		return model.ErrNotFound
	case code == connect.CodeInvalidArgument && connect.IsWireError(err):
		return fmt.Errorf("%w: %s", model.ErrInvalidArgument, ce.Message())
	case code == connect.CodeCanceled:
		return fmt.Errorf("catalog call: %w", context.Canceled)
	case code == connect.CodeUnavailable, code == connect.CodeDeadlineExceeded, code == connect.CodeResourceExhausted, !connect.IsWireError(err):
		return fmt.Errorf("%w: catalog %s: %w", model.ErrUnavailable, code, err)
	default:
		return fmt.Errorf("catalog call: %w", err)
	}
}

// WithTunables makes the client read its call timeout and breaker trip rule from get at every call (the config service's),
// instead of the fixed ones. Call it before the client serves.
func (c *Client) WithTunables(get func() resilience.Upstream) *Client {
	c.live.Follow(get)
	return c
}
