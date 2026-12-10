// Package service is catalog's business logic. It knows nothing about HTTP, gRPC, SQL or
// Postgres: it declares the repository interfaces it needs and calls through them
// (Dependency Inversion, docs/backend-plan.md §10.1). depguard fails the build if this
// package imports net/http, connect, pgx, or catalog's repository/handler packages.
package service

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

const (
	maxBatch        = 100 // GetProducts / GetCategories / GetPrices
	defaultPageSize = 24
	maxPageSize     = 100
	maxSlugLen      = 200 // bytes; names are capped at 200 characters
	minQueryLen     = 1   // search query, in Unicode characters
	maxQueryLen     = 100
	searchLimit     = 24
	// A generic query can still take 200-400ms on 50k products when the planner seq-scans (B2.5; 17-173ms
	// with random_page_cost=1.1), so search gets its own short deadline rather than the caller's.
	searchTimeout = 300 * time.Millisecond
	// Searches in flight at once. Slow ones must not take the whole DB pool (DB_MAX_CONNS=8) from
	// product pages; the rest fail at once with ErrBusy.
	maxSearches = 3
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ProductRepository is what Catalog needs from product storage. Defined here, by its
// consumer, and implemented by package repository: the dependency points inward.
type ProductRepository interface {
	// GetProduct returns the product in that locale (or model.FallbackLocale when it has no
	// translation in it) with its slugs and SKUs, any status, or model.ErrNotFound — also
	// when it has no fallback translation.
	GetProduct(ctx context.Context, id string, locale model.Locale) (model.Product, error)
	// ResolveSlug returns the id of the product a slug points to in that locale (current,
	// renamed, or from another locale), any status, or model.ErrNotFound.
	ResolveSlug(ctx context.Context, slug string, locale model.Locale) (string, error)
	// GetProducts returns the products that have a fallback translation, each in that
	// locale or the fallback one, any status, any order.
	GetProducts(ctx context.Context, ids []string, locale model.Locale) ([]model.Product, error)
	// ListActiveProducts returns up to q.Limit active products after q.After, in q.Sort order.
	ListActiveProducts(ctx context.Context, q model.ProductQuery) ([]model.Product, error)
	// SearchActiveProducts returns up to limit active products whose name in that locale or the
	// fallback one matches query (accent-insensitive, typo-tolerant), best match first.
	SearchActiveProducts(ctx context.Context, query string, locale model.Locale, limit int) ([]model.Product, error)
	// RatingSummary totals the ratings of every active product.
	RatingSummary(ctx context.Context) (model.RatingSummary, error)
	// Images returns the storage keys of each product's images, first one first; a product with none is absent.
	Images(ctx context.Context, ids []string) (map[string][]string, error)
	// PriceBucketCounts counts active products per price bucket (< b[0], [b[0], b[1]), [b[1], b[2]),
	// >= b[2]) under q's category, age and audience filters but not its price filter.
	PriceBucketCounts(ctx context.Context, q model.ProductQuery, b [3]int64) ([4]int64, error)
}

// Repositories are Catalog's storage dependencies.
type Repositories struct {
	Products   ProductRepository
	Categories CategoryRepository
	Prices     PriceRepository
	Inventory  InventoryRepository
	Listing    ListingRepository
	Flash      FlashRepository
}

// Catalog implements catalog's use cases.
type Catalog struct {
	repos    Repositories
	now      func() time.Time
	searches chan struct{} // a slot per search in flight
}

// NewCatalog returns the use cases. now is the clock prices are computed against
// (time.Now in production; nil means time.Now).
func NewCatalog(repos Repositories, now func() time.Time) *Catalog {
	if now == nil {
		now = time.Now
	}
	return &Catalog{repos: repos, now: now, searches: make(chan struct{}, maxSearches)}
}

// GetProduct returns a product shoppers may see: draft and archived products do not exist
// for them.
func (c *Catalog) GetProduct(ctx context.Context, id string, locale model.Locale) (model.Product, error) {
	if err := checkID("product", id); err != nil {
		return model.Product{}, err
	}
	if err := checkLocale(locale); err != nil {
		return model.Product{}, err
	}
	p, err := c.repos.Products.GetProduct(ctx, id, locale)
	if err != nil {
		return model.Product{}, fmt.Errorf("get product %s (%s): %w", id, locale, err)
	}
	if p.Status != model.ProductActive {
		return model.Product{}, fmt.Errorf("product %s is %s: %w", id, p.Status, model.ErrNotFound)
	}
	return p, nil
}

// GetProductBySlug is GetProduct for a storefront URL. A renamed product's old slug still
// resolves; the caller compares Product.Slug with the slug it asked for to redirect (301).
func (c *Catalog) GetProductBySlug(ctx context.Context, slug string, locale model.Locale) (model.Product, error) {
	if err := checkLocale(locale); err != nil {
		return model.Product{}, err
	}
	// Postgres rejects NUL and invalid UTF-8 in text with an error that would surface as INTERNAL.
	if slug == "" || len(slug) > maxSlugLen || !utf8.ValidString(slug) || strings.ContainsRune(slug, 0) {
		return model.Product{}, fmt.Errorf("%w: product slug must be 1–%d bytes of UTF-8 without NUL", model.ErrInvalidArgument, maxSlugLen)
	}
	id, err := c.repos.Products.ResolveSlug(ctx, slug, locale)
	if err != nil {
		return model.Product{}, fmt.Errorf("resolve product slug %q (%s): %w", slug, locale, err)
	}
	return c.GetProduct(ctx, id, locale)
}

// GetRatingSummary totals the ratings of every active product.
func (c *Catalog) GetRatingSummary(ctx context.Context) (model.RatingSummary, error) {
	r, err := c.repos.Products.RatingSummary(ctx)
	if err != nil {
		return model.RatingSummary{}, fmt.Errorf("get rating summary: %w", err)
	}
	return r, nil
}

// GetProductImages returns the image keys per product, at most 100 products.
func (c *Catalog) GetProductImages(ctx context.Context, ids []string) (map[string][]string, error) {
	if len(ids) > maxRatingIDs || slices.ContainsFunc(ids, func(id string) bool { return !canonicalID(id) }) {
		return nil, model.ErrInvalidArgument
	}
	return c.repos.Products.Images(ctx, ids)
}

// GetProducts is the batch form of GetProduct for the gateway's DataLoader: unknown and
// inactive ids are left out, duplicates collapse.
func (c *Catalog) GetProducts(ctx context.Context, ids []string, locale model.Locale) ([]model.Product, error) {
	if err := checkLocale(locale); err != nil {
		return nil, err
	}
	ids, err := checkBatch("product", ids)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	all, err := c.repos.Products.GetProducts(ctx, ids, locale)
	if err != nil {
		return nil, fmt.Errorf("get %d products: %w", len(ids), err)
	}
	return slices.DeleteFunc(all, func(p model.Product) bool { return p.Status != model.ProductActive }), nil
}

// priceBucketBounds split the price facets into < 200k, 200k–500k, 500k–1M and >= 1M VND. Defined
// here once and returned with the counts, so clients do not hardcode them.
var priceBucketBounds = [3]int64{200_000, 500_000, 1_000_000}

// maxAgeMonths is products.age_max_months's "no upper limit" (a smallint).
const maxAgeMonths = 32767

// ListProducts returns one page of active products — cheapest first unless r.Sort says otherwise —
// optionally within a category and its descendants, filtered by r.Filter. PageSize 0 means 24.
func (c *Catalog) ListProducts(ctx context.Context, r model.ListRequest) (model.ProductPage, error) {
	pageSize, err := checkList(r)
	if err != nil {
		return model.ProductPage{}, err
	}
	after, err := decodePageToken(r.PageToken)
	if err != nil {
		return model.ProductPage{}, err
	}
	if after != nil && after.Sort != r.Sort {
		return model.ProductPage{}, fmt.Errorf("%w: page token was issued for another sort", model.ErrInvalidArgument)
	}
	q := model.ProductQuery{Locale: r.Locale, CategoryID: r.CategoryID, Filter: r.Filter, Sort: r.Sort, After: after,
		Limit: pageSize + 1} // one extra row tells whether another page exists, without a COUNT(*)
	if r.CategoryID != "" {
		hasChildren, err := c.repos.Categories.HasChildren(ctx, r.CategoryID)
		if err != nil {
			return model.ProductPage{}, fmt.Errorf("list products: %w", err)
		}
		q.CategoryIsLeaf = !hasChildren
	}
	rows, err := c.repos.Products.ListActiveProducts(ctx, q)
	if err != nil {
		return model.ProductPage{}, fmt.Errorf("list products: %w", err)
	}
	page := model.ProductPage{Products: rows}
	if len(rows) > pageSize {
		page.Products = rows[:pageSize]
		last := page.Products[pageSize-1]
		page.NextPageToken = encodePageToken(model.ProductCursor{Sort: r.Sort, ListingPrice: last.ListingPrice, SoldCount: last.SoldCount, ID: last.ID})
	}
	if r.PriceFacets {
		counts, err := c.repos.Products.PriceBucketCounts(ctx, q, priceBucketBounds)
		if err != nil {
			return model.ProductPage{}, fmt.Errorf("list products: %w", err)
		}
		page.PriceFacets = priceFacets(counts)
	}
	return page, nil
}

func priceFacets(counts [4]int64) []model.PriceFacet {
	out := make([]model.PriceFacet, len(counts))
	for i, n := range counts {
		out[i].Count = n
		if i > 0 {
			out[i].Min = priceBucketBounds[i-1]
		}
		if i < len(priceBucketBounds) {
			out[i].Max = &priceBucketBounds[i]
		}
	}
	return out
}

// checkList validates a ListProducts request and returns its page size.
func checkList(r model.ListRequest) (int, error) {
	if err := checkLocale(r.Locale); err != nil {
		return 0, err
	}
	if r.CategoryID != "" {
		if err := checkID("category", r.CategoryID); err != nil {
			return 0, err
		}
	}
	if r.PageSize < 0 || r.PageSize > maxPageSize {
		return 0, fmt.Errorf("%w: page size %d (want 0–%d)", model.ErrInvalidArgument, r.PageSize, maxPageSize)
	}
	if !slices.Contains([]model.ProductSort{model.SortPriceAsc, model.SortPriceDesc, model.SortBestseller}, r.Sort) {
		return 0, fmt.Errorf("%w: unknown sort %q", model.ErrInvalidArgument, r.Sort)
	}
	f := r.Filter
	if !slices.Contains([]model.Audience{"", model.AudienceBaby, model.AudienceMother, model.AudiencePregnancy}, f.Audience) {
		return 0, fmt.Errorf("%w: unknown audience %q", model.ErrInvalidArgument, f.Audience)
	}
	if (f.MinPrice != nil && *f.MinPrice < 0) || (f.MaxPrice != nil && *f.MaxPrice < 0) ||
		(f.MinPrice != nil && f.MaxPrice != nil && *f.MinPrice > *f.MaxPrice) {
		return 0, fmt.Errorf("%w: price range must be 0 <= min <= max", model.ErrInvalidArgument)
	}
	if (f.AgeFrom == nil) != (f.AgeTo == nil) ||
		(f.AgeFrom != nil && (*f.AgeFrom < 0 || *f.AgeFrom >= *f.AgeTo || *f.AgeTo > maxAgeMonths)) {
		return 0, fmt.Errorf("%w: age window needs both from and to, 0 <= from < to <= %d", model.ErrInvalidArgument, maxAgeMonths)
	}
	if r.PageSize == 0 {
		return defaultPageSize, nil
	}
	return r.PageSize, nil
}

// SearchProducts finds active products by name for a shopper's query: trimmed, 2–100 characters.
// shortcut: top 24 only, no paging; add a cursor when data shows shoppers page past 24.
func (c *Catalog) SearchProducts(ctx context.Context, locale model.Locale, query string) ([]model.Product, error) {
	if err := checkLocale(locale); err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	// Postgres rejects NUL in text with an error that would surface as INTERNAL (protobuf already refuses invalid UTF-8).
	if n := utf8.RuneCountInString(query); n < minQueryLen || n > maxQueryLen || strings.ContainsRune(query, 0) {
		return nil, fmt.Errorf("%w: search query must be %d–%d characters without NUL", model.ErrInvalidArgument, minQueryLen, maxQueryLen)
	}
	select {
	case c.searches <- struct{}{}:
		defer func() { <-c.searches }()
	default:
		return nil, fmt.Errorf("%w: %d searches already running", model.ErrBusy, maxSearches)
	}
	ctx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	ps, err := c.repos.Products.SearchActiveProducts(ctx, query, locale, searchLimit)
	if err != nil {
		return nil, fmt.Errorf("search products: %w", err)
	}
	return ps, nil
}

func checkLocale(l model.Locale) error {
	if !l.Valid() {
		return fmt.Errorf("%w: locale %q (want vi or en)", model.ErrInvalidArgument, l)
	}
	return nil
}

func checkID(kind, id string) error {
	if !uuidPattern.MatchString(id) {
		return fmt.Errorf("%w: %s id %q is not a UUID", model.ErrInvalidArgument, kind, id)
	}
	return nil
}

// checkBatch validates a batch of ids and returns it without duplicates.
func checkBatch(kind string, ids []string) ([]string, error) {
	if len(ids) > maxBatch {
		return nil, fmt.Errorf("%w: %d %s ids (max %d)", model.ErrInvalidArgument, len(ids), kind, maxBatch)
	}
	for _, id := range ids {
		if err := checkID(kind, id); err != nil {
			return nil, err
		}
	}
	unique := slices.Clone(ids)
	slices.Sort(unique)
	return slices.Compact(unique), nil
}
