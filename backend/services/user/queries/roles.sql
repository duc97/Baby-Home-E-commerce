-- Staff roles, granted and revoked by the operator's command line (B4.6a). Each change locks the
-- user row and appends to admin_audit_log in the same transaction.

-- One bootstrap at a time: "no ADMIN yet" and the insert of the first one must not interleave.
-- name: LockBootstrap :exec
SELECT pg_advisory_xact_lock(sqlc.arg(key)::bigint);

-- name: CountAdmins :one
SELECT count(*) FROM user_roles WHERE role = 'ADMIN';

-- name: AnyAdmin :one
SELECT EXISTS (SELECT 1 FROM user_roles WHERE role = 'ADMIN');

-- Any status: a LOCKED account keeps its roles until someone revokes them.
-- name: LockUser :one
SELECT id FROM users WHERE id = sqlc.arg(id) FOR NO KEY UPDATE;

-- name: InsertRole :exec
INSERT INTO user_roles (user_id, role, granted_by) VALUES (sqlc.arg(user_id), sqlc.arg(role), sqlc.arg(granted_by));

-- name: DeleteRole :one
DELETE FROM user_roles WHERE user_id = sqlc.arg(user_id) AND role = sqlc.arg(role) RETURNING granted_by, granted_at;

-- The staff API's actor check (B4.6c), run after LockBootstrap: an ADMIN right now, not as of the token.
-- name: IsActiveAdmin :one
SELECT EXISTS (SELECT 1 FROM user_roles r JOIN users u ON u.id = r.user_id
  WHERE r.user_id = sqlc.arg(user_id) AND r.role = 'ADMIN' AND u.status = 'ACTIVE');

-- AuthorizeStaff (B4.7a): how many of the token's roles this ACTIVE account holds right now.
-- name: CountHeldRoles :one
SELECT count(*)::int FROM user_roles r JOIN users u ON u.id = r.user_id
WHERE r.user_id = sqlc.arg(user_id) AND u.status = 'ACTIVE' AND r.role = ANY(sqlc.arg(roles)::text[]);

-- name: ListStaff :many
SELECT u.id, u.phone_e164, u.full_name, r.role, r.granted_at,
  (SELECT count(*) FROM webauthn_credentials w WHERE w.user_id = u.id) AS passkeys
FROM user_roles r JOIN users u ON u.id = r.user_id ORDER BY u.id, r.role;

-- The last-ADMIN guard counts only ACTIVE admins: a LOCKED one cannot sign in.
-- name: AnyActiveAdmin :one
SELECT EXISTS (SELECT 1 FROM user_roles r JOIN users u ON u.id = r.user_id WHERE r.role = 'ADMIN' AND u.status = 'ACTIVE');

-- Two-person approval (admin-security-plan.html P3a).
-- name: InsertPending :exec
INSERT INTO pending_admin_actions (id, action, target_user, role, requested_by)
VALUES (sqlc.arg(id), sqlc.arg(action), sqlc.arg(target_user), sqlc.narg(role), sqlc.arg(requested_by));

-- name: LockPending :one
SELECT id, action, target_user, role, requested_by, status, expires_at > now() AS live
FROM pending_admin_actions WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: DecidePending :exec
UPDATE pending_admin_actions SET status = sqlc.arg(status), decided_by = sqlc.arg(decided_by), decided_at = now() WHERE id = sqlc.arg(id);

-- name: ListPending :many
SELECT id, action, target_user, role, requested_by, requested_at, expires_at
FROM pending_admin_actions WHERE status = 'PENDING' AND expires_at > now() ORDER BY requested_at;
