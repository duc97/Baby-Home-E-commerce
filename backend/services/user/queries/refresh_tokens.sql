-- Refresh tokens (B4.3). Every write to a family first takes LockRefreshFamily, so a reuse-revoke
-- cannot miss a child that a concurrent refresh is inserting; token_hash is the SHA-256 of the token.
-- name: GetRefreshFamily :one
SELECT family_id FROM refresh_tokens WHERE token_hash = sqlc.arg(token_hash);

-- name: LockRefreshFamily :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(family_id)::text, 0));

-- name: GetRefreshForRotation :one
SELECT t.id, t.family_id, t.user_id, t.expires_at, t.used_at, t.revoked_at, u.status
FROM refresh_tokens t JOIN users u ON u.id = t.user_id
WHERE t.token_hash = sqlc.arg(token_hash);

-- Only for an ACTIVE user, and holding a KEY SHARE lock on the row while it inserts: a deleteAccount
-- (FOR UPDATE, B4.5c) either finished before (no row inserted, 0 rows) or waits for this insert and
-- then deletes the token. The foreign key alone would let a token be born for a user deleted a moment ago.
-- name: InsertRefresh :execrows
INSERT INTO refresh_tokens (id, family_id, user_id, token_hash, parent_id, expires_at)
SELECT sqlc.arg(id)::uuid, sqlc.arg(family_id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(token_hash)::bytea, sqlc.narg(parent_id)::uuid, sqlc.arg(expires_at)::timestamptz
WHERE EXISTS (SELECT 1 FROM users WHERE id = sqlc.arg(user_id)::uuid AND status = 'ACTIVE' FOR KEY SHARE);

-- Rotation takes the same lock before it writes anything of the token, so it queues behind a
-- deletion instead of deadlocking with it (users, then refresh_tokens, in both).
-- name: LockActiveUserShared :one
SELECT id FROM users WHERE id = sqlc.arg(id) AND status = 'ACTIVE' FOR KEY SHARE;

-- name: MarkRefreshUsed :exec
UPDATE refresh_tokens SET used_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: RevokeUserTokens :exec
UPDATE refresh_tokens SET revoked_at = sqlc.arg(now) WHERE user_id = sqlc.arg(user_id) AND revoked_at IS NULL;

-- name: RevokeRefreshFamily :exec
UPDATE refresh_tokens SET revoked_at = sqlc.arg(now) WHERE family_id = sqlc.arg(family_id) AND revoked_at IS NULL;

-- SKIP LOCKED: a row an account deletion is deleting is not waited for (that would deadlock); the next run takes it if it is still there.
-- Rows are removed by their own expiry, not by family: an expired parent whose child is alive goes
-- on its own, and the child stays. The inner SELECT uses refresh_tokens_expires_idx.
-- name: DeleteExpiredRefresh :execrows
DELETE FROM refresh_tokens WHERE ctid IN (
  SELECT ctid FROM refresh_tokens WHERE expires_at < now() - interval '1 day' LIMIT sqlc.arg(batch)::int FOR UPDATE SKIP LOCKED);
