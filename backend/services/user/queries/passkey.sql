-- Staff passkeys and the staff checks around them (B4.6b). Every write runs after LockActiveUser
-- (profile.sql), so a role revoked or an account closed at the same moment is seen, not raced.

-- The phone of an ACTIVE account that holds a role: where the enrollment code goes.
-- name: GetStaffPhone :one
SELECT phone_e164 FROM users u
WHERE u.id = sqlc.arg(id) AND u.status = 'ACTIVE' AND EXISTS (SELECT 1 FROM user_roles r WHERE r.user_id = u.id);

-- name: ListStaffRoles :many
-- latest_grant is the newest grant of any role: a session older than it began before the roles it would now carry.
SELECT r.role, (max(r.granted_at) OVER ())::timestamptz AS latest_grant FROM user_roles r JOIN users u ON u.id = r.user_id
WHERE r.user_id = sqlc.arg(user_id) AND u.status = 'ACTIVE' ORDER BY r.role;

-- name: ListPasskeys :many
SELECT credential_id, public_key, sign_count, backup_eligible, backup_state FROM webauthn_credentials WHERE user_id = sqlc.arg(user_id);

-- name: InsertPasskey :exec
INSERT INTO webauthn_credentials (id, user_id, credential_id, public_key, sign_count, backup_eligible, backup_state)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(credential_id), sqlc.arg(public_key), sqlc.arg(sign_count), sqlc.arg(backup_eligible), sqlc.arg(backup_state));

-- 0 rows: the passkey was deleted since the ceremony began (the last role was revoked).
-- name: TouchPasskey :execrows
-- GREATEST: two logins finishing together cannot lower the stored counter.
UPDATE webauthn_credentials SET sign_count = GREATEST(sign_count, sqlc.arg(sign_count)::bigint), backup_state = sqlc.arg(backup_state), last_used_at = now()
WHERE user_id = sqlc.arg(user_id) AND credential_id = sqlc.arg(credential_id);

-- name: CountRoles :one
SELECT count(*) FROM user_roles WHERE user_id = sqlc.arg(user_id);

-- name: ListPasskeyInfo :many
SELECT id, label, created_at, last_used_at, backup_eligible, backup_state FROM webauthn_credentials WHERE user_id = sqlc.arg(user_id) ORDER BY created_at;

-- name: CountPasskeys :one
SELECT count(*) FROM webauthn_credentials WHERE user_id = sqlc.arg(user_id);

-- name: DeletePasskey :execrows
DELETE FROM webauthn_credentials WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: DeletePasskeys :execrows
DELETE FROM webauthn_credentials WHERE user_id = sqlc.arg(user_id);
