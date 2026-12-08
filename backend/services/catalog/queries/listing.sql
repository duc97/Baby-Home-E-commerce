-- Jobs behind the product list (B2.10a). Both run under a transaction-level advisory lock so
-- that N instances do not repeat the work (see repository/listing.go for the keys).

-- name: TryAdvisoryXactLock :one
SELECT pg_try_advisory_xact_lock(sqlc.arg(key)::bigint)::bool;

-- listing_price = the lowest price over a product's active SKUs, by the same rule as
-- service.GetPrices: the schedule in effect at `at` (starts_at <= at < ends_at), else the
-- regular price — and never a schedule for a promotion_restricted product. The EXCLUDE
-- constraint on sku_price_schedules allows one schedule in effect per SKU, so the plain
-- LEFT JOIN cannot multiply rows (measured, 50k products: 77 ms, LATERAL form 444 ms).
-- Every status is priced (a DRAFT has its price before it is activated). Products with no
-- active SKU produce no row and keep their value. Only changed rows are written, so a steady
-- state writes nothing; version and updated_at are not touched (nothing else maintains them yet).
-- product_ids NULL = all products (B4.7 will pass the products it just changed).
-- name: RefreshListingPrices :many
WITH priced AS (
  SELECT p.id, MIN(CASE WHEN p.promotion_restricted THEN s.price ELSE COALESCE(ps.price, s.price) END)::bigint AS price
  FROM products p
  JOIN skus s ON s.product_id = p.id AND s.is_active
  LEFT JOIN sku_price_schedules ps ON ps.sku_id = s.id AND ps.starts_at <= sqlc.arg(at) AND ps.ends_at > sqlc.arg(at)
  WHERE sqlc.narg(product_ids)::uuid[] IS NULL OR p.id = ANY(sqlc.narg(product_ids)::uuid[])
  GROUP BY p.id
)
UPDATE products p SET listing_price = priced.price
FROM priced
WHERE p.id = priced.id AND p.listing_price IS DISTINCT FROM priced.price
RETURNING p.id;

-- ACTIVE products that RefreshListingPrices cannot price (no active SKU): visible but stale.
-- name: CountUnpricedActiveProducts :one
SELECT count(*)::int FROM products p
WHERE p.status = 'ACTIVE' AND NOT EXISTS (SELECT 1 FROM skus s WHERE s.product_id = p.id AND s.is_active);

-- sold_count = units sold in the 30 days before `at`: -Σ delta of SALE and RETURN_RESTOCK
-- movements, floored at 0 (a return of an older sale can net negative). Movements are per
-- component SKU, so a combo's sales count toward its components and the combo shows 0.
-- rating_sum / rating_count = the PUBLISHED reviews (B7.5): the last one rejected brings a product back to 0, 0.
-- Every product gets a row. A row is written only when the category, a count or a rating changed, so refreshed_at is the
-- last change, not the last run.
-- The pre-filter is in the SELECT: ON CONFLICT DO UPDATE ... WHERE still locks every conflicting
-- row and writes WAL even when the WHERE is false (measured: 10k unchanged rows = 932 KB WAL).
-- name: RefreshProductStats :execrows
INSERT INTO product_stats (product_id, category_id, sold_count, rating_sum, rating_count, refreshed_at)
SELECT p.id, p.category_id, COALESCE(sold.n, 0), COALESCE(r.s, 0), COALESCE(r.c, 0), sqlc.arg(at)::timestamptz
FROM products p
LEFT JOIN (
  SELECT s.product_id, GREATEST(0, -SUM(m.delta))::int AS n
  FROM inventory_movements m
  JOIN skus s ON s.id = m.sku_id
  WHERE m.reason IN ('SALE', 'RETURN_RESTOCK') AND m.created_at >= sqlc.arg(at)::timestamptz - interval '30 days'
  GROUP BY s.product_id
) sold ON sold.product_id = p.id
LEFT JOIN (
  SELECT product_id, SUM(rating)::int AS s, COUNT(*)::int AS c FROM reviews WHERE status = 'PUBLISHED' GROUP BY product_id
) r ON r.product_id = p.id
LEFT JOIN product_stats cur ON cur.product_id = p.id
WHERE cur.product_id IS NULL OR (cur.category_id, cur.sold_count, cur.rating_sum, cur.rating_count) IS DISTINCT FROM (p.category_id, COALESCE(sold.n, 0), COALESCE(r.s, 0), COALESCE(r.c, 0))
ON CONFLICT (product_id) DO UPDATE
SET category_id = EXCLUDED.category_id, sold_count = EXCLUDED.sold_count, rating_sum = EXCLUDED.rating_sum, rating_count = EXCLUDED.rating_count, refreshed_at = EXCLUDED.refreshed_at;
