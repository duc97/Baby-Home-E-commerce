-- Consents (B4.5b). user_consents is append-only (user_app has no UPDATE or DELETE): the current
-- answer for a purpose is its newest row, newest by created_at and then by id (UUIDv7).

-- name: LatestConsent :one
SELECT granted, policy_version, created_at FROM user_consents
WHERE user_id = sqlc.arg(user_id) AND purpose = sqlc.arg(purpose)
ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: ListCurrentConsents :many
SELECT DISTINCT ON (purpose) purpose, granted, policy_version, created_at FROM user_consents
WHERE user_id = sqlc.arg(user_id)
ORDER BY purpose, created_at DESC, id DESC;

-- The answer in force for every purpose tracking hears of (not the sign-up TERMS) of every ACTIVE account: what -republish-consents sends.
-- name: ListShareableConsents :many
SELECT DISTINCT ON (c.user_id, c.purpose) c.user_id, c.purpose, c.granted, c.policy_version, c.created_at
FROM user_consents c JOIN users u ON u.id = c.user_id
WHERE u.status = 'ACTIVE' AND c.purpose <> 'TERMS'
ORDER BY c.user_id, c.purpose, c.created_at DESC, c.id DESC;

-- created_at is clock_timestamp(), not the default now(): now() is the start of the transaction,
-- taken before the wait for the user's row lock, so a call that waited would write an older time
-- than the one it waited for and lose the "newest row wins" order.
-- name: InsertConsent :one
INSERT INTO user_consents (id, user_id, purpose, granted, policy_version, source, created_at)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(purpose), sqlc.arg(granted), sqlc.arg(policy_version), sqlc.arg(source), clock_timestamp())
RETURNING created_at;

-- Withdrawing CHILD_DATA.
-- name: DeleteChildren :execrows
DELETE FROM children WHERE user_id = sqlc.arg(user_id);
