-- name: CreateHead :one
-- The first write of a scope. No row back means the scope already has a head.
INSERT INTO config_heads (scope_id, version) VALUES ($1, 1)
ON CONFLICT (scope_id) DO NOTHING
RETURNING version;

-- name: AdvanceHead :one
-- The compare-and-set of every later write: the row lock makes a second writer wait, then see the new version and match nothing.
UPDATE config_heads SET version = version + 1, updated_at = now()
WHERE scope_id = $1 AND version = $2
RETURNING version;

-- name: InsertVersion :exec
INSERT INTO config_versions (scope_id, version, schema_version, payload, comment, created_by)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetVersion :one
SELECT scope_id, version, schema_version, payload, comment, created_by, created_at
FROM config_versions WHERE scope_id = $1 AND version = $2;

-- name: GetHeadVersion :one
SELECT v.scope_id, v.version, v.schema_version, v.payload, v.comment, v.created_by, v.created_at
FROM config_heads h JOIN config_versions v ON v.scope_id = h.scope_id AND v.version = h.version
WHERE h.scope_id = $1;

-- name: GetHead :one
SELECT h.version, v.schema_version
FROM config_heads h JOIN config_versions v ON v.scope_id = h.scope_id AND v.version = h.version
WHERE h.scope_id = $1;

-- name: ListVersions :many
-- Keyset on the version, newest first: $2 is the last version of the previous page.
SELECT version, schema_version, comment, created_by, created_at
FROM config_versions WHERE scope_id = $1 AND version < $2
ORDER BY version DESC LIMIT $3;

-- name: ListApplied :many
SELECT device_id, version, schema_max, status, error, reported_at
FROM config_applied WHERE scope_id = $1 ORDER BY device_id LIMIT 1000;

-- name: UpsertApplied :exec
INSERT INTO config_applied (device_id, scope_id, version, schema_max, status, error)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (device_id, scope_id) DO UPDATE
SET version = EXCLUDED.version, schema_max = EXCLUDED.schema_max, status = EXCLUDED.status, error = EXCLUDED.error, reported_at = now();

-- name: MinSchemaMax :one
-- The lowest schema_version the live devices of a scope understand (a revoked device must not hold the scope back forever); 0 when none has reported.
SELECT COALESCE(min(a.schema_max), 0)::int FROM config_applied a JOIN config_devices d USING (device_id)
WHERE a.scope_id = $1 AND d.revoked_at IS NULL;

-- name: InsertDevice :execrows
-- No row means the device id is taken (a revoked one too: a lost token gets a new id, never a second life).
INSERT INTO config_devices (device_id, scope_id, token_hash) VALUES ($1, $2, $3)
ON CONFLICT (device_id) DO NOTHING;

-- name: RevokeDevice :one
UPDATE config_devices SET revoked_at = now() WHERE device_id = $1 AND revoked_at IS NULL RETURNING scope_id;

-- name: GetDeviceCredential :one
SELECT scope_id, token_hash, (revoked_at IS NOT NULL)::bool AS revoked FROM config_devices WHERE device_id = $1;
