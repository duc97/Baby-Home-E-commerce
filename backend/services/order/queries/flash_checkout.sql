-- Flash sale at checkout (B6.7). The terms the checkout reads before it holds stock: no lock, so a refusal comes early
-- but only Place decides. Only sales running now by the database clock are returned.
-- name: FlashTerms :many
SELECT i.flash_sale_id, i.sku_id, i.sale_price, (i.quota - i.sold)::int AS remaining, i.per_user_limit, COALESCE(p.qty, 0)::int AS bought
FROM flash_sale_items i
JOIN flash_sales s ON s.id = i.flash_sale_id AND now() >= s.starts_at AND now() < s.ends_at
LEFT JOIN flash_sale_purchases p ON p.flash_sale_id = i.flash_sale_id AND p.sku_id = i.sku_id AND p.user_id = sqlc.arg(user_id)::uuid
WHERE i.flash_sale_id = ANY(sqlc.arg(sale_ids)::uuid[]) AND i.sku_id = ANY(sqlc.arg(sku_ids)::uuid[]);

-- The quota of one line, atomic: 0 rows = sold out, ended, not started, or not at this price. clock_timestamp(), not now(): a
-- transaction that waited for the row is judged when it gets it. last: this line took the last of the quota.
-- name: TakeFlashQuota :one
UPDATE flash_sale_items i SET sold = i.sold + sqlc.arg(qty)::int
FROM flash_sales s
WHERE i.flash_sale_id = sqlc.arg(flash_sale_id) AND i.sku_id = sqlc.arg(sku_id) AND s.id = i.flash_sale_id
  AND i.sale_price = sqlc.arg(price)::bigint AND i.sold + sqlc.arg(qty)::int <= i.quota
  AND clock_timestamp() >= s.starts_at AND clock_timestamp() < s.ends_at
RETURNING (i.sold = i.quota)::bool AS last, i.per_user_limit;

-- The shopper's allowance: the INSERT branch refuses a first purchase over the limit, the UPDATE branch the rest. 0 rows = over.
-- name: TakeFlashPurchase :execrows
INSERT INTO flash_sale_purchases (flash_sale_id, sku_id, user_id, qty)
SELECT sqlc.arg(flash_sale_id)::uuid, sqlc.arg(sku_id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(qty)::int WHERE sqlc.arg(qty)::int <= sqlc.arg(per_user_limit)::int
ON CONFLICT (flash_sale_id, sku_id, user_id) DO UPDATE SET qty = flash_sale_purchases.qty + EXCLUDED.qty
WHERE flash_sale_purchases.qty + EXCLUDED.qty <= sqlc.arg(per_user_limit)::int;

-- name: ReleaseFlashQuota :exec
UPDATE flash_sale_items SET sold = sold - sqlc.arg(qty)::int WHERE flash_sale_id = sqlc.arg(flash_sale_id) AND sku_id = sqlc.arg(sku_id);

-- Gives back what the order's shopper took; an order whose account is gone (user_id NULL) matches no row.
-- name: ReleaseFlashPurchase :exec
WITH d AS (
  DELETE FROM flash_sale_purchases dp
  WHERE dp.flash_sale_id = sqlc.arg(flash_sale_id) AND dp.sku_id = sqlc.arg(sku_id)
    AND dp.user_id = (SELECT o.user_id FROM orders o WHERE o.id = sqlc.arg(order_id)) AND dp.qty <= sqlc.arg(qty)::int
)
UPDATE flash_sale_purchases up SET qty = up.qty - sqlc.arg(qty)::int
WHERE up.flash_sale_id = sqlc.arg(flash_sale_id) AND up.sku_id = sqlc.arg(sku_id)
  AND up.user_id = (SELECT o.user_id FROM orders o WHERE o.id = sqlc.arg(order_id)) AND up.qty > sqlc.arg(qty)::int;
