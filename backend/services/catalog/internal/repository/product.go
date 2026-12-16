// Package repository implements the storage interfaces declared by package service, with
// sqlc-generated queries (sqlcdb) on pgx. It maps rows to model types and driver errors to
// model errors, so nothing above it ever sees pgx.
package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
)

// maxRowLimit bounds the LIMIT handed to Postgres; the service already caps pages at 101.
const maxRowLimit = 1000

// Products implements service.ProductRepository.
type Products struct {
	q *sqlcdb.Queries
}

// NewProducts uses db — a *pgxpool.Pool in production, a pgx.Tx inside a transaction.
func NewProducts(db sqlcdb.DBTX) *Products {
	return &Products{q: sqlcdb.New(db)}
}

// productRow is the column set every product query shares (their row types are identical).
type productRow = sqlcdb.GetProductRow

// unboundedAge is what products.age_max_months holds for "no upper limit" (database-design.html §2.3).
const unboundedAge = 32767

func toProduct(r productRow) model.Product {
	p := model.Product{
		ID: r.ID, Locale: model.Locale(r.Locale), Name: r.Name, Slug: r.Slug, Description: r.Description,
		Status: model.ProductStatus(r.Status), BrandID: r.BrandID, CategoryID: r.CategoryID,
		PromotionRestricted: r.PromotionRestricted, Brand: model.Brand{ID: r.BrandID, Name: r.BrandName, Slug: r.BrandSlug},
		AgeMin: int32(r.AgeMinMonths), IsVietnamese: r.IsVietnamese, IsOrganic: r.IsOrganic, IsBpaFree: r.IsBpaFree,
	}
	if r.AgeMaxMonths != unboundedAge {
		age := int32(r.AgeMaxMonths)
		p.AgeMax = &age
	}
	if r.ListingPrice != nil {
		p.ListingPrice = *r.ListingPrice
	}
	return p
}

// GetProduct returns the product in that locale (falling back to model.FallbackLocale),
// with every locale's slug and its SKUs, whatever its status — or model.ErrNotFound,
// also when it has no fallback translation.
func (r *Products) GetProduct(ctx context.Context, id string, locale model.Locale) (model.Product, error) {
	row, err := r.q.GetProduct(ctx, sqlcdb.GetProductParams{ID: id, Locale: string(locale), FallbackLocale: string(model.FallbackLocale)})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Product{}, model.ErrNotFound
	}
	if err != nil {
		return model.Product{}, fmt.Errorf("query product: %w", err)
	}
	ps, err := r.withDetails(ctx, []model.Product{toProduct(row)}, locale)
	if err != nil {
		return model.Product{}, err
	}
	return ps[0], nil
}

// ResolveSlug returns the id of the product a slug points to in that locale — its current
// slug, a renamed one, or the fallback locale's — or model.ErrNotFound. Any status.
func (r *Products) ResolveSlug(ctx context.Context, slug string, locale model.Locale) (string, error) {
	id, err := r.q.ResolveProductSlug(ctx, sqlcdb.ResolveProductSlugParams{Slug: slug, Locale: string(locale), FallbackLocale: string(model.FallbackLocale)})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", model.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("resolve product slug: %w", err)
	}
	return id, nil
}

// GetProducts returns the products among ids that have a fallback translation, any status,
// each in that locale or the fallback one, with every locale's slug and its SKUs.
func (r *Products) GetProducts(ctx context.Context, ids []string, locale model.Locale) ([]model.Product, error) {
	rows, err := r.q.GetProductsByIDs(ctx, sqlcdb.GetProductsByIDsParams{Ids: ids, Locale: string(locale), FallbackLocale: string(model.FallbackLocale)})
	if err != nil {
		return nil, fmt.Errorf("query products: %w", err)
	}
	out := make([]model.Product, len(rows))
	for i, row := range rows {
		out[i] = toProduct(productRow(row))
	}
	return r.withDetails(ctx, out, locale)
}

// withDetails attaches every locale's slug and the SKUs (labels in locale, else the fallback)
// to ps, in two queries whatever their number.
func (r *Products) withDetails(ctx context.Context, ps []model.Product, locale model.Locale) ([]model.Product, error) {
	if len(ps) == 0 {
		return ps, nil
	}
	ids := make([]string, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	slugRows, err := r.q.GetProductSlugs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("query product slugs: %w", err)
	}
	slugs := make(map[string][]model.LocalizedSlug, len(ps))
	for _, s := range slugRows {
		slugs[s.ProductID] = append(slugs[s.ProductID], model.LocalizedSlug{Locale: model.Locale(s.Locale), Slug: s.Slug})
	}
	skuRows, err := r.q.ListProductSkus(ctx, sqlcdb.ListProductSkusParams{ProductIds: ids, Locale: string(locale), FallbackLocale: string(model.FallbackLocale)})
	if err != nil {
		return nil, fmt.Errorf("query product SKUs: %w", err)
	}
	skus := make(map[string][]model.Sku, len(ps))
	for _, s := range skuRows {
		skus[s.ProductID] = append(skus[s.ProductID], model.Sku{ID: s.ID, Code: s.SkuCode, VariantLabel: s.VariantLabel, Active: s.IsActive})
	}
	for i := range ps {
		ps[i].Slugs, ps[i].Skus = everyLocale(slugs[ps[i].ID]), skus[ps[i].ID]
	}
	return ps, nil
}

// listFilter is the part of the listing parameters every query shares.
type listFilter struct {
	leaf, category     *string
	minPrice, maxPrice *int64
	ageFrom, ageTo     *int32
	audience           *string
}

func newListFilter(q model.ProductQuery) listFilter {
	f := listFilter{minPrice: q.Filter.MinPrice, maxPrice: q.Filter.MaxPrice, ageFrom: q.Filter.AgeFrom, ageTo: q.Filter.AgeTo}
	if q.CategoryID != "" {
		if q.CategoryIsLeaf {
			f.leaf = &q.CategoryID
		} else {
			f.category = &q.CategoryID
		}
	}
	if q.Filter.Audience != "" {
		a := string(q.Filter.Audience)
		f.audience = &a
	}
	return f
}

func mapProducts[R any](rows []R, conv func(R) productRow) []model.Product {
	out := make([]model.Product, len(rows))
	for i, row := range rows {
		out[i] = toProduct(conv(row))
	}
	return out
}

// ListActiveProducts returns up to q.Limit active products after q.After in q.Sort order.
func (r *Products) ListActiveProducts(ctx context.Context, q model.ProductQuery) ([]model.Product, error) {
	f := newListFilter(q)
	limit := int32(min(max(q.Limit, 0), maxRowLimit)) // #nosec G115 -- bounded above
	loc, fb := string(q.Locale), string(model.FallbackLocale)
	var (
		out []model.Product
		err error
	)
	switch q.Sort {
	case model.SortBestseller:
		p := sqlcdb.ListActiveProductsBestsellerParams{FallbackLocale: fb, Locale: loc, LeafCategoryID: f.leaf, CategoryID: f.category,
			MinPrice: f.minPrice, MaxPrice: f.maxPrice, AgeFrom: f.ageFrom, AgeTo: f.ageTo, Audience: f.audience, RowLimit: limit}
		if q.After != nil {
			p.AfterSold, p.AfterID = &q.After.SoldCount, &q.After.ID
		}
		var rows []sqlcdb.ListActiveProductsBestsellerRow
		if rows, err = r.q.ListActiveProductsBestseller(ctx, p); err == nil {
			out = mapProducts(rows, func(x sqlcdb.ListActiveProductsBestsellerRow) productRow {
				return productRow{ID: x.ID, Locale: x.Locale, Name: x.Name, Slug: x.Slug, Description: x.Description, Status: x.Status,
					ListingPrice: x.ListingPrice, PromotionRestricted: x.PromotionRestricted, BrandID: x.BrandID, CategoryID: x.CategoryID,
					BrandName: x.BrandName, BrandSlug: x.BrandSlug, AgeMinMonths: x.AgeMinMonths, AgeMaxMonths: x.AgeMaxMonths,
					IsVietnamese: x.IsVietnamese, IsOrganic: x.IsOrganic, IsBpaFree: x.IsBpaFree}
			})
			for i := range rows {
				out[i].SoldCount = rows[i].SoldCount
			}
		}
	default: // price, either way: the two queries differ only in direction
		p := sqlcdb.ListActiveProductsParams{FallbackLocale: fb, Locale: loc, LeafCategoryID: f.leaf, CategoryID: f.category,
			MinPrice: f.minPrice, MaxPrice: f.maxPrice, AgeFrom: f.ageFrom, AgeTo: f.ageTo, Audience: f.audience, RowLimit: limit}
		if q.After != nil {
			p.AfterPrice, p.AfterID = &q.After.ListingPrice, &q.After.ID
		}
		if q.Sort == model.SortPriceDesc {
			var rows []sqlcdb.ListActiveProductsPriceDescRow
			if rows, err = r.q.ListActiveProductsPriceDesc(ctx, sqlcdb.ListActiveProductsPriceDescParams(p)); err == nil {
				out = mapProducts(rows, func(x sqlcdb.ListActiveProductsPriceDescRow) productRow { return productRow(x) })
			}
		} else {
			var rows []sqlcdb.ListActiveProductsRow
			if rows, err = r.q.ListActiveProducts(ctx, p); err == nil {
				out = mapProducts(rows, func(x sqlcdb.ListActiveProductsRow) productRow { return productRow(x) })
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("list products: %w", err)
	}
	return out, nil
}

// PriceBucketCounts counts the active products per price bucket (< b[0], [b[0], b[1]), [b[1], b[2]),
// >= b[2]) under q's category, age and audience filters — deliberately not its price filter.
func (r *Products) PriceBucketCounts(ctx context.Context, q model.ProductQuery, b [3]int64) ([4]int64, error) {
	f := newListFilter(q)
	row, err := r.q.CountProductsByPriceBucket(ctx, sqlcdb.CountProductsByPriceBucketParams{
		LeafCategoryID: f.leaf, CategoryID: f.category, AgeFrom: f.ageFrom, AgeTo: f.ageTo, Audience: f.audience, B1: b[0], B2: b[1], B3: b[2],
	})
	if err != nil {
		return [4]int64{}, fmt.Errorf("count price buckets: %w", err)
	}
	return [4]int64{row.Bucket0, row.Bucket1, row.Bucket2, row.Bucket3}, nil
}

// SearchActiveProducts returns up to limit active products matching query, best match first.
func (r *Products) SearchActiveProducts(ctx context.Context, query string, locale model.Locale, limit int) ([]model.Product, error) {
	rows, err := r.q.SearchActiveProducts(ctx, sqlcdb.SearchActiveProductsParams{
		Query: query, Locale: string(locale), FallbackLocale: string(model.FallbackLocale), RowLimit: int32(min(max(limit, 0), maxRowLimit)), // #nosec G115 -- bounded above
	})
	if err != nil {
		return nil, fmt.Errorf("search products: %w", err)
	}
	out := make([]model.Product, len(rows))
	for i, row := range rows {
		out[i] = toProduct(productRow(row))
	}
	return out, nil
}

// RatingSummary totals the ratings of every active product.
func (r *Products) RatingSummary(ctx context.Context) (model.RatingSummary, error) {
	row, err := r.q.SumRatings(ctx)
	if err != nil {
		return model.RatingSummary{}, fmt.Errorf("sum ratings: %w", err)
	}
	return model.RatingSummary{Sum: row.RatingSum, Count: row.RatingCount}, nil
}

// everyLocale returns one slug per supported locale, sorted: a locale without a translation
// gets the fallback locale's slug, so the language switcher always has a target.
func everyLocale(found []model.LocalizedSlug) []model.LocalizedSlug {
	bySlug := make(map[model.Locale]string, len(found))
	for _, s := range found {
		bySlug[s.Locale] = s.Slug
	}
	fallback, ok := bySlug[model.FallbackLocale]
	if !ok {
		return found // unreachable through the queries above, which require the fallback row
	}
	out := make([]model.LocalizedSlug, 0, len(model.SupportedLocales()))
	for _, l := range model.SupportedLocales() {
		slug, ok := bySlug[l]
		if !ok {
			slug = fallback
		}
		out = append(out, model.LocalizedSlug{Locale: l, Slug: slug})
	}
	return out
}

// Images returns the storage keys of each product's images, first one first; a product with none is absent.
func (r *Products) Images(ctx context.Context, ids []string) (map[string][]string, error) {
	rows, err := r.q.ProductImages(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("product images: %w", err)
	}
	out := map[string][]string{}
	for _, row := range rows {
		out[row.ProductID] = append(out[row.ProductID], row.StorageKey)
	}
	return out, nil
}
