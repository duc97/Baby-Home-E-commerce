-- Two-person approval of a big price drop (docs/admin-security-plan.html P3b).

-- name: InsertPendingPrice :exec
INSERT INTO pending_price_changes (id, product_id, sku_id, version, price, compare_at, requested_by)
VALUES (sqlc.arg(id), sqlc.arg(product_id), sqlc.arg(sku_id), sqlc.arg(version), sqlc.arg(price), sqlc.arg(compare_at), sqlc.arg(requested_by));

-- name: LockPendingPrice :one
SELECT id, product_id, sku_id, version, price, compare_at, requested_by, expires_at > now() AS live
FROM pending_price_changes WHERE id = sqlc.arg(id) AND status = 'PENDING' FOR UPDATE;

-- name: PeekPendingPrice :one
SELECT product_id FROM pending_price_changes WHERE id = sqlc.arg(id) AND status = 'PENDING';

-- name: DecidePendingPrice :exec
UPDATE pending_price_changes SET status = sqlc.arg(status), decided_by = sqlc.arg(decided_by), decided_at = now() WHERE id = sqlc.arg(id);

-- name: ListPendingPrices :many
SELECT id, product_id, sku_id, price, compare_at, requested_by, requested_at, expires_at
FROM pending_price_changes WHERE status = 'PENDING' AND expires_at > now() ORDER BY requested_at;

-- name: VoidPendingPricesBy :execrows
UPDATE pending_price_changes SET status = 'VOIDED', decided_at = now() WHERE requested_by = sqlc.arg(requested_by) AND status = 'PENDING' AND requested_at <= sqlc.arg(up_to);
