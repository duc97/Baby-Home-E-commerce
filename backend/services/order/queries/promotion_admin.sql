-- The staff API of vouchers and gift rules (B6.6b). Status is decided by the database clock.

-- One query for get (id or code) and list: every filter is optional. Keyset on (created_at, id), newest first.
-- name: FindVouchers :many
SELECT v.id, v.code, v.kind, v.value, COALESCE(v.max_discount, 0)::bigint AS max_discount, v.min_order_total, v.starts_at, v.ends_at,
       COALESCE(v.usage_limit, 0)::int AS usage_limit, v.per_user_limit, v.used_count, v.is_public, v.created_at,
       (SELECT count(*) FROM voucher_assignments a WHERE a.voucher_id = v.id)::int AS assigned_count, (v.ends_at <= now())::bool AS ended
FROM vouchers v
WHERE (sqlc.narg(id)::uuid IS NULL OR v.id = sqlc.narg(id)) AND (sqlc.narg(code)::text IS NULL OR v.code = sqlc.narg(code))
  AND CASE sqlc.arg(status)::text WHEN 'scheduled' THEN v.starts_at > now() WHEN 'active' THEN v.starts_at <= now() AND v.ends_at > now()
                                  WHEN 'ended' THEN v.ends_at <= now() ELSE true END
  AND (sqlc.narg(after_at)::timestamptz IS NULL OR (v.created_at, v.id) < (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY v.created_at DESC, v.id DESC LIMIT sqlc.arg(max_rows);

-- name: InsertVoucher :execrows
INSERT INTO vouchers (id, code, kind, value, max_discount, min_order_total, starts_at, ends_at, usage_limit, per_user_limit, is_public)
VALUES (sqlc.arg(id), sqlc.arg(code), sqlc.arg(kind), sqlc.arg(value), NULLIF(sqlc.arg(max_discount)::bigint, 0), sqlc.arg(min_order_total),
        sqlc.arg(starts_at), sqlc.arg(ends_at), NULLIF(sqlc.arg(usage_limit)::int, 0), sqlc.arg(per_user_limit), sqlc.arg(is_public))
ON CONFLICT (id) DO NOTHING;

-- Ending also pulls the start back when it is still ahead: ends_at > starts_at must hold. 0 rows: no such voucher, or it ended.
-- name: EndVoucher :execrows
UPDATE vouchers SET ends_at = LEAST(ends_at, now()), starts_at = LEAST(starts_at, now() - interval '1 microsecond')
WHERE id = sqlc.arg(id) AND ends_at > now();

-- 0 rows: no such voucher, no limit to raise, or a lower (or the same) number.
-- name: RaiseVoucherLimit :execrows
UPDATE vouchers SET usage_limit = sqlc.arg(usage_limit) WHERE id = sqlc.arg(id) AND usage_limit < sqlc.arg(usage_limit);

-- Checks and writes in one statement, so a voucher ended meanwhile (its row lock) is not given out.
-- name: AssignVoucher :execrows
INSERT INTO voucher_assignments (voucher_id, user_id)
SELECT v.id, u FROM vouchers v, unnest(sqlc.arg(user_ids)::uuid[]) AS u WHERE v.id = sqlc.arg(id) AND NOT v.is_public AND v.ends_at > now() FOR SHARE OF v
ON CONFLICT DO NOTHING;

-- name: UnassignVoucher :execrows
DELETE FROM voucher_assignments WHERE voucher_id = sqlc.arg(voucher_id) AND user_id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: FindGiftRules :many
SELECT id, name, COALESCE(trigger_sku_id::text, '')::text AS trigger_sku_id, COALESCE(min_order_total, 0)::bigint AS min_order_total, gift_sku_id, gift_qty, starts_at, ends_at
FROM gift_rules
WHERE (sqlc.narg(id)::uuid IS NULL OR id = sqlc.narg(id))
  AND CASE sqlc.arg(status)::text WHEN 'scheduled' THEN starts_at > now() WHEN 'active' THEN starts_at <= now() AND ends_at > now()
                                  WHEN 'ended' THEN ends_at <= now() ELSE true END
ORDER BY starts_at DESC, id DESC LIMIT 100;

-- name: InsertGiftRule :execrows
INSERT INTO gift_rules (id, name, trigger_sku_id, min_order_total, gift_sku_id, gift_qty, starts_at, ends_at)
VALUES (sqlc.arg(id), sqlc.arg(name), NULLIF(sqlc.arg(trigger_sku_id)::text, '')::uuid, NULLIF(sqlc.arg(min_order_total)::bigint, 0), sqlc.arg(gift_sku_id),
        sqlc.arg(gift_qty), sqlc.arg(starts_at), sqlc.arg(ends_at))
ON CONFLICT (id) DO NOTHING;

-- name: EndGiftRule :execrows
UPDATE gift_rules SET ends_at = LEAST(ends_at, now()), starts_at = LEAST(starts_at, now() - interval '1 microsecond') WHERE id = sqlc.arg(id) AND ends_at > now();

-- How many different gifts are given or scheduled; taken under LockGiftRules so two creates cannot both pass the cap.
-- name: LockGiftRules :exec
SELECT pg_advisory_xact_lock(2026110301);

-- name: CountGiftSkus :one
SELECT count(DISTINCT gift_sku_id)::int FROM gift_rules WHERE ends_at > now() AND gift_sku_id <> sqlc.arg(gift_sku_id);
