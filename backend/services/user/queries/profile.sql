-- Profile data (B4.5a). Every statement on a user's rows is scoped by user_id = the caller's id,
-- so another user's row and a missing one are the same "no rows" (no IDOR by construction).

-- Read side: the account must be ACTIVE; the phone comes with the check.
-- name: GetActiveUserPhone :one
SELECT phone_e164 FROM users WHERE id = sqlc.arg(id) AND status = 'ACTIVE';

-- First statement of every write transaction. NO KEY UPDATE conflicts with itself and with the
-- UPDATE a deleteAccount (B4.5c) makes of this row, but not with the foreign-key checks of the
-- inserts that follow: a user's writes run one at a time (the limits below cannot be raced past)
-- and never interleave with their deletion.
-- name: LockActiveUser :one
SELECT id FROM users WHERE id = sqlc.arg(id) AND status = 'ACTIVE' FOR NO KEY UPDATE;

-- name: ListChildren :many
SELECT id, nickname, to_char(birth_month, 'YYYY-MM') AS birth_month, gender
FROM children WHERE user_id = sqlc.arg(user_id) ORDER BY birth_month, created_at, id;

-- How old each child is in months on `today` (YYYY-MM-DD): what the age bands are made of. birth_month is always a first of the month.
-- name: ListChildMonths :many
SELECT (12 * extract(year FROM age(t.d, c.birth_month)) + extract(month FROM age(t.d, c.birth_month)))::int AS months
FROM children c, (SELECT to_date(sqlc.arg(today)::text, 'YYYY-MM-DD') AS d) t
WHERE c.user_id = sqlc.arg(user_id);

-- Users with a child that moved into a new age band (a band edge is 6, 12, 36 or 72 months) within the 7 days up to `today`.
-- name: ListUsersWithNewBand :many
SELECT DISTINCT c.user_id::text AS user_id
FROM children c, (SELECT to_date(sqlc.arg(today)::text, 'YYYY-MM-DD') AS d) t
WHERE (12 * extract(year FROM age(t.d, c.birth_month)) + extract(month FROM age(t.d, c.birth_month))) IN (6, 12, 36, 72) AND (12 * extract(year FROM age(t.d - 7, c.birth_month)) + extract(month FROM age(t.d - 7, c.birth_month))) < (12 * extract(year FROM age(t.d, c.birth_month)) + extract(month FROM age(t.d, c.birth_month)));

-- name: CountChildren :one
SELECT count(*) FROM children WHERE user_id = sqlc.arg(user_id);

-- name: InsertChild :one
INSERT INTO children (id, user_id, nickname, birth_month, gender)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(nickname), to_date(sqlc.arg(birth_month)::text, 'YYYY-MM'), sqlc.narg(gender))
RETURNING id, nickname, to_char(birth_month, 'YYYY-MM') AS birth_month, gender;

-- name: UpdateChild :one
UPDATE children SET nickname = sqlc.arg(nickname), birth_month = to_date(sqlc.arg(birth_month)::text, 'YYYY-MM'), gender = sqlc.narg(gender)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id)
RETURNING id, nickname, to_char(birth_month, 'YYYY-MM') AS birth_month, gender;

-- name: DeleteChild :execrows
DELETE FROM children WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: ListAddresses :many
SELECT id, label, recipient_name, phone_e164, province_code, ward_code, street_line, is_default
FROM addresses WHERE user_id = sqlc.arg(user_id) ORDER BY created_at, id;

-- The names are what is printed on the waybill. An address of an account that is not ACTIVE is not returned.
-- name: GetCheckoutAddress :one
SELECT a.id, a.recipient_name, a.phone_e164, a.street_line, a.province_code, a.ward_code, p.name AS province_name, w.name AS ward_name
FROM addresses a
JOIN users u ON u.id = a.user_id AND u.status = 'ACTIVE'
JOIN admin_divisions p ON p.code = a.province_code
JOIN admin_divisions w ON w.code = a.ward_code
WHERE a.id = sqlc.arg(id) AND a.user_id = sqlc.arg(user_id);

-- name: CountAddresses :one
SELECT count(*) FROM addresses WHERE user_id = sqlc.arg(user_id);

-- The foreign keys check that the ward belongs to the province; they do not look at effective_to.
-- name: WardIsCurrent :one
SELECT EXISTS (
  SELECT 1 FROM admin_divisions w JOIN admin_divisions p ON p.code = w.parent_code
  WHERE w.code = sqlc.arg(ward_code) AND w.level = 'WARD' AND w.parent_code = sqlc.arg(province_code)::text AND p.level = 'PROVINCE'
    AND w.effective_from <= current_date AND w.effective_to IS NULL AND p.effective_from <= current_date AND p.effective_to IS NULL
);

-- name: InsertAddress :one
INSERT INTO addresses (id, user_id, label, recipient_name, phone_e164, province_code, ward_code, street_line, is_default)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(label), sqlc.arg(recipient_name), sqlc.arg(phone_e164), sqlc.arg(province_code), sqlc.arg(ward_code), sqlc.arg(street_line), sqlc.arg(is_default))
RETURNING id, label, recipient_name, phone_e164, province_code, ward_code, street_line, is_default;

-- name: UpdateAddress :one
UPDATE addresses SET label = sqlc.arg(label), recipient_name = sqlc.arg(recipient_name), phone_e164 = sqlc.arg(phone_e164),
  province_code = sqlc.arg(province_code), ward_code = sqlc.arg(ward_code), street_line = sqlc.arg(street_line), updated_at = now()
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id)
RETURNING id, label, recipient_name, phone_e164, province_code, ward_code, street_line, is_default;

-- name: DeleteAddress :execrows
DELETE FROM addresses WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- The one default is cleared before the new one is set: addresses_one_default_key is unique.
-- name: ClearDefaultAddress :exec
UPDATE addresses SET is_default = false, updated_at = now() WHERE user_id = sqlc.arg(user_id) AND is_default;

-- name: SetDefaultAddress :one
UPDATE addresses SET is_default = true, updated_at = now() WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id)
RETURNING id, label, recipient_name, phone_e164, province_code, ward_code, street_line, is_default;

-- After a delete: with no default left, the oldest address becomes it.
-- name: PromoteOldestAddress :exec
UPDATE addresses SET is_default = true, updated_at = now()
WHERE id = (SELECT a.id FROM addresses a WHERE a.user_id = sqlc.arg(user_id) ORDER BY a.created_at, a.id LIMIT 1)
  AND NOT EXISTS (SELECT 1 FROM addresses d WHERE d.user_id = sqlc.arg(user_id) AND d.is_default);

-- B8.2. Who to send an order message to. An account that never chose has ORDER on (service.defaultPrefs).
-- name: NotificationContact :one
SELECT u.phone_e164::text AS phone, COALESCE(p.enabled, true)::bool AS order_enabled
FROM users u LEFT JOIN notification_preferences p ON p.user_id = u.id AND p.topic = 'ORDER'
WHERE u.id = sqlc.arg(user_id) AND u.status = 'ACTIVE';

-- name: ListNotificationPrefs :many
SELECT topic, enabled FROM notification_preferences WHERE user_id = sqlc.arg(user_id);

-- name: UpsertNotificationPref :exec
INSERT INTO notification_preferences (user_id, topic, enabled) VALUES (sqlc.arg(user_id), sqlc.arg(topic), sqlc.arg(enabled))
ON CONFLICT (user_id, topic) DO UPDATE SET enabled = EXCLUDED.enabled, updated_at = now();

-- Public reference data, in force only.
-- name: ListProvinces :many
SELECT code, name FROM admin_divisions WHERE level = 'PROVINCE' AND effective_from <= current_date AND effective_to IS NULL ORDER BY name, code;

-- name: ListWards :many
SELECT code, name FROM admin_divisions
WHERE level = 'WARD' AND parent_code = sqlc.arg(province_code)::text AND effective_from <= current_date AND effective_to IS NULL
  AND EXISTS (SELECT 1 FROM admin_divisions p WHERE p.code = admin_divisions.parent_code AND p.effective_from <= current_date AND p.effective_to IS NULL)
ORDER BY name, code;

-- Only a hint for the UI (the shopper's menu shows "Admin" or not): the staff API decides by the admin token and re-checks the role.
-- name: IsStaff :one
SELECT EXISTS (SELECT 1 FROM user_roles WHERE user_id = sqlc.arg(user_id));
