package graph

import (
	"context"
	"sync"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vikstrous/dataloadgen"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
)

// maxBatch is catalog's limit on the ids of one batch call.
const maxBatch = 100

// batchWait is how long a loader gathers keys before calling: gqlgen resolves the rows of
// a list concurrently, so their loads arrive within microseconds of each other. A var only for tests.
var batchWait = 2 * time.Millisecond

// key is what a loader caches by: the same id read in another locale is another value.
type key struct {
	id     string
	locale model.Locale
}

// loaders batch the per-row reads of one operation into one catalog call per kind (B3.3).
// They live for one operation only: caching across requests is catalog's job (Redis).
type loaders struct {
	product  *dataloadgen.Loader[key, *model.Product]
	category *dataloadgen.Loader[key, *model.Category]
	price    *dataloadgen.Loader[key, *model.SkuPrice]      // by SKU id (locale unused); nil for one catalog does not know
	rating   *dataloadgen.Loader[key, *model.RatingSummary] // by product id (locale unused); nil for a product never rated
	images   *dataloadgen.Loader[key, []string]             // storage keys by product id (locale unused); nil for a product with none

	// Viewer.cart, read once per operation.
	cartOnce sync.Once
	cart     *model.Cart
	cartErr  error
}

type loadersKey struct{}

// Loaders gives every operation its own loaders; register it with handler.AroundOperations.
func Loaders(c Catalog) graphql.OperationMiddleware {
	return func(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
		opts := []dataloadgen.Option{dataloadgen.WithBatchCapacity(maxBatch), dataloadgen.WithWait(batchWait)}
		return next(context.WithValue(ctx, loadersKey{}, &loaders{
			product:  dataloadgen.NewMappedLoader(batch(c.ProductsByIDs), opts...),
			category: dataloadgen.NewMappedLoader(batch(c.CategoriesByIDs), opts...),
			rating: dataloadgen.NewMappedLoader(batch(func(ctx context.Context, ids []string, _ model.Locale) (map[string]*model.RatingSummary, error) {
				return c.ProductRatings(ctx, ids)
			}), opts...),
			images: dataloadgen.NewMappedLoader(batch(func(ctx context.Context, ids []string, _ model.Locale) (map[string][]string, error) {
				return c.ProductImages(ctx, ids)
			}), opts...),
			price: dataloadgen.NewMappedLoader(batch(func(ctx context.Context, ids []string, _ model.Locale) (map[string]*model.SkuPrice, error) {
				return c.PricesBySkuIDs(ctx, ids)
			}), opts...),
		}))
	}
}

func loadersFrom(ctx context.Context) *loaders {
	return ctx.Value(loadersKey{}).(*loaders) //nolint:forcetypeassert // set by Loaders for every operation
}

// batch turns a by-ids read into a loader's fetch: one call per locale among the keys (almost
// always one), and a nil value for an id catalog left out, which resolvers treat as gone.
// ctx is the first caller's; every caller is a field of the same operation, so it ends with
// theirs (gqlgen never cancels a field's context on its own).
func batch[V any](get func(context.Context, []string, model.Locale) (map[string]V, error)) func(context.Context, []key) (map[key]V, error) {
	return func(ctx context.Context, keys []key) (map[key]V, error) {
		ids := map[model.Locale][]string{}
		for _, k := range keys {
			ids[k.locale] = append(ids[k.locale], k.id)
		}
		out := make(map[key]V, len(keys))
		for l, group := range ids {
			got, err := get(ctx, group, l)
			if err != nil {
				return nil, err
			}
			for _, id := range group {
				out[key{id, l}] = got[id]
			}
		}
		return out, nil
	}
}
