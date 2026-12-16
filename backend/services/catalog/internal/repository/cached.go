package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

// Keys and TTLs: docs/database-design.html §7.2. Bump v1 when model.Product's JSON changes, so
// a new release never reads the old shape.
const (
	cacheTimeout = 50 * time.Millisecond // on top of the cache's own timeouts, as the gateway's limiter
	skipFor      = time.Second
	warnEvery    = 10 * time.Second
	// loadTimeout bounds a database read every waiting request shares when the request that
	// started it has no earlier deadline. It runs detached from that request's cancellation, so
	// that one leaving does not fail the others.
	loadTimeout = 5 * time.Second
)

// CachedProducts is cache-aside in front of the product page's two reads, GetProduct and
// ResolveSlug (B2.6); every other method goes straight to the wrapped repository. The cache
// may be down or slow: reads then go to Postgres, never fail. Concurrent misses on one key
// share a single database read (singleflight), so an expired hot key cannot stampede Postgres.
//
// Invalidate deletes a product's keys after a write commits (B2.10's listing price job and B4.7's
// admin writes). A failure only warns: the key's TTL bounds how long the old copy lives.
// shortcut: a read that started before the commit may still store the old copy after the
// delete; it lives at most the product TTL (5 min by default), or the slug TTL (1 h) for a ResolveSlug entry. The
// price shown can be that old, never the price charged: cart and order re-check it.
// shortcut: a miss (unknown slug) is not cached; add negative caching if random-slug floods
// get past the gateway's rate limit.
type CachedProducts struct {
	service.ProductRepository
	cache     *cache.Client
	logger    *slog.Logger
	group     singleflight.Group
	skipUntil atomic.Int64          // unix ns
	lastWarn  atomic.Int64          // unix ns
	tun       func() model.Tunables // the TTLs: the config service's, or the defaults
}

// NewCachedProducts puts c in front of next.
func NewCachedProducts(next service.ProductRepository, c *cache.Client, logger *slog.Logger) *CachedProducts {
	return &CachedProducts{ProductRepository: next, cache: c, logger: logger, tun: model.DefaultTunables}
}

// WithTunables makes the TTLs come from get at every read, instead of the defaults.
func (r *CachedProducts) WithTunables(get func() model.Tunables) *CachedProducts {
	r.tun = get
	return r
}

// Invalidate deletes the cached product pages of ids, in every locale. Best effort, no retry.
func (r *CachedProducts) Invalidate(ctx context.Context, ids []string) {
	if len(ids) == 0 {
		return
	}
	keys := make([]string, 0, len(ids)*len(model.SupportedLocales()))
	for _, id := range ids {
		for _, l := range model.SupportedLocales() {
			keys = append(keys, productKey(id, l))
		}
	}
	r.del(ctx, keys)
}

// InvalidateSlugs deletes the cached resolutions of slugs, in every locale: ResolveSlug accepts a
// slug of any locale, so a slug can be cached under each. Best effort, no retry.
func (r *CachedProducts) InvalidateSlugs(ctx context.Context, slugs []string) {
	keys := make([]string, 0, len(slugs)*len(model.SupportedLocales()))
	for _, s := range slugs {
		for _, l := range model.SupportedLocales() {
			keys = append(keys, slugKey(s, l))
		}
	}
	r.del(ctx, keys)
}

// del is not skipped while the cache is marked down: the writer will not see this change again.
func (r *CachedProducts) del(ctx context.Context, keys []string) {
	for chunk := range slices.Chunk(keys, 500) { // one DEL stays small even after a bulk price change
		delCtx, cancel := context.WithTimeout(ctx, cacheTimeout)
		err := r.cache.Del(delCtx, chunk...)
		cancel()
		if err != nil {
			r.down(ctx, err)
			return
		}
	}
}

func slugKey(slug string, l model.Locale) string { return "catalog:slug:v1:" + string(l) + ":" + slug }

func productKey(id string, l model.Locale) string {
	// Lowercase: the service accepts either case, and one product must not have 2^32 keys.
	return "catalog:product:v1:" + strings.ToLower(id) + ":" + string(l)
}

// GetProduct implements service.ProductRepository.
func (r *CachedProducts) GetProduct(ctx context.Context, id string, locale model.Locale) (model.Product, error) {
	return cached(ctx, r, productKey(id, locale), r.tun().ProductTTL(),
		func(ctx context.Context) (model.Product, error) {
			return r.ProductRepository.GetProduct(ctx, id, locale)
		})
}

// ResolveSlug implements service.ProductRepository.
func (r *CachedProducts) ResolveSlug(ctx context.Context, slug string, locale model.Locale) (string, error) {
	return cached(ctx, r, slugKey(slug, locale), r.tun().SlugTTL(),
		func(ctx context.Context) (string, error) { return r.ProductRepository.ResolveSlug(ctx, slug, locale) })
}

func cached[T any](ctx context.Context, r *CachedProducts, key string, ttl time.Duration, load func(context.Context) (T, error)) (T, error) {
	var v T
	cacheUp := time.Now().UnixNano() >= r.skipUntil.Load()
	if cacheUp {
		getCtx, cancel := context.WithTimeout(ctx, cacheTimeout)
		b, ok, err := r.cache.Get(getCtx, key)
		cancel()
		switch {
		case err != nil:
			cacheUp = false
			if ctx.Err() == nil { // a request that left is not a cache outage
				r.down(ctx, err)
			}
		case ok && json.Unmarshal(b, &v) == nil:
			return v, nil
		}
	}
	if err := ctx.Err(); err != nil { // nobody would get the result
		return v, err
	}
	// Detached from ctx's cancellation but not its deadline: a shared read never outlives the
	// first caller's budget, so abandoned reads cannot pile up on the DB pool.
	deadline := time.Now().Add(loadTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	ch := r.group.DoChan(key, func() (_ any, err error) {
		// singleflight re-panics in its own goroutine, out of reach of the HTTP middleware's recover.
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("product cache load panicked: %v", p)
			}
		}()
		ctx, cancel := context.WithDeadline(context.WithoutCancel(ctx), deadline)
		defer cancel()
		v, err := load(ctx)
		if err == nil && cacheUp { // a cache that just failed a read is not worth a write's timeout
			if b, merr := json.Marshal(v); merr == nil {
				setCtx, cancelSet := context.WithTimeout(ctx, cacheTimeout)
				if err := r.cache.Set(setCtx, key, b, ttl); err != nil {
					r.down(ctx, err)
				}
				cancelSet()
			}
		}
		return v, err
	})
	select {
	case <-ctx.Done():
		return v, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return v, res.Err
		}
		return res.Val.(T), nil
	}
}

// down skips the cache for skipFor, so a hung cache costs one cacheTimeout per skipFor rather
// than per request, and warns at most once per warnEvery.
func (r *CachedProducts) down(ctx context.Context, err error) {
	now := time.Now().UnixNano()
	r.skipUntil.Store(now + int64(skipFor))
	if last := r.lastWarn.Load(); now-last >= int64(warnEvery) && r.lastWarn.CompareAndSwap(last, now) {
		r.logger.WarnContext(ctx, "product cache unreachable, reading Postgres", "error", err)
	}
}
