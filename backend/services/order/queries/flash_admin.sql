-- The staff API of flash sales (B6.7). Status is decided by the database clock.

-- name: FindFlashSale :one
SELECT id, name, starts_at, ends_at, (ends_at <= now())::bool AS ended FROM flash_sales WHERE id = sqlc.arg(id);

-- name: FindFlashSaleItems :many
SELECT sku_id, sale_price, quota, sold, per_user_limit FROM flash_sale_items WHERE flash_sale_id = sqlc.arg(flash_sale_id) ORDER BY sku_id;

-- name: FindFlashSales :many
SELECT id, name, starts_at, ends_at, (ends_at <= now())::bool AS ended FROM flash_sales ORDER BY starts_at DESC, id DESC LIMIT 100;

-- name: InsertFlashSale :execrows
INSERT INTO flash_sales (id, name, starts_at, ends_at) VALUES (sqlc.arg(id), sqlc.arg(name), sqlc.arg(starts_at), sqlc.arg(ends_at)) ON CONFLICT (id) DO NOTHING;

-- name: InsertFlashSaleItems :exec
INSERT INTO flash_sale_items (flash_sale_id, sku_id, sale_price, quota, per_user_limit)
SELECT sqlc.arg(flash_sale_id), unnest(sqlc.arg(sku_ids)::uuid[]), unnest(sqlc.arg(sale_prices)::bigint[]), unnest(sqlc.arg(quotas)::int[]), unnest(sqlc.arg(per_user_limits)::int[]);

-- Ending also pulls the start back when it is still ahead: ends_at > starts_at must hold. 0 rows: no such sale, or it ended.
-- name: EndFlashSale :execrows
UPDATE flash_sales SET ends_at = LEAST(ends_at, now()), starts_at = LEAST(starts_at, now() - interval '1 microsecond')
WHERE id = sqlc.arg(id) AND ends_at > now();

-- name: DeleteFlashSaleItems :exec
DELETE FROM flash_sale_items WHERE flash_sale_id = sqlc.arg(flash_sale_id);

-- name: DeleteFlashSale :exec
DELETE FROM flash_sales WHERE id = sqlc.arg(id);
