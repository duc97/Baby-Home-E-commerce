-- Staff writes to products, translations, variant axes and SKUs (B4.7a). Every write transaction takes
-- the slug lock when it writes a slug, then starts with BumpProductVersion, which is the product's row lock,
-- the version check and the bump in one statement (repository/admin.go).

-- name: AdvisoryXactLock :exec
SELECT pg_advisory_xact_lock(sqlc.arg(key)::bigint);

-- 0 rows: the product is gone or the version is not the one the admin read (told apart by ProductExists).
-- The columns returned are the ones the bump leaves alone: the product as it was before the change.
-- name: BumpProductVersion :one
UPDATE products SET version = version + 1, updated_at = now()
WHERE id = sqlc.arg(id) AND version = sqlc.arg(version)
RETURNING status, brand_id, category_id, audience, age_min_months, age_max_months,
  is_vietnamese, is_organic, is_bpa_free, promotion_restricted, attributes;

-- name: ProductExists :one
SELECT EXISTS (SELECT 1 FROM products WHERE id = sqlc.arg(id));

-- category_path is copied from the category in the same statement; 0 rows: no such category.
-- name: InsertProduct :execrows
INSERT INTO products (id, brand_id, category_id, category_path, audience, age_min_months, age_max_months,
  is_vietnamese, is_organic, is_bpa_free, promotion_restricted, attributes)
SELECT sqlc.arg(id), sqlc.arg(brand_id), c.id, c.path, sqlc.arg(audience), sqlc.arg(age_min_months)::int, sqlc.arg(age_max_months)::int,
  sqlc.arg(is_vietnamese), sqlc.arg(is_organic), sqlc.arg(is_bpa_free), sqlc.arg(promotion_restricted), sqlc.arg(attributes)::jsonb
FROM categories c WHERE c.id = sqlc.arg(category_id);

-- 0 rows: the new category does not exist. A new category brings its path along.
-- name: UpdateProduct :execrows
UPDATE products SET
  brand_id = COALESCE(sqlc.narg(brand_id), brand_id),
  category_id = COALESCE(sqlc.narg(category_id), category_id),
  category_path = COALESCE((SELECT c.path FROM categories c WHERE c.id = sqlc.narg(category_id)), category_path),
  audience = COALESCE(sqlc.narg(audience), audience),
  age_min_months = COALESCE(sqlc.narg(age_min_months)::int, age_min_months),
  age_max_months = COALESCE(sqlc.narg(age_max_months)::int, age_max_months),
  is_vietnamese = COALESCE(sqlc.narg(is_vietnamese), is_vietnamese),
  is_organic = COALESCE(sqlc.narg(is_organic), is_organic),
  is_bpa_free = COALESCE(sqlc.narg(is_bpa_free), is_bpa_free),
  promotion_restricted = COALESCE(sqlc.narg(promotion_restricted), promotion_restricted),
  attributes = COALESCE(sqlc.narg(attributes)::jsonb, attributes)
WHERE products.id = sqlc.arg(id) AND (sqlc.narg(category_id)::uuid IS NULL OR EXISTS (SELECT 1 FROM categories c WHERE c.id = sqlc.narg(category_id)));

-- name: SetProductStatus :exec
UPDATE products SET status = sqlc.arg(status) WHERE id = sqlc.arg(id);

-- The slug is the given one, else made from the name: unaccented, lowercase, runs of anything but
-- a-z and 0-9 become one hyphen, at most 120 characters, no hyphen at either end. Empty: the name
-- has no letters (the caller refuses).
-- name: InsertTranslation :one
INSERT INTO product_translations (product_id, locale, name, slug, description)
VALUES (sqlc.arg(product_id), sqlc.arg(locale), sqlc.arg(name),
  COALESCE(sqlc.narg(slug)::text, trim(both '-' from left(trim(both '-' from regexp_replace(lower(f_unaccent(sqlc.arg(name)::text)), '[^a-z0-9]+', '-', 'g')), 120))),
  sqlc.arg(description))
RETURNING slug;

-- name: GetTranslation :one
SELECT name, slug, description FROM product_translations WHERE product_id = sqlc.arg(product_id) AND locale = sqlc.arg(locale);

-- name: UpdateTranslation :exec
UPDATE product_translations SET
  name = COALESCE(sqlc.narg(name), name), slug = COALESCE(sqlc.narg(slug), slug), description = COALESCE(sqlc.narg(description), description)
WHERE product_id = sqlc.arg(product_id) AND locale = sqlc.arg(locale);

-- A slug is taken when another product holds it in any locale, now or in its history: the
-- storefront resolves a slug across locales (ResolveProductSlug).
-- name: SlugTakenByOther :one
SELECT (EXISTS (SELECT 1 FROM product_translations t WHERE t.slug = sqlc.arg(slug) AND t.product_id <> sqlc.arg(product_id))
    OR EXISTS (SELECT 1 FROM product_slug_history h WHERE h.old_slug = sqlc.arg(slug) AND h.product_id <> sqlc.arg(product_id)))::bool;

-- name: InsertSlugHistory :exec
INSERT INTO product_slug_history (locale, old_slug, product_id) VALUES (sqlc.arg(locale), sqlc.arg(old_slug), sqlc.arg(product_id));

-- A slug that comes back is current again, no longer history.
-- name: DeleteSlugHistory :exec
DELETE FROM product_slug_history WHERE locale = sqlc.arg(locale) AND old_slug = sqlc.arg(old_slug) AND product_id = sqlc.arg(product_id);

-- Every slug the product answers to, for dropping the cached ones.
-- name: ListProductSlugs :many
SELECT t.slug FROM product_translations t WHERE t.product_id = sqlc.arg(product_id)
UNION SELECT h.old_slug FROM product_slug_history h WHERE h.product_id = sqlc.arg(product_id);

-- name: InsertOption :exec
INSERT INTO product_options (id, product_id, position, names) VALUES (sqlc.arg(id), sqlc.arg(product_id), sqlc.arg(position)::int, sqlc.arg(names));

-- name: InsertOptionValues :exec
INSERT INTO option_values (id, option_id, position, labels)
SELECT unnest(sqlc.arg(ids)::uuid[]), unnest(sqlc.arg(option_ids)::uuid[]), unnest(sqlc.arg(positions)::int[]), unnest(sqlc.arg(labels)::jsonb[]);

-- How many values the axis has and the next position; no row: the axis is not this product's.
-- name: NextValuePosition :one
SELECT count(v.id)::int AS n, COALESCE(max(v.position) + 1, 0)::int AS next
FROM product_options o LEFT JOIN option_values v ON v.option_id = o.id
WHERE o.id = sqlc.arg(option_id) AND o.product_id = sqlc.arg(product_id) GROUP BY o.id;

-- The values asked for that belong to this product, with their axis; a missing row is a value of another product.
-- name: ListProductValues :many
SELECT v.id, v.option_id, v.labels FROM option_values v JOIN product_options o ON o.id = v.option_id
WHERE o.product_id = sqlc.arg(product_id) AND v.id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY o.position;

-- name: CountOptions :one
SELECT count(*)::int FROM product_options WHERE product_id = sqlc.arg(product_id);

-- SKUs of the product (bundles excluded) whose values are exactly `value_ids`, sorted.
-- name: CountSkusWithCombination :one
SELECT count(*)::int FROM skus s
WHERE s.product_id = sqlc.arg(product_id) AND NOT s.is_bundle
  AND COALESCE((SELECT array_agg(v.value_id ORDER BY v.value_id) FROM sku_option_values v WHERE v.sku_id = s.id), '{}') = sqlc.arg(value_ids)::uuid[];

-- name: NextSkuOrder :one
SELECT COALESCE(max(sort_order) + 1, 0)::int FROM skus WHERE product_id = sqlc.arg(product_id);

-- name: InsertSkus :exec
INSERT INTO skus (id, product_id, sku_code, barcode, price, compare_at_price, weight_grams, sort_order)
SELECT unnest(sqlc.arg(ids)::uuid[]), sqlc.arg(product_id), unnest(sqlc.arg(codes)::text[]), NULLIF(unnest(sqlc.arg(barcodes)::text[]), ''),
  unnest(sqlc.arg(prices)::bigint[]), NULLIF(unnest(sqlc.arg(compare_ats)::bigint[]), 0), unnest(sqlc.arg(weights)::int[]), unnest(sqlc.arg(sorts)::int[]);

-- name: InsertSkuLabels :exec
INSERT INTO sku_translations (sku_id, locale, variant_label)
SELECT unnest(sqlc.arg(sku_ids)::uuid[]), unnest(sqlc.arg(locales)::text[]), unnest(sqlc.arg(labels)::text[]);

-- name: InsertSkuValues :exec
INSERT INTO sku_option_values (sku_id, option_id, value_id)
SELECT unnest(sqlc.arg(sku_ids)::uuid[]), unnest(sqlc.arg(option_ids)::uuid[]), unnest(sqlc.arg(value_ids)::uuid[]);

-- name: GetSkuForUpdate :one
SELECT sku_code, barcode, price, compare_at_price, weight_grams, is_active, sort_order, is_bundle FROM skus
WHERE id = sqlc.arg(id) AND product_id = sqlc.arg(product_id) FOR NO KEY UPDATE;

-- barcode '' and compare_at_price 0 clear the column.
-- name: UpdateSku :exec
UPDATE skus SET
  sku_code = COALESCE(sqlc.narg(sku_code), sku_code),
  barcode = CASE WHEN sqlc.narg(barcode)::text IS NULL THEN barcode ELSE NULLIF(sqlc.narg(barcode)::text, '') END,
  compare_at_price = CASE WHEN sqlc.narg(compare_at_price)::bigint IS NULL THEN compare_at_price ELSE NULLIF(sqlc.narg(compare_at_price)::bigint, 0) END,
  weight_grams = COALESCE(sqlc.narg(weight_grams), weight_grams),
  is_active = COALESCE(sqlc.narg(is_active), is_active),
  sort_order = COALESCE(sqlc.narg(sort_order), sort_order),
  updated_at = now()
WHERE id = sqlc.arg(id);

-- What a DRAFT needs to go live.
-- name: ActivationState :one
SELECT EXISTS (SELECT 1 FROM product_translations t WHERE t.product_id = sqlc.arg(product_id) AND t.locale = 'en') AS has_en,
  (SELECT count(*) FROM skus s WHERE s.product_id = sqlc.arg(product_id) AND s.is_active)::int AS active_skus;

-- The admin's view of a product.
-- name: GetAdminProduct :one
SELECT id, version, status, brand_id, category_id, audience, age_min_months, age_max_months, is_vietnamese, is_organic,
  is_bpa_free, promotion_restricted, attributes, listing_price FROM products WHERE id = sqlc.arg(id);

-- name: ListAdminTranslations :many
SELECT locale, name, slug, description FROM product_translations WHERE product_id = sqlc.arg(product_id) ORDER BY locale;

-- name: ListAdminOptions :many
SELECT o.id AS option_id, o.position AS option_position, o.names, v.id AS value_id, v.position AS value_position, v.labels
FROM product_options o JOIN option_values v ON v.option_id = o.id
WHERE o.product_id = sqlc.arg(product_id) ORDER BY o.position, v.position;

-- name: ListAdminSkus :many
SELECT s.id, s.sku_code, s.barcode, s.price, s.compare_at_price, s.weight_grams, s.is_bundle, s.is_active, s.sort_order,
  COALESCE((SELECT array_agg(v.value_id::text ORDER BY o.position) FROM sku_option_values v JOIN product_options o ON o.id = v.option_id WHERE v.sku_id = s.id), '{}')::text[] AS value_ids,
  COALESCE((SELECT jsonb_object_agg(t.locale, t.variant_label) FROM sku_translations t WHERE t.sku_id = s.id), '{}')::jsonb AS labels
FROM skus s WHERE s.product_id = sqlc.arg(product_id) ORDER BY s.sort_order, s.sku_code;

-- name: ListAdminSlugHistory :many
SELECT locale, old_slug FROM product_slug_history WHERE product_id = sqlc.arg(product_id) ORDER BY locale, old_slug;

-- name: SetSkuPrice :exec
UPDATE skus SET price = sqlc.arg(price), compare_at_price = NULLIF(sqlc.arg(compare_at_price)::bigint, 0), updated_at = now() WHERE id = sqlc.arg(id);

-- name: InsertPriceHistory :exec
INSERT INTO sku_price_history (id, sku_id, old_price, new_price, changed_by) VALUES (sqlc.arg(id), sqlc.arg(sku_id), sqlc.arg(old_price), sqlc.arg(new_price), sqlc.arg(changed_by));

-- The highest regular price of the last 7 days: what "more than half off" is measured from, so repeated small drops add up.
-- name: RecentHighPrice :one
SELECT COALESCE(max(old_price), 0)::bigint FROM sku_price_history WHERE sku_id = sqlc.arg(sku_id) AND changed_at > now() - interval '7 days';

-- name: InsertCampaign :exec
INSERT INTO sku_price_schedules (id, sku_id, price, starts_at, ends_at, source)
VALUES (sqlc.arg(id), sqlc.arg(sku_id), sqlc.arg(price), sqlc.arg(starts_at), sqlc.arg(ends_at), 'CAMPAIGN');

-- name: GetScheduleForUpdate :one
SELECT ps.starts_at, ps.ends_at, ps.source, ps.price FROM sku_price_schedules ps
WHERE ps.id = sqlc.arg(id) AND ps.sku_id = sqlc.arg(sku_id) FOR UPDATE;

-- name: DeleteSchedule :exec
DELETE FROM sku_price_schedules WHERE id = sqlc.arg(id);

-- name: EndSchedule :exec
UPDATE sku_price_schedules SET ends_at = sqlc.arg(at) WHERE id = sqlc.arg(id);

-- Schedules of the product's SKUs that have not ended.
-- name: CountOpenSchedules :one
SELECT count(*)::int FROM sku_price_schedules ps JOIN skus s ON s.id = ps.sku_id
WHERE s.product_id = sqlc.arg(product_id) AND ps.ends_at > sqlc.arg(at);

-- name: ListAdminSchedules :many
SELECT ps.id, ps.sku_id, ps.price, ps.starts_at, ps.ends_at, ps.source FROM sku_price_schedules ps JOIN skus s ON s.id = ps.sku_id
WHERE s.product_id = sqlc.arg(product_id) AND ps.ends_at > sqlc.arg(at) ORDER BY ps.starts_at, ps.id;

-- name: ListAdminComponents :many
SELECT bc.bundle_sku_id, bc.component_sku_id, bc.qty FROM bundle_components bc JOIN skus s ON s.id = bc.bundle_sku_id
WHERE s.product_id = sqlc.arg(product_id) ORDER BY bc.bundle_sku_id, bc.component_sku_id;

-- Share-locks the component SKUs and their products: deactivating a SKU (GetSkuForUpdate) or flagging a product
-- (UpdateProduct) waits for the bundle's transaction, so what it checked still holds at commit.
-- name: LockComponents :many
SELECT s.id, s.is_bundle, (s.is_active AND p.status = 'ACTIVE')::bool AS sellable
FROM skus s JOIN products p ON p.id = s.product_id
WHERE s.id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY s.id FOR SHARE OF s, p;

-- A SKU never changes its product, so this is read before any lock (CreateBundle locks the products first, then the SKUs).
-- name: ProductsOfSkus :many
SELECT DISTINCT product_id FROM skus WHERE id = ANY(sqlc.arg(sku_ids)::uuid[]);

-- The products in one statement, ascending: the order ScheduleFlashSale's LockProductsOfSkus takes them in, so the two cannot
-- wait for each other. FOR NO KEY UPDATE like the version bump of every other admin write.
-- name: LockProducts :many
SELECT id FROM products WHERE id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY id FOR NO KEY UPDATE;

-- name: InsertBundleSku :exec
INSERT INTO skus (id, product_id, sku_code, price, compare_at_price, weight_grams, sort_order, is_bundle)
VALUES (sqlc.arg(id), sqlc.arg(product_id), sqlc.arg(sku_code), sqlc.arg(price), NULLIF(sqlc.arg(compare_at_price)::bigint, 0), sqlc.arg(weight_grams), sqlc.arg(sort_order), true);

-- name: InsertBundleComponents :exec
INSERT INTO bundle_components (bundle_sku_id, component_sku_id, qty)
SELECT sqlc.arg(bundle_sku_id), unnest(sqlc.arg(component_ids)::uuid[]), unnest(sqlc.arg(qtys)::int[]);

-- Combos that sell a restricted product's SKU from an unrestricted product: the promotion ban would not hold.
-- name: CountBundleRestrictionGaps :one
SELECT count(*)::int FROM bundle_components bc
JOIN skus b ON b.id = bc.bundle_sku_id JOIN products bp ON bp.id = b.product_id
JOIN skus c ON c.id = bc.component_sku_id JOIN products cp ON cp.id = c.product_id
WHERE cp.promotion_restricted AND NOT bp.promotion_restricted AND (bp.id = sqlc.arg(product_id) OR cp.id = sqlc.arg(product_id));

-- Active combos that use the SKU.
-- name: CountActiveBundlesUsing :one
SELECT count(*)::int FROM bundle_components bc JOIN skus b ON b.id = bc.bundle_sku_id WHERE bc.component_sku_id = sqlc.arg(sku_id) AND b.is_active;

-- Active combos that use any SKU of the product.
-- name: CountActiveBundlesUsingProduct :one
SELECT count(*)::int FROM bundle_components bc JOIN skus b ON b.id = bc.bundle_sku_id JOIN skus c ON c.id = bc.component_sku_id
WHERE c.product_id = sqlc.arg(product_id) AND b.is_active;

-- Components of the combo that are not on sale.
-- name: CountUnsellableComponents :one
SELECT count(*)::int FROM bundle_components bc JOIN skus c ON c.id = bc.component_sku_id JOIN products p ON p.id = c.product_id
WHERE bc.bundle_sku_id = sqlc.arg(bundle_sku_id) AND NOT (c.is_active AND p.status = 'ACTIVE');

-- Schedules of the SKU that have not ended and would charge at least `price`.
-- name: CountSchedulesAtOrAbove :one
SELECT count(*)::int FROM sku_price_schedules WHERE sku_id = sqlc.arg(sku_id) AND ends_at > sqlc.arg(at) AND price >= sqlc.arg(price);

-- Stock writes from the admin (B4.7c): a goods receipt and a count follow the order of database-design.html §2.4 — the
-- inventory rows are locked first (LockInventory), then the lots.

-- name: SkuKinds :many
SELECT id, is_bundle FROM skus WHERE id = ANY(sqlc.arg(sku_ids)::uuid[]);

-- A SKU's first stock has no inventory row yet; existing rows are left alone (and unlocked).
-- name: InsertInventoryRows :exec
INSERT INTO inventory (warehouse_id, sku_id, on_hand)
SELECT sqlc.arg(warehouse_id), unnest(sqlc.arg(sku_ids)::uuid[]), 0 ON CONFLICT DO NOTHING;

-- name: InsertLot :exec
INSERT INTO inventory_lots (id, warehouse_id, sku_id, lot_code, expires_on, on_hand)
VALUES (sqlc.arg(id), sqlc.arg(warehouse_id), sqlc.arg(sku_id), sqlc.arg(lot_code), NULLIF(sqlc.arg(expires_on)::text, '')::date, 0)
ON CONFLICT (warehouse_id, sku_id, lot_code) DO NOTHING;

-- name: LockLotByCode :one
SELECT id, COALESCE(to_char(expires_on, 'YYYY-MM-DD'), '')::text AS expires_on FROM inventory_lots
WHERE warehouse_id = sqlc.arg(warehouse_id) AND sku_id = sqlc.arg(sku_id) AND lot_code = sqlc.arg(lot_code) FOR UPDATE;

-- What a reference (receipt or count) has booked already, to tell a repeat from a reused id.
-- name: ListMovementsByRef :many
SELECT m.sku_id, m.lot_id::text AS lot_id, l.lot_code, COALESCE(to_char(l.expires_on, 'YYYY-MM-DD'), '')::text AS expires_on, m.delta FROM inventory_movements m JOIN inventory_lots l ON l.id = m.lot_id
WHERE m.reason = sqlc.arg(reason) AND m.ref_id = sqlc.arg(ref_id);

-- name: LotKeys :many
SELECT id, warehouse_id, sku_id FROM inventory_lots WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: LockLotsByID :many
SELECT id, on_hand, (expires_on IS NOT NULL AND expires_on <= (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date)::bool AS expired
FROM inventory_lots WHERE id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY id FOR UPDATE;

-- What can still be sold per SKU: unexpired lots (the same predicate as ReserveStock and Commit's FEFO), and what orders hold.
-- name: SellableStock :many
SELECT i.sku_id, (SELECT COALESCE(sum(l.on_hand), 0) FROM inventory_lots l
                  WHERE l.warehouse_id = i.warehouse_id AND l.sku_id = i.sku_id
                    AND (l.expires_on IS NULL OR l.expires_on > (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date))::int AS sellable, i.reserved
FROM inventory i WHERE i.warehouse_id = sqlc.arg(warehouse_id) AND i.sku_id = ANY(sqlc.arg(sku_ids)::uuid[]);

-- name: ProductSkuIDs :many
SELECT id FROM skus WHERE product_id = sqlc.arg(product_id) AND NOT is_bundle ORDER BY sort_order, sku_code;

-- name: ListInventoryOf :many
SELECT s.id AS sku_id, COALESCE(i.on_hand, 0)::int AS on_hand, COALESCE(i.reserved, 0)::int AS reserved
FROM skus s LEFT JOIN inventory i ON i.sku_id = s.id AND i.warehouse_id = (SELECT id FROM warehouses WHERE is_default)
WHERE s.id = ANY(sqlc.arg(sku_ids)::uuid[]);

-- name: ListLotsOf :many
SELECT l.sku_id, l.id, l.lot_code, COALESCE(to_char(l.expires_on, 'YYYY-MM-DD'), '')::text AS expires_on, l.on_hand, l.received_at
FROM inventory_lots l WHERE l.sku_id = ANY(sqlc.arg(sku_ids)::uuid[]) AND l.warehouse_id = (SELECT id FROM warehouses WHERE is_default)
ORDER BY l.expires_on NULLS LAST, l.received_at, l.id;

-- One receipt or count id at a time, whichever SKUs it names: the repeat check reads movements of SKUs the
-- caller has not locked. Taken before the inventory locks, always first.
-- name: LockStockRef :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(key)::text, 0));

-- The product list. q_like is q with % _ \ escaped; q is "" for no search. A search is the union of what the
-- indexes serve: a product id (product_id), the start of a SKU code (skus_code_prefix_idx), a barcode, part of
-- a name (the trigram index). Stock counts only the default warehouse and leaves bundles out (they hold none).
-- name: ListAdminProducts :many
SELECT p.id, p.status, p.version, p.updated_at, COALESCE(p.listing_price, 0)::bigint AS selling_price,
  COALESCE(vi.name, en.name, '')::text AS name,
  EXISTS (SELECT 1 FROM sku_price_schedules sc JOIN skus k ON k.id = sc.sku_id
          WHERE k.product_id = p.id AND sc.starts_at <= now() AND sc.ends_at > now()) AS on_schedule,
  st.active_skus::int, st.total_skus::int, st.out_of_stock_skus::int, st.available::int,
  COALESCE((SELECT k.sku_code FROM skus k
            WHERE k.product_id = p.id AND sqlc.arg(q)::text <> ''
              AND (lower(k.sku_code) LIKE lower(sqlc.arg(q_like)::text) || '%' OR k.barcode = sqlc.arg(q))
            ORDER BY k.sort_order LIMIT 1), '')::text AS matched_sku_code
FROM products p
LEFT JOIN product_translations vi ON vi.product_id = p.id AND vi.locale = 'vi'
LEFT JOIN product_translations en ON en.product_id = p.id AND en.locale = 'en'
CROSS JOIN LATERAL (
  SELECT count(*) FILTER (WHERE s.is_active) AS active_skus, count(*) AS total_skus,
         count(*) FILTER (WHERE s.is_active AND NOT s.is_bundle AND COALESCE(i.on_hand - i.reserved, 0) <= 0) AS out_of_stock_skus,
         COALESCE(sum(i.on_hand - i.reserved) FILTER (WHERE NOT s.is_bundle), 0) AS available
  FROM skus s LEFT JOIN inventory i ON i.sku_id = s.id AND i.warehouse_id = (SELECT id FROM warehouses WHERE is_default)
  WHERE s.product_id = p.id) st
WHERE p.status = ANY(sqlc.arg(statuses)::text[])
  AND (sqlc.narg(brand_id)::uuid IS NULL OR p.brand_id = sqlc.narg(brand_id))
  AND (sqlc.narg(category_id)::uuid IS NULL OR p.category_path @> ARRAY[sqlc.narg(category_id)::uuid])
  AND (NOT sqlc.arg(only_out_of_stock)::bool OR st.out_of_stock_skus > 0)
  AND (sqlc.arg(q)::text = '' OR p.id IN (
        SELECT sqlc.narg(product_id)::uuid
        UNION SELECT h.product_id FROM skus h WHERE lower(h.sku_code) LIKE lower(sqlc.arg(q_like)::text) || '%'
        UNION SELECT h.product_id FROM skus h WHERE h.barcode = sqlc.arg(q)
        UNION SELECT t.product_id FROM product_translations t WHERE t.search_name LIKE '%' || lower(f_unaccent(sqlc.arg(q_like)::text)) || '%'))
  AND (sqlc.narg(after_at)::timestamptz IS NULL OR (p.updated_at, p.id) < (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY p.updated_at DESC, p.id DESC LIMIT sqlc.arg(max_rows);

-- The SKU picker: the same matches as the product list, one row per SKU. At most 20.
-- name: SearchAdminSkus :many
SELECT k.id, k.sku_code, k.product_id, COALESCE(vi.name, en.name, '')::text AS product_name
FROM skus k
LEFT JOIN product_translations vi ON vi.product_id = k.product_id AND vi.locale = 'vi'
LEFT JOIN product_translations en ON en.product_id = k.product_id AND en.locale = 'en'
WHERE k.id IN (
  SELECT h.id FROM skus h WHERE lower(h.sku_code) LIKE lower(sqlc.arg(q_like)::text) || '%'
  UNION SELECT h.id FROM skus h WHERE h.barcode = sqlc.arg(q)
  UNION SELECT s.id FROM skus s JOIN product_translations t ON t.product_id = s.product_id
        WHERE t.search_name LIKE '%' || lower(f_unaccent(sqlc.arg(q_like)::text)) || '%')
ORDER BY k.sku_code LIMIT 20;

-- Brands and categories for the staff pickers; a child's path begins with its parent's, so ordering by path puts it right after.
-- name: ListAdminBrands :many
SELECT id, name FROM brands ORDER BY name;

-- name: ListAdminCategories :many
SELECT c.id, COALESCE(vi.name, en.name, '')::text AS name, array_length(c.path, 1)::int AS depth
FROM categories c
LEFT JOIN category_translations vi ON vi.category_id = c.id AND vi.locale = 'vi'
LEFT JOIN category_translations en ON en.category_id = c.id AND en.locale = 'en'
ORDER BY c.path;
