// Package content is the gateway's client of the content service: gRPC over connect-go with a deadline on every call, a
// bulkhead and a circuit breaker, like internal/catalog, so a dead or slow content costs the gateway a fast error and
// nothing else: the product pages do not share its breaker. It maps the proto types to graph/model.
package content

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/sony/gobreaker/v2"
	"golang.org/x/sync/semaphore"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	contentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1/contentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/resilience"
)

// Client calls the content service.
type Client struct {
	rpc     contentv1connect.ContentServiceClient
	admin   contentv1connect.ContentAdminServiceClient // the editors' writes (admin.go); give them a Client of their own
	live    *resilience.Live                           // the call timeout and the breaker's trip rule, read live
	slots   *semaphore.Weighted
	breaker *gobreaker.CircuitBreaker[struct{}]
}

// Resilience bounds what a struggling content service can cost the gateway.
type Resilience struct {
	MaxInFlight int           // the bulkhead: calls beyond it fail at once
	OpenFor     time.Duration // how long the breaker rejects before probing; 5 s when zero
	Logger      *slog.Logger  // told only when the breaker changes state
}

// errIgnored marks a failure that says nothing about content's health.
var errIgnored = errors.New("not content's fault")

// New returns a client of the content service at baseURL; httpClient speaks cleartext HTTP/2 (catalog.HTTPClient). The
// breaker opens as catalog's does: once, in the last 10 s, at least 10 calls were judged and half failed.
func New(httpClient *http.Client, baseURL string, timeout time.Duration, r Resilience, opts ...connect.ClientOption) *Client {
	if r.OpenFor == 0 {
		r.OpenFor = 5 * time.Second
	}
	live := resilience.NewLive(timeout)
	return &Client{
		rpc:   contentv1connect.NewContentServiceClient(httpClient, baseURL, append([]connect.ClientOption{connect.WithGRPC()}, opts...)...),
		admin: contentv1connect.NewContentAdminServiceClient(httpClient, baseURL, append([]connect.ClientOption{connect.WithGRPC()}, opts...)...),
		live:  live,
		slots: semaphore.NewWeighted(int64(r.MaxInFlight)),
		breaker: gobreaker.NewCircuitBreaker[struct{}](gobreaker.Settings{
			Name: "content", MaxRequests: 3, Interval: 10 * time.Second, BucketPeriod: time.Second, Timeout: r.OpenFor,
			ReadyToTrip: live.Trip,
			IsExcluded:  func(err error) bool { return errors.Is(err, errIgnored) },
			OnStateChange: func(name string, from, to gobreaker.State) {
				r.Logger.Warn("circuit breaker changed state", "breaker", name, "from", from.String(), "to", to.String())
			},
		}),
	}
}

// call runs one RPC through the bulkhead and the breaker, under the client's timeout, and maps its error. A call
// refused by either never reaches content and fails with model.ErrShed.
func call[Req, Resp any](ctx context.Context, c *Client,
	rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error), req *Req,
) (*Resp, error) {
	return callAs(ctx, c, rpc, req, mapError)
}

// callAs is call with the way a failed RPC is reported chosen by the caller (the staff routes read content's raw codes and reasons).
func callAs[Req, Resp any](ctx context.Context, c *Client,
	rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error), req *Req, mapErr func(error) error,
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
		return struct{}{}, verdict(ctx, rpcErr)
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

// verdict is what the breaker learns from an RPC's error: only content being unreachable, overloaded or too slow is a
// failure. NOT_FOUND and INVALID_ARGUMENT are answers (anyone can send a wrong slug); a caller that left, or ran out of
// its own time, is not content's fault.
func verdict(parent context.Context, err error) error {
	if err == nil {
		return nil
	}
	if authn.Refused(err) { // our service token was refused: a deployment fault, a failure whatever the code
		return err
	}
	switch code := connect.CodeOf(err); {
	case code == connect.CodeCanceled:
		return errIgnored
	case code == connect.CodeDeadlineExceeded:
		if parent.Err() == nil { // our own timeout fired: content is slow
			return err
		}
		return errIgnored
	case code == connect.CodeUnavailable, !connect.IsWireError(err): // connect made the error up locally: content did not answer
		return err
	}
	return nil
}

// mapError turns a gRPC failure into a model error. Anything but the caller's mistakes is unavailable to the shopper and
// kept for the log.
func mapError(err error) error {
	switch code := connect.CodeOf(err); {
	case authn.Refused(err): // before the codes: UNAUTHENTICATED/PERMISSION_DENIED here are not the shopper's
		return fmt.Errorf("%w: content refused the service token: %w", model.ErrUnavailable, err)
	case code == connect.CodeNotFound && connect.IsWireError(err):
		return model.ErrNotFound
	case code == connect.CodeInvalidArgument && connect.IsWireError(err):
		return model.ErrInvalidArgument
	case code == connect.CodeCanceled:
		return fmt.Errorf("content call: %w", context.Canceled)
	default:
		return fmt.Errorf("%w: content %s: %w", model.ErrUnavailable, code, err)
	}
}

// ArticleBySlug returns the published article a storefront slug points to, or model.ErrNotFound.
func (c *Client) ArticleBySlug(ctx context.Context, slug string, l model.Locale) (*model.Article, error) {
	m, err := call(ctx, c, c.rpc.GetArticleBySlug, &contentv1.GetArticleBySlugRequest{Slug: slug, Locale: protoLocale(l)})
	if err != nil {
		return nil, err
	}
	return article(m.GetArticle()), nil
}

// Articles returns a page of the newest published articles; first is 1-50.
func (c *Client) Articles(ctx context.Context, l model.Locale, first int, after string) (*model.ArticleConnection, error) {
	m, err := call(ctx, c, c.rpc.ListArticles, &contentv1.ListArticlesRequest{Locale: protoLocale(l), PageSize: int32(first), PageToken: after}) // #nosec G115 -- the resolver checked 1-50
	if err != nil {
		return nil, err
	}
	out := &model.ArticleConnection{Nodes: make([]*model.Article, len(m.GetArticles())), PageInfo: &model.PageInfo{}}
	for i, a := range m.GetArticles() {
		out.Nodes[i] = article(a)
	}
	if t := m.GetNextPageToken(); t != "" {
		out.PageInfo.HasNextPage, out.PageInfo.EndCursor = true, &t
	}
	return out, nil
}

func protoLocale(l model.Locale) contentv1.Locale {
	if l == model.LocaleVi {
		return contentv1.Locale_LOCALE_VI
	}
	return contentv1.Locale_LOCALE_EN
}

func modelLocale(l contentv1.Locale) model.Locale {
	if l == contentv1.Locale_LOCALE_EN {
		return model.LocaleEn
	}
	return model.LocaleVi
}

var blockTypes = map[contentv1.BlockType]model.ArticleBlockType{
	contentv1.BlockType_BLOCK_TYPE_HEADING: model.ArticleBlockTypeHeading, contentv1.BlockType_BLOCK_TYPE_TEXT: model.ArticleBlockTypeText,
	contentv1.BlockType_BLOCK_TYPE_QUOTE: model.ArticleBlockTypeQuote, contentv1.BlockType_BLOCK_TYPE_LIST: model.ArticleBlockTypeList,
}

func article(a *contentv1.Article) *model.Article {
	out := &model.Article{ID: a.GetId(), Slug: a.GetSlug(), Locale: modelLocale(a.GetLocale()), Title: a.GetTitle(), Excerpt: a.GetExcerpt(),
		Slugs: []*model.LocalizedSlug{}, Blocks: []*model.ArticleBlock{}, Author: &model.ArticleAuthor{Name: a.GetAuthor().GetName(), Role: a.GetAuthor().GetRole()},
		PublishedAt: a.GetPublishedAt().AsTime().UTC().Format(time.RFC3339), ReadMinutes: int(a.GetReadMinutes())}
	if t := a.GetTag(); t != nil {
		out.Tag = &model.ArticleTag{Slug: t.GetSlug(), Name: t.GetName()}
	}
	for _, s := range a.GetSlugs() {
		out.Slugs = append(out.Slugs, &model.LocalizedSlug{Locale: modelLocale(s.GetLocale()), Slug: s.GetSlug()})
	}
	for _, b := range a.GetBlocks() {
		mb := &model.ArticleBlock{Type: blockTypes[b.GetType()]}
		if b.GetType() == contentv1.BlockType_BLOCK_TYPE_LIST {
			mb.Items = []*model.ArticleListItem{}
			for _, it := range b.GetItems() {
				mb.Items = append(mb.Items, &model.ArticleListItem{Title: it.GetTitle(), Text: it.GetText()})
			}
		} else {
			text := b.GetText()
			mb.Text = &text
		}
		out.Blocks = append(out.Blocks, mb)
	}
	return out
}

// WithTunables makes the client read its call timeout and breaker trip rule from get at every call (the config service's),
// instead of the fixed ones. Call it before the client serves.
func (c *Client) WithTunables(get func() resilience.Upstream) *Client {
	c.live.Follow(get)
	return c
}
