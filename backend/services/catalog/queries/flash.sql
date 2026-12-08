-- Flash sale prices (order's ScheduleFlashSale / EndFlashSale). A sale is the schedules whose
-- source_ref is its id; order owns the terms, these rows are the price the storefront shows.

-- name: LockFlashSale :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(ref)::text, 0));

-- Product rows in id order, the order every writer takes (product, then SKU).
-- name: LockProductsOfSkus :many
SELECT p.id FROM products p WHERE p.id IN (SELECT s.product_id FROM skus s WHERE s.id = ANY(sqlc.arg(sku_ids)::uuid[]))
ORDER BY p.id FOR NO KEY UPDATE;

-- name: FlashSkus :many
SELECT s.id, s.price, (p.promotion_restricted OR EXISTS (
  SELECT 1 FROM bundle_components bc JOIN skus c ON c.id = bc.component_sku_id JOIN products cp ON cp.id = c.product_id
  WHERE bc.bundle_sku_id = s.id AND cp.promotion_restricted))::bool AS restricted
FROM skus s JOIN products p ON p.id = s.product_id
WHERE s.id = ANY(sqlc.arg(sku_ids)::uuid[]) ORDER BY s.id FOR SHARE OF s;

-- name: FlashSchedules :many
SELECT sku_id, price, starts_at, ends_at FROM sku_price_schedules
WHERE source = 'FLASH_SALE' AND source_ref = sqlc.arg(ref) ORDER BY sku_id;

-- name: InsertFlashSchedules :exec
INSERT INTO sku_price_schedules (id, sku_id, price, starts_at, ends_at, source, source_ref)
SELECT unnest(sqlc.arg(ids)::uuid[]), unnest(sqlc.arg(sku_ids)::uuid[]), unnest(sqlc.arg(prices)::bigint[]),
       sqlc.arg(starts_at), sqlc.arg(ends_at), 'FLASH_SALE', sqlc.arg(ref);

-- A schedule not started is deleted (ends_at = now would break the period check), a running one ends now.
-- name: DeleteFlashSchedulesNotStarted :exec
DELETE FROM sku_price_schedules
WHERE source = 'FLASH_SALE' AND source_ref = sqlc.arg(ref) AND starts_at >= sqlc.arg(at)
  AND (sqlc.narg(sku_id)::uuid IS NULL OR sku_id = sqlc.narg(sku_id)::uuid);

-- name: EndFlashSchedulesRunning :exec
UPDATE sku_price_schedules SET ends_at = sqlc.arg(at)
WHERE source = 'FLASH_SALE' AND source_ref = sqlc.arg(ref) AND starts_at < sqlc.arg(at) AND ends_at > sqlc.arg(at)
  AND (sqlc.narg(sku_id)::uuid IS NULL OR sku_id = sqlc.narg(sku_id)::uuid);

-- An ended sale is remembered, so a ScheduleFlashSale that arrives after its end creates nothing.
-- name: InsertFlashTombstone :exec
INSERT INTO flash_sale_tombstones (source_ref) VALUES (sqlc.arg(ref)) ON CONFLICT DO NOTHING;

-- name: HasFlashTombstone :one
SELECT EXISTS (SELECT 1 FROM flash_sale_tombstones WHERE source_ref = sqlc.arg(ref))::bool;
