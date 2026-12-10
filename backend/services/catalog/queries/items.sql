-- What catalog-items.v1 says about products (B8.8). The selling price is products.listing_price, which every write refreshes first and the
-- minute job keeps current as schedules start and end; stock is not here: GetAvailability says it per SKU.

-- name: ListProductItems :many
SELECT p.id::text AS id, p.status, p.category_id::text AS category_id, p.brand_id::text AS brand_id,
       p.age_min_months::int AS age_min_months, p.age_max_months::int AS age_max_months,
       COALESCE(p.listing_price, 0)::bigint AS sale_price,
       COALESCE((SELECT min(s.price) FROM skus s WHERE s.product_id = p.id AND s.is_active), 0)::bigint AS list_price,
       COALESCE((SELECT t.name FROM product_translations t WHERE t.product_id = p.id AND t.locale = 'vi'), '')::text AS name_vi,
       COALESCE((SELECT t.slug FROM product_translations t WHERE t.product_id = p.id AND t.locale = 'vi'), '')::text AS slug_vi,
       COALESCE((SELECT t.name FROM product_translations t WHERE t.product_id = p.id AND t.locale = 'en'), '')::text AS name_en,
       COALESCE((SELECT t.slug FROM product_translations t WHERE t.product_id = p.id AND t.locale = 'en'), '')::text AS slug_en,
       COALESCE((SELECT array_agg(s.id::text) FROM skus s WHERE s.product_id = p.id AND s.is_active), '{}')::text[] AS sku_ids
FROM products p
WHERE p.id = ANY(sqlc.arg(product_ids)::uuid[]);

-- Products whose own stock, or the stock of a component of one of their combos, changed since `since`.
-- name: ListProductsWithStockActivity :many
SELECT s.product_id::text AS id FROM inventory i JOIN skus s ON s.id = i.sku_id WHERE i.updated_at >= sqlc.arg(since)
UNION
SELECT b.product_id::text FROM inventory i
JOIN bundle_components bc ON bc.component_sku_id = i.sku_id
JOIN skus b ON b.id = bc.bundle_sku_id
WHERE i.updated_at >= sqlc.arg(since);

-- A page of product ids in id order, after `after` (the nil uuid for the first page).
-- name: ListProductIDsAfter :many
SELECT id::text FROM products WHERE id > sqlc.arg(after)::uuid ORDER BY id LIMIT sqlc.arg(page_size);
