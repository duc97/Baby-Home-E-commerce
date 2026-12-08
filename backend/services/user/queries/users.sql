-- Sign-in by phone. The insert and the select are two statements on purpose: under READ COMMITTED
-- a concurrent first sign-in makes ON CONFLICT DO NOTHING return no row once the other commits,
-- and the select then sees it.
-- name: InsertUserByPhone :one
INSERT INTO users (id, phone_e164, full_name, password_hash)
VALUES (sqlc.arg(id), sqlc.arg(phone_e164), sqlc.narg(full_name), sqlc.narg(password_hash))
ON CONFLICT (phone_e164) DO NOTHING
RETURNING id;

-- name: GetCredentialsByPhone :one
SELECT id, status, password_hash FROM users WHERE phone_e164 = sqlc.arg(phone_e164);

-- name: SetPasswordHash :exec
UPDATE users SET password_hash = sqlc.arg(password_hash), version = version + 1, updated_at = now() WHERE id = sqlc.arg(id);

-- name: GetUserByPhone :one
SELECT id, status FROM users WHERE phone_e164 = sqlc.arg(phone_e164);

-- The ACTIVE accounts that have these phones (E.164), for an ADMIN who gives a voucher to customers (B6.6b).
-- name: ListActiveUsersByPhone :many
SELECT id, phone_e164 FROM users WHERE status = 'ACTIVE' AND phone_e164 = ANY(sqlc.arg(phones)::text[]);
