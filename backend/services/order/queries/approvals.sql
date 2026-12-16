-- Two-person approval of a voucher over the thresholds (docs/admin-security-plan.html P3b).

-- name: InsertPendingVoucher :exec
INSERT INTO pending_voucher_actions (id, action, voucher_id, payload, requested_by)
VALUES (sqlc.arg(id), sqlc.arg(action), sqlc.arg(voucher_id), sqlc.arg(payload), sqlc.arg(requested_by));

-- name: LockPendingVoucher :one
SELECT id, action, voucher_id, payload, requested_by, expires_at > now() AS live
FROM pending_voucher_actions WHERE id = sqlc.arg(id) AND status = 'PENDING' FOR UPDATE;

-- name: DecidePendingVoucher :exec
UPDATE pending_voucher_actions SET status = sqlc.arg(status), decided_by = sqlc.arg(decided_by), decided_at = now() WHERE id = sqlc.arg(id);

-- name: ListPendingVouchers :many
SELECT id, action, voucher_id, payload, requested_by, requested_at, expires_at
FROM pending_voucher_actions WHERE status = 'PENDING' AND expires_at > now() ORDER BY requested_at;

-- name: VoidPendingVouchersBy :execrows
UPDATE pending_voucher_actions SET status = 'VOIDED', decided_at = now() WHERE requested_by = sqlc.arg(requested_by) AND status = 'PENDING' AND requested_at <= sqlc.arg(up_to);
