-- Account deletion and export (B4.5c). deleteAccount locks the user row FOR UPDATE first (the same
-- order as every write: users, then children), and a scrub of the unique phone needs that lock anyway.

-- name: LockUserForDeletion :one
SELECT id FROM users WHERE id = sqlc.arg(id) AND status = 'ACTIVE' FOR UPDATE;

-- The session (refresh-token family, the sid of the access token) is live while one of its tokens
-- is not revoked. No row, as for a family of another user, is "revoked".
-- name: SessionIsLive :one
SELECT EXISTS (SELECT 1 FROM refresh_tokens WHERE family_id = sqlc.arg(family_id) AND user_id = sqlc.arg(user_id) AND revoked_at IS NULL);

-- name: HasRole :one
SELECT EXISTS (SELECT 1 FROM user_roles WHERE user_id = sqlc.arg(user_id));

-- The seven columns of users_deleted_scrubbed_check, the status and the time users_deleted_check pairs
-- with it. deleted_at is clock_timestamp(), taken after the row lock like a consent's created_at, so
-- "written after the deletion" can be told by comparing the two.
-- name: ScrubUser :one
UPDATE users SET phone_e164 = NULL, email = NULL, full_name = NULL, date_of_birth = NULL, province_code = NULL,
  parenting_stage = NULL, password_hash = NULL, status = 'DELETED', deleted_at = clock_timestamp(), version = version + 1, updated_at = now()
WHERE id = sqlc.arg(id) RETURNING deleted_at;

-- name: DeleteUserRoles :exec
DELETE FROM user_roles WHERE user_id = sqlc.arg(user_id);

-- name: DeleteAddresses :exec
DELETE FROM addresses WHERE user_id = sqlc.arg(user_id);

-- name: DeleteRefreshByUser :exec
DELETE FROM refresh_tokens WHERE user_id = sqlc.arg(user_id);

-- name: DeleteWebauthn :exec
DELETE FROM webauthn_credentials WHERE user_id = sqlc.arg(user_id);

-- name: DeleteNotificationPrefs :exec
DELETE FROM notification_preferences WHERE user_id = sqlc.arg(user_id);

-- name: GetActiveUserForExport :one
SELECT phone_e164, created_at FROM users WHERE id = sqlc.arg(id) AND status = 'ACTIVE';

-- name: ListConsentHistory :many
SELECT purpose, granted, policy_version, source, created_at FROM user_consents
WHERE user_id = sqlc.arg(user_id) ORDER BY created_at, id;

-- name: ListRoles :many
SELECT role, granted_at FROM user_roles WHERE user_id = sqlc.arg(user_id) ORDER BY role;
