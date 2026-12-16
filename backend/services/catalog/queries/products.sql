-- Status is returned rather than filtered where a single row is asked for: whether a
-- draft/archived product is visible is a business rule decided in the service layer.
--
-- Translations: the fallback locale (en) is required, the requested one optional
-- (docs/database-design.html §2.3). Each read joins the fallback row and left-joins the
-- requested one; the translation columns are NOT NULL, so COALESCE takes the whole
-- requested row when it exists and the whole fallback row otherwise — never a mix.

-- name: GetProduct :one
SELECT p.id,
       COALESCE(req.locale, fb.locale)::text           AS locale,
       COALESCE(req.name, fb.name)::text               AS name,
       COALESCE(req.slug, fb.slug)::text               AS slug,
       COALESCE(req.description, fb.description)::text AS description,
       p.status, p.listing_price, p.promotion_restricted, p.brand_id, p.category_id,
       b.name AS brand_name, b.slug AS brand_slug, p.age_min_months, p.age_max_months,
       p.is_vietnamese, p.is_organic, p.is_bpa_free
FROM products p
JOIN brands b ON b.id = p.brand_id
JOIN product_translations fb ON fb.product_id = p.id AND fb.locale = sqlc.arg(fallback_locale)
LEFT JOIN product_translations req ON req.product_id = p.id AND req.locale = sqlc.arg(locale)
WHERE p.id = sqlc.arg(id);

-- name: GetProductsByIDs :many
SELECT p.id,
       COALESCE(req.locale, fb.locale)::text           AS locale,
       COALESCE(req.name, fb.name)::text               AS name,
       COALESCE(req.slug, fb.slug)::text               AS slug,
       COALESCE(req.description, fb.description)::text AS description,
       p.status, p.listing_price, p.promotion_restricted, p.brand_id, p.category_id,
       b.name AS brand_name, b.slug AS brand_slug, p.age_min_months, p.age_max_months,
       p.is_vietnamese, p.is_organic, p.is_bpa_free
FROM products p
JOIN brands b ON b.id = p.brand_id
JOIN product_translations fb ON fb.product_id = p.id AND fb.locale = sqlc.arg(fallback_locale)
LEFT JOIN product_translations req ON req.product_id = p.id AND req.locale = sqlc.arg(locale)
WHERE p.id = ANY(sqlc.arg(ids)::uuid[]);

-- Slugs are unique per locale only, and a link may carry a slug from any locale (the language
-- switcher keeps the path, so /en/product/<vi slug> must find the product), current or renamed,
-- so a match is ranked: an ACTIVE product before a hidden one (a retired product
-- must not mask a live one that owns the slug in the other locale), the requested locale
-- before the en fallback (an en slug is what a vi reader is given when the product has no vi
-- translation) before any other locale, then a current slug before a renamed one. Hidden products still resolve, as
-- in GetProduct: the service turns them into NOT_FOUND. Callers compare the product's slug
-- with the requested one to know whether to redirect (301).
-- name: ResolveProductSlug :one
SELECT m.product_id FROM (
  SELECT t.product_id, t.locale, false AS renamed FROM product_translations t
  WHERE t.slug = sqlc.arg(slug)
  UNION ALL
  SELECT h.product_id, h.locale, true FROM product_slug_history h
  WHERE h.old_slug = sqlc.arg(slug)
) m
JOIN products p ON p.id = m.product_id
ORDER BY p.status <> 'ACTIVE', m.locale <> sqlc.arg(locale)::text, m.locale <> sqlc.arg(fallback_locale)::text, m.renamed
LIMIT 1;

-- name: GetProductSlugs :many
SELECT product_id, locale, slug FROM product_translations
WHERE product_id = ANY(sqlc.arg(product_ids)::uuid[])
ORDER BY product_id, locale;

-- name: ListProductSkus :many
-- A SKU label is optional in every locale: requested, else fallback, else empty.
SELECT s.product_id, s.id, s.sku_code, COALESCE(req.variant_label, fb.variant_label, '')::text AS variant_label, s.is_active
FROM skus s
LEFT JOIN sku_translations req ON req.sku_id = s.id AND req.locale = sqlc.arg(locale)
LEFT JOIN sku_translations fb  ON fb.sku_id  = s.id AND fb.locale  = sqlc.arg(fallback_locale)
WHERE s.product_id = ANY(sqlc.arg(product_ids)::uuid[])
ORDER BY s.product_id, s.sort_order, s.sku_code;

-- Listing, three static queries (one per sort) so each gets its own plan; the filters are
-- `narg IS NULL OR ...` and catalog's pool runs plan_cache_mode=force_custom_plan, because a generic
-- plan of these seq-scans 50k products (7-8 ms) where the custom one uses the right index (B2.10b).
-- Keyset pagination: page 1000 costs the same as page 1. ACTIVE is filtered here because the
-- partial indexes and the page boundaries depend on it.

-- Price ascending, served by products_active_price_idx (or products_category_price_idx for a leaf).
-- name: ListActiveProducts :many
SELECT p.id,
       COALESCE(req.locale, fb.locale)::text           AS locale,
       COALESCE(req.name, fb.name)::text               AS name,
       COALESCE(req.slug, fb.slug)::text               AS slug,
       COALESCE(req.description, fb.description)::text AS description,
       'ACTIVE'::text AS status, p.listing_price, p.promotion_restricted, p.brand_id, p.category_id,
       b.name AS brand_name, b.slug AS brand_slug, p.age_min_months, p.age_max_months,
       p.is_vietnamese, p.is_organic, p.is_bpa_free
FROM products p
JOIN brands b ON b.id = p.brand_id
JOIN product_translations fb ON fb.product_id = p.id AND fb.locale = sqlc.arg(fallback_locale)
LEFT JOIN product_translations req ON req.product_id = p.id AND req.locale = sqlc.arg(locale)
WHERE p.status = 'ACTIVE'
  -- leaf_category_id: a category without sub-categories (equality, products_category_price_idx);
  -- category_id: any category (its descendants too, GIN). The service sets one of them.
  AND (sqlc.narg(leaf_category_id)::uuid IS NULL OR p.category_id = sqlc.narg(leaf_category_id)::uuid)
  AND (sqlc.narg(category_id)::uuid IS NULL OR p.category_path @> ARRAY[sqlc.narg(category_id)::uuid])
  AND (sqlc.narg(min_price)::bigint IS NULL OR p.listing_price >= sqlc.narg(min_price)::bigint)
  AND (sqlc.narg(max_price)::bigint IS NULL OR p.listing_price <= sqlc.narg(max_price)::bigint)
  -- Age window [from, to) overlaps the stored [age_min, age_max); an age filter means BABY, so
  -- mother/pregnancy products (stored as 0..32767) do not match everything.
  AND (sqlc.narg(age_from)::int IS NULL
       OR (p.audience = 'BABY' AND p.age_min_months < sqlc.narg(age_to)::int AND p.age_max_months > sqlc.narg(age_from)::int))
  AND (sqlc.narg(audience)::text IS NULL OR p.audience = sqlc.narg(audience)::text)
  AND (sqlc.narg(after_price)::bigint IS NULL
       OR (p.listing_price, p.id) > (sqlc.narg(after_price)::bigint, sqlc.narg(after_id)::uuid))
ORDER BY p.listing_price, p.id
LIMIT sqlc.arg(row_limit);

-- Price descending: the same indexes scanned backwards.
-- name: ListActiveProductsPriceDesc :many
SELECT p.id,
       COALESCE(req.locale, fb.locale)::text           AS locale,
       COALESCE(req.name, fb.name)::text               AS name,
       COALESCE(req.slug, fb.slug)::text               AS slug,
       COALESCE(req.description, fb.description)::text AS description,
       'ACTIVE'::text AS status, p.listing_price, p.promotion_restricted, p.brand_id, p.category_id,
       b.name AS brand_name, b.slug AS brand_slug, p.age_min_months, p.age_max_months,
       p.is_vietnamese, p.is_organic, p.is_bpa_free
FROM products p
JOIN brands b ON b.id = p.brand_id
JOIN product_translations fb ON fb.product_id = p.id AND fb.locale = sqlc.arg(fallback_locale)
LEFT JOIN product_translations req ON req.product_id = p.id AND req.locale = sqlc.arg(locale)
WHERE p.status = 'ACTIVE'
  -- leaf_category_id: a category without sub-categories (equality, products_category_price_idx);
  -- category_id: any category (its descendants too, GIN). The service sets one of them.
  AND (sqlc.narg(leaf_category_id)::uuid IS NULL OR p.category_id = sqlc.narg(leaf_category_id)::uuid)
  AND (sqlc.narg(category_id)::uuid IS NULL OR p.category_path @> ARRAY[sqlc.narg(category_id)::uuid])
  AND (sqlc.narg(min_price)::bigint IS NULL OR p.listing_price >= sqlc.narg(min_price)::bigint)
  AND (sqlc.narg(max_price)::bigint IS NULL OR p.listing_price <= sqlc.narg(max_price)::bigint)
  -- Age window [from, to) overlaps the stored [age_min, age_max); an age filter means BABY, so
  -- mother/pregnancy products (stored as 0..32767) do not match everything.
  AND (sqlc.narg(age_from)::int IS NULL
       OR (p.audience = 'BABY' AND p.age_min_months < sqlc.narg(age_to)::int AND p.age_max_months > sqlc.narg(age_from)::int))
  AND (sqlc.narg(audience)::text IS NULL OR p.audience = sqlc.narg(audience)::text)
  AND (sqlc.narg(after_price)::bigint IS NULL
       OR (p.listing_price, p.id) < (sqlc.narg(after_price)::bigint, sqlc.narg(after_id)::uuid))
ORDER BY p.listing_price DESC, p.id DESC
LIMIT sqlc.arg(row_limit);

-- Bestsellers (30-day sold_count, product_stats). INNER JOIN: a product without a stats row yet
-- (the job runs every minute) is absent from this sort. A parent category filters through
-- products.category_path (a subquery on ps.category_id measured 7 ms against 0.36 ms); a leaf uses
-- ps.category_id = $leaf (product_stats_category_bestseller_idx).
-- shortcut: the cursor is not a row comparison because the indexes are (sold_count DESC, product_id ASC),
-- so a deep page skips the rows before it (measured 2.6 ms at 43k skipped); a migration to
-- (sold_count DESC, product_id DESC) indexes lets it be one (measured 0.2 ms), do it when pages get deep.
-- name: ListActiveProductsBestseller :many
SELECT p.id,
       COALESCE(req.locale, fb.locale)::text           AS locale,
       COALESCE(req.name, fb.name)::text               AS name,
       COALESCE(req.slug, fb.slug)::text               AS slug,
       COALESCE(req.description, fb.description)::text AS description,
       'ACTIVE'::text AS status, p.listing_price, p.promotion_restricted, p.brand_id, p.category_id,
       b.name AS brand_name, b.slug AS brand_slug, p.age_min_months, p.age_max_months,
       p.is_vietnamese, p.is_organic, p.is_bpa_free, ps.sold_count
FROM product_stats ps
JOIN products p ON p.id = ps.product_id
JOIN brands b ON b.id = p.brand_id
JOIN product_translations fb ON fb.product_id = p.id AND fb.locale = sqlc.arg(fallback_locale)
LEFT JOIN product_translations req ON req.product_id = p.id AND req.locale = sqlc.arg(locale)
WHERE p.status = 'ACTIVE'
  AND (sqlc.narg(leaf_category_id)::uuid IS NULL OR ps.category_id = sqlc.narg(leaf_category_id)::uuid)
  AND (sqlc.narg(category_id)::uuid IS NULL OR p.category_path @> ARRAY[sqlc.narg(category_id)::uuid])
  AND (sqlc.narg(min_price)::bigint IS NULL OR p.listing_price >= sqlc.narg(min_price)::bigint)
  AND (sqlc.narg(max_price)::bigint IS NULL OR p.listing_price <= sqlc.narg(max_price)::bigint)
  AND (sqlc.narg(age_from)::int IS NULL
       OR (p.audience = 'BABY' AND p.age_min_months < sqlc.narg(age_to)::int AND p.age_max_months > sqlc.narg(age_from)::int))
  AND (sqlc.narg(audience)::text IS NULL OR p.audience = sqlc.narg(audience)::text)
  AND (sqlc.narg(after_sold)::int IS NULL
       OR ps.sold_count < sqlc.narg(after_sold)::int
       OR (ps.sold_count = sqlc.narg(after_sold)::int AND ps.product_id > sqlc.narg(after_id)::uuid))
ORDER BY ps.sold_count DESC, ps.product_id
LIMIT sqlc.arg(row_limit);

-- Products per price bucket for the same filters EXCEPT the price one, so a shopper sees what a
-- different range would give. Buckets: < b1, [b1, b2), [b2, b3), >= b3 (bounds come from the service).
-- name: CountProductsByPriceBucket :one
SELECT COUNT(*) FILTER (WHERE p.listing_price < sqlc.arg(b1)::bigint)::bigint AS bucket0,
       COUNT(*) FILTER (WHERE p.listing_price >= sqlc.arg(b1)::bigint AND p.listing_price < sqlc.arg(b2)::bigint)::bigint AS bucket1,
       COUNT(*) FILTER (WHERE p.listing_price >= sqlc.arg(b2)::bigint AND p.listing_price < sqlc.arg(b3)::bigint)::bigint AS bucket2,
       COUNT(*) FILTER (WHERE p.listing_price >= sqlc.arg(b3)::bigint)::bigint AS bucket3
FROM products p
WHERE p.status = 'ACTIVE'
  AND (sqlc.narg(leaf_category_id)::uuid IS NULL OR p.category_id = sqlc.narg(leaf_category_id)::uuid)
  AND (sqlc.narg(category_id)::uuid IS NULL OR p.category_path @> ARRAY[sqlc.narg(category_id)::uuid])
  AND (sqlc.narg(age_from)::int IS NULL
       OR (p.audience = 'BABY' AND p.age_min_months < sqlc.narg(age_to)::int AND p.age_max_months > sqlc.narg(age_from)::int))
  AND (sqlc.narg(audience)::text IS NULL OR p.audience = sqlc.narg(audience)::text);

-- Ratings of ACTIVE products only; product_stats is refreshed by a job (B2.10), so this is as
-- fresh as that job. No rows: both 0.
-- name: SumRatings :one
SELECT COALESCE(SUM(s.rating_sum), 0)::bigint AS rating_sum, COALESCE(SUM(s.rating_count), 0)::bigint AS rating_count
FROM product_stats s
JOIN products p ON p.id = s.product_id
WHERE p.status = 'ACTIVE';

-- Accent-insensitive, typo-tolerant name search (B2.5). The query is normalised exactly like the
-- generated column (lower(f_unaccent(..))), and `<%` (word similarity, default threshold 0.6) is
-- what the GIN trigram index serves: a short query still matches a long name, which plain `%`
-- (whole-string similarity, 0.3) would not. Names are searched in the requested locale and in
-- en (every product has an en one); a product matched in both keeps its best distance. Ranking
-- is distance, then similarity, then id, so ties come back in a stable order.
-- name: SearchActiveProducts :many
SELECT p.id,
       COALESCE(req.locale, fb.locale)::text           AS locale,
       COALESCE(req.name, fb.name)::text               AS name,
       COALESCE(req.slug, fb.slug)::text               AS slug,
       COALESCE(req.description, fb.description)::text AS description,
       'ACTIVE'::text AS status, p.listing_price, p.promotion_restricted, p.brand_id, p.category_id,
       b.name AS brand_name, b.slug AS brand_slug, p.age_min_months, p.age_max_months,
       p.is_vietnamese, p.is_organic, p.is_bpa_free
FROM (
  SELECT pt.product_id,
         MIN(lower(f_unaccent(sqlc.arg(query)::text)) <<-> pt.search_name) AS dist,
         MAX(similarity(lower(f_unaccent(sqlc.arg(query)::text)), pt.search_name)) AS sim
  FROM product_translations pt
  WHERE pt.locale IN (sqlc.arg(locale)::text, sqlc.arg(fallback_locale)::text)
    AND lower(f_unaccent(sqlc.arg(query)::text)) <% pt.search_name
  GROUP BY pt.product_id
) m
JOIN products p ON p.id = m.product_id AND p.status = 'ACTIVE'
JOIN brands b ON b.id = p.brand_id
JOIN product_translations fb ON fb.product_id = p.id AND fb.locale = sqlc.arg(fallback_locale)
LEFT JOIN product_translations req ON req.product_id = p.id AND req.locale = sqlc.arg(locale)
ORDER BY m.dist, m.sim DESC, p.id
LIMIT sqlc.arg(row_limit);

-- name: ProductImages :many
SELECT product_id, storage_key FROM product_images
WHERE product_id = ANY(sqlc.arg(product_ids)::uuid[])
ORDER BY product_id, sort_order, id;
