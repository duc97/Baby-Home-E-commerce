-- Raw pricing inputs at instant `at`; the rule (schedule in effect, else regular price)
-- lives in service.GetPrices. The EXCLUDE constraint on sku_price_schedules guarantees at
-- most one schedule in effect per SKU, so LIMIT 1 never hides a second one.
-- sqlc does not infer that LEFT JOIN LATERAL columns can be NULL (it would generate int64
-- and time.Time, and scanning a SKU without schedules would fail at runtime), so absence is
-- an explicit flag and the value is COALESCEd to a placeholder that is never read.
-- name: GetSkuPricing :many
SELECT s.id, s.product_id, s.price, s.compare_at_price, s.is_active,
       (p.status = 'ACTIVE')::bool                    AS product_active,
       p.promotion_restricted,
       (cur.price IS NOT NULL)::bool                  AS has_schedule,
       COALESCE(cur.price, 0)::bigint                 AS schedule_price,
       COALESCE(cur.source, '')::text                 AS schedule_source,
       COALESCE(cur.source_ref::text, '')::text       AS schedule_source_ref,
       COALESCE(cur.ends_at, 'epoch')::timestamptz    AS schedule_ends_at,
       (nxt.starts_at IS NOT NULL)::bool              AS has_next_schedule,
       COALESCE(nxt.starts_at, 'epoch')::timestamptz  AS next_schedule_starts_at
FROM skus s
JOIN products p ON p.id = s.product_id
LEFT JOIN LATERAL (
  SELECT ps.price, ps.source, ps.source_ref, ps.ends_at FROM sku_price_schedules ps
  WHERE ps.sku_id = s.id AND ps.starts_at <= sqlc.arg(at) AND ps.ends_at > sqlc.arg(at)
  LIMIT 1
) cur ON true
LEFT JOIN LATERAL (
  SELECT ps.starts_at FROM sku_price_schedules ps
  WHERE ps.sku_id = s.id AND ps.starts_at > sqlc.arg(at)
  ORDER BY ps.starts_at
  LIMIT 1
) nxt ON true
WHERE s.id = ANY(sqlc.arg(sku_ids)::uuid[]);
