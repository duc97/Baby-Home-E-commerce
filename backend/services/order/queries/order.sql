-- Idempotency-Key (docs/backend-plan.html §5.3). Run as its own statement, never inside a larger
-- transaction: parallel first inserts then wait for each other's statement, not for the whole transaction.
-- A claim that changes nothing returns no row: the key is held, completed, or used for another request.
-- Taking over keeps the stored order_id.
-- name: ClaimKey :one
INSERT INTO idempotency_keys (user_id, key, request_hash, status, order_id, locked_until)
VALUES (sqlc.arg(user_id), sqlc.arg(key), sqlc.arg(request_hash), 'IN_PROGRESS', sqlc.arg(order_id), now() + interval '30 seconds')
ON CONFLICT (user_id, key) DO UPDATE
  SET lock_version = idempotency_keys.lock_version + 1, locked_until = EXCLUDED.locked_until
  WHERE idempotency_keys.status = 'IN_PROGRESS' AND idempotency_keys.locked_until < now()
    AND idempotency_keys.request_hash = EXCLUDED.request_hash
RETURNING order_id, lock_version;

-- name: GetKey :one
SELECT request_hash, status, order_id, response FROM idempotency_keys WHERE user_id = sqlc.arg(user_id) AND key = sqlc.arg(key);

-- The fenced writes: only the request that holds the key at this lock_version may change it.
-- name: LockKey :one
SELECT order_id FROM idempotency_keys
WHERE user_id = sqlc.arg(user_id) AND key = sqlc.arg(key) AND lock_version = sqlc.arg(lock_version) AND status = 'IN_PROGRESS'
FOR UPDATE;

-- 0 rows: another request has taken the key over since (fencing).
-- name: CompleteKey :execrows
UPDATE idempotency_keys SET status = 'COMPLETED', response = sqlc.arg(response)
WHERE user_id = sqlc.arg(user_id) AND key = sqlc.arg(key) AND lock_version = sqlc.arg(lock_version) AND status = 'IN_PROGRESS';

-- name: UnlockKey :execrows
UPDATE idempotency_keys SET locked_until = now()
WHERE user_id = sqlc.arg(user_id) AND key = sqlc.arg(key) AND lock_version = sqlc.arg(lock_version) AND status = 'IN_PROGRESS';

-- name: DropKey :execrows
DELETE FROM idempotency_keys
WHERE user_id = sqlc.arg(user_id) AND key = sqlc.arg(key) AND lock_version = sqlc.arg(lock_version) AND status = 'IN_PROGRESS';

-- name: DeleteOldKeys :execrows
DELETE FROM idempotency_keys WHERE created_at < now() - interval '24 hours';

-- 0 rows: the order number is taken (a collision of 40 random bits); the caller draws another.
-- name: InsertOrder :execrows
INSERT INTO orders (id, order_number, user_id, status, payment_method, subtotal, voucher_discount, points_discount, total,
                    ship_recipient_name, ship_phone_e164, ship_province_code, ship_ward_code, ship_street_line, ship_address_text,
                    customer_note, locale)
VALUES (sqlc.arg(id), sqlc.arg(order_number), sqlc.arg(user_id)::uuid, 'PENDING_PAYMENT', sqlc.arg(payment_method), sqlc.arg(subtotal), sqlc.arg(voucher_discount), sqlc.arg(points_discount), sqlc.arg(total),
        sqlc.arg(ship_recipient_name)::text, sqlc.arg(ship_phone_e164)::text, sqlc.arg(ship_province_code)::text, sqlc.arg(ship_ward_code)::text,
        sqlc.arg(ship_street_line)::text, sqlc.arg(ship_address_text)::text, NULLIF(sqlc.arg(customer_note)::text, ''), sqlc.arg(locale))
ON CONFLICT (order_number) DO NOTHING;

-- name: InsertOrderItem :exec
INSERT INTO order_items (order_id, line_no, sku_id, product_id, product_name, variant_label, sku_code, unit_price, qty, line_voucher_discount, line_points_discount, line_total, is_gift, promotion_restricted, flash_sale_id)
VALUES (sqlc.arg(order_id), sqlc.arg(line_no), sqlc.arg(sku_id), sqlc.arg(product_id), sqlc.arg(product_name), sqlc.arg(variant_label), sqlc.arg(sku_code),
        sqlc.arg(unit_price)::bigint, sqlc.arg(qty)::int, sqlc.arg(line_voucher_discount)::bigint, sqlc.arg(line_points_discount)::bigint,
        sqlc.arg(unit_price)::bigint * sqlc.arg(qty)::int - sqlc.arg(line_voucher_discount)::bigint - sqlc.arg(line_points_discount)::bigint, sqlc.arg(is_gift), sqlc.arg(promotion_restricted), NULLIF(sqlc.arg(flash_sale_id)::text, '')::uuid);

-- name: InsertStatusHistory :exec
INSERT INTO order_status_history (id, order_id, from_status, to_status, actor)
VALUES (sqlc.arg(id), sqlc.arg(order_id), NULL, 'PENDING_PAYMENT', 'system:saga');

-- A deleted account's orders keep their shipping snapshot until the retention job (database-design.html §10).
-- name: ForgetUserOrders :exec
UPDATE orders SET user_id = NULL, customer_note = NULL WHERE user_id = sqlc.arg(user_id)::uuid;

-- name: DeleteUserKeys :exec
DELETE FROM idempotency_keys WHERE user_id = sqlc.arg(user_id);

-- name: GetOrder :one
SELECT order_number, status, payment_method, subtotal, voucher_discount, points_discount, total, placed_at, user_id FROM orders WHERE id = sqlc.arg(id);

-- Every change of an order's status runs under this lock: the consumer, the expiry job and the saga take turns
-- on one order (catalog does not allow parallel Reserve/Release/Commit for an order).
-- name: LockOrder :one
SELECT order_number, status, payment_method, subtotal, voucher_discount, points_discount, total, placed_at, user_id FROM orders WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: GetOrderItems :many
SELECT sku_id, product_id, product_name, variant_label, sku_code, unit_price, qty, promotion_restricted, is_gift, line_voucher_discount, line_points_discount, flash_sale_id, line_total
FROM order_items WHERE order_id = sqlc.arg(order_id) ORDER BY line_no;

-- name: SetOrderStatus :exec
UPDATE orders SET status = sqlc.arg(status)::text,
  confirmed_at = CASE WHEN sqlc.arg(status)::text = 'CONFIRMED' THEN now() ELSE confirmed_at END,
  cancelled_at = CASE WHEN sqlc.arg(status)::text = 'CANCELLED' THEN now() ELSE cancelled_at END,
  delivered_at = CASE WHEN sqlc.arg(status)::text = 'DELIVERED' THEN sqlc.arg(at)::timestamptz ELSE delivered_at END,
  cancel_reason = sqlc.narg(reason)::text, version = version + 1, updated_at = now()
WHERE id = sqlc.arg(id);

-- name: InsertTransition :exec
INSERT INTO order_status_history (id, order_id, from_status, to_status, actor, reason, event_id)
VALUES (sqlc.arg(id), sqlc.arg(order_id), sqlc.arg(from_status), sqlc.arg(to_status), sqlc.arg(actor), sqlc.narg(reason)::text, sqlc.arg(id));

-- Read without a lock: the job locks and rechecks each order before it acts.
-- name: ExpiredOrders :many
SELECT id FROM orders WHERE status = 'PENDING_PAYMENT' AND placed_at < now() - make_interval(secs => sqlc.arg(older_than_secs)::float8) ORDER BY placed_at LIMIT 100;

-- B6.6. The voucher as one shopper sees it. A private voucher that was not given to them is simply not found.
-- name: GetVoucher :one
SELECT v.id, v.kind, v.value, COALESCE(v.max_discount, 0)::bigint AS max_discount, v.min_order_total, v.starts_at, v.ends_at,
       COALESCE(v.usage_limit, 0)::int AS usage_limit, v.used_count, v.per_user_limit, v.is_public,
       EXISTS (SELECT 1 FROM voucher_assignments a WHERE a.voucher_id = v.id AND a.user_id = sqlc.arg(user_id)) AS assigned,
       COALESCE((SELECT u.used FROM voucher_user_usage u WHERE u.voucher_id = v.id AND u.user_id = sqlc.arg(user_id)), 0)::int AS user_used
FROM vouchers v WHERE v.code = sqlc.arg(code);

-- name: ActiveGiftRules :many
SELECT COALESCE(trigger_sku_id::text, '')::text AS trigger_sku_id, gift_sku_id, COALESCE(min_order_total, 0)::bigint AS min_order_total, gift_qty
FROM gift_rules WHERE now() >= starts_at AND now() < ends_at ORDER BY id;

-- The counters of B6.6: conditional and atomic, so two checkouts cannot both take the last use. 0 rows = used up.
-- clock_timestamp(), not now(): a checkout that waited for the row is judged when it gets it, like TakeFlashQuota.
-- name: UseVoucher :one
UPDATE vouchers SET used_count = used_count + 1
WHERE id = sqlc.arg(id) AND clock_timestamp() >= starts_at AND clock_timestamp() < ends_at AND (usage_limit IS NULL OR used_count < usage_limit)
  AND (is_public OR EXISTS (SELECT 1 FROM voucher_assignments WHERE voucher_id = sqlc.arg(id) AND user_id = sqlc.arg(user_id)))
RETURNING per_user_limit;

-- name: UseVoucherByUser :execrows
INSERT INTO voucher_user_usage (voucher_id, user_id, used) VALUES (sqlc.arg(voucher_id), sqlc.arg(user_id), 1)
ON CONFLICT (voucher_id, user_id) DO UPDATE SET used = voucher_user_usage.used + 1 WHERE voucher_user_usage.used < sqlc.arg(per_user_limit)::int;

-- name: InsertRedemption :exec
INSERT INTO voucher_redemptions (voucher_id, order_id, user_id, discount_amount, status)
VALUES (sqlc.arg(voucher_id), sqlc.arg(order_id), sqlc.arg(user_id), sqlc.arg(discount_amount), 'APPLIED');

-- The three steps of giving a use back, in the lock order vouchers -> voucher_user_usage. Flipping APPLIED to REVERSED is
-- what makes a second cancellation give nothing back.
-- name: ReverseRedemption :one
UPDATE voucher_redemptions SET status = 'REVERSED' WHERE order_id = sqlc.arg(order_id) AND status = 'APPLIED' RETURNING voucher_id, user_id;

-- name: ReleaseVoucher :exec
UPDATE vouchers SET used_count = used_count - 1 WHERE id = sqlc.arg(id);

-- name: ReleaseVoucherByUser :exec
UPDATE voucher_user_usage SET used = used - 1 WHERE voucher_id = sqlc.arg(voucher_id) AND user_id = sqlc.arg(user_id) AND used > 0;

-- name: ForgetUserRedemptions :exec
UPDATE voucher_redemptions SET user_id = NULL WHERE user_id = sqlc.arg(user_id)::uuid;

-- name: DeleteUserFlashPurchases :exec
DELETE FROM flash_sale_purchases WHERE user_id = sqlc.arg(user_id)::uuid;

-- name: DeleteUserVouchers :exec
WITH a AS (DELETE FROM voucher_assignments WHERE user_id = sqlc.arg(user_id)::uuid)
DELETE FROM voucher_user_usage WHERE user_id = sqlc.arg(user_id)::uuid;
