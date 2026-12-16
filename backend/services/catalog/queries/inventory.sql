-- Atomic inventory (B2.7, database-design.html §2.4). Every write op starts with ONE statement
-- locking its inventory rows ORDER BY sku_id (LockInventory / LockOrderInventory /
-- LockAllocatedInventory) and only then touches reservations or lots: the ordering is what
-- keeps two ops sharing SKUs from deadlocking. "Today" is the Vietnam date everywhere: the
-- server runs in UTC, so current_date would sell lots expiring today for seven more hours.

-- name: GetDefaultWarehouse :one
SELECT id FROM warehouses WHERE is_default;

-- name: GetStockSkus :many
-- A requested SKU with its combo components (none for a plain SKU). Sellable = the SKU and its
-- product are both active, as in GetSkuPricing.
SELECT s.id AS sku_id, s.is_bundle,
       (s.is_active AND p.status = 'ACTIVE')::bool                AS sellable,
       bc.component_sku_id,
       COALESCE(bc.qty, 0)::int                                   AS component_qty,
       COALESCE(c.is_bundle, false)::bool                         AS component_is_bundle,
       COALESCE(c.is_active AND cp.status = 'ACTIVE', false)::bool AS component_sellable
FROM skus s
JOIN products p ON p.id = s.product_id
LEFT JOIN bundle_components bc ON bc.bundle_sku_id = s.id AND s.is_bundle
LEFT JOIN skus c ON c.id = bc.component_sku_id
LEFT JOIN products cp ON cp.id = c.product_id
WHERE s.id = ANY(sqlc.arg(sku_ids)::uuid[]);

-- name: LockInventory :many
SELECT sku_id FROM inventory
WHERE warehouse_id = sqlc.arg(warehouse_id) AND sku_id = ANY(sqlc.arg(sku_ids)::uuid[])
ORDER BY sku_id FOR UPDATE;

-- name: ReserveStock :one
-- New reservation, or revive a RELEASED one (ON CONFLICT DO NOTHING would report success
-- without holding anything); HELD/COMMITTED stay as they are. touched = rows created or
-- revived, reserved = inventory rows that had the stock.
WITH req AS (
  SELECT unnest(sqlc.arg(sku_ids)::uuid[]) AS sku_id, unnest(sqlc.arg(qtys)::int[]) AS qty -- same length: zipped
), res AS (
  INSERT INTO stock_reservations (order_id, sku_id, warehouse_id, qty, status, expires_at)
  SELECT sqlc.arg(order_id)::uuid, sku_id, sqlc.arg(warehouse_id)::uuid, qty, 'HELD', now() + interval '20 minutes' FROM req
  ON CONFLICT (order_id, sku_id) DO UPDATE
    SET status = 'HELD', qty = EXCLUDED.qty, expires_at = EXCLUDED.expires_at, updated_at = now()
    WHERE stock_reservations.status = 'RELEASED'
  RETURNING sku_id, qty
), upd AS (
  UPDATE inventory i SET reserved = i.reserved + r.qty, updated_at = now()
  FROM res r
  -- Available = unexpired lots - reserved: expired stock cannot be sold (Commit would fail). The lots
  -- need no lock of their own: they only change under the inventory row lock this transaction holds.
  WHERE i.warehouse_id = sqlc.arg(warehouse_id) AND i.sku_id = r.sku_id
    AND (SELECT COALESCE(sum(l.on_hand), 0) FROM inventory_lots l
         WHERE l.warehouse_id = i.warehouse_id AND l.sku_id = i.sku_id
           AND (l.expires_on IS NULL OR l.expires_on > (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date)) - i.reserved >= r.qty
  RETURNING i.sku_id
)
SELECT (SELECT count(*) FROM res)::bigint AS touched, (SELECT count(*) FROM upd)::bigint AS reserved;

-- name: OrderReservations :many
SELECT sku_id, qty FROM stock_reservations WHERE order_id = sqlc.arg(order_id) AND status <> 'RELEASED';

-- name: LockOrderInventory :many
SELECT i.sku_id FROM inventory i
WHERE (i.warehouse_id, i.sku_id) IN (SELECT warehouse_id, sku_id FROM stock_reservations WHERE order_id = sqlc.arg(order_id))
ORDER BY i.sku_id FOR UPDATE OF i;

-- name: ReleaseReservations :exec
WITH r AS (
  UPDATE stock_reservations SET status = 'RELEASED', updated_at = now()
  WHERE order_id = sqlc.arg(order_id) AND status = 'HELD'
  RETURNING sku_id, warehouse_id, qty
)
UPDATE inventory i SET reserved = i.reserved - r.qty, updated_at = now()
FROM r WHERE i.warehouse_id = r.warehouse_id AND i.sku_id = r.sku_id;

-- name: CommitReservations :many
WITH c AS (
  UPDATE stock_reservations SET status = 'COMMITTED', updated_at = now()
  WHERE order_id = sqlc.arg(order_id) AND status = 'HELD'
  RETURNING sku_id, warehouse_id, qty
)
UPDATE inventory i SET reserved = i.reserved - c.qty, on_hand = i.on_hand - c.qty, updated_at = now()
FROM c WHERE i.warehouse_id = c.warehouse_id AND i.sku_id = c.sku_id
RETURNING i.warehouse_id, i.sku_id, c.qty;

-- name: ReservationStatuses :many
SELECT DISTINCT status FROM stock_reservations WHERE order_id = sqlc.arg(order_id);

-- name: LockFefoLots :many
-- Allocatable lots of one SKU, earliest expiry first, no-expiry last. Expired ones are never listed.
SELECT id, on_hand FROM inventory_lots
WHERE warehouse_id = sqlc.arg(warehouse_id) AND sku_id = sqlc.arg(sku_id) AND on_hand > 0
  AND (expires_on IS NULL OR expires_on > (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date)
ORDER BY expires_on NULLS LAST, received_at, id FOR UPDATE;

-- name: AddLotOnHand :exec
UPDATE inventory_lots SET on_hand = on_hand + sqlc.arg(delta) WHERE id = sqlc.arg(id);

-- name: AddInventoryOnHand :exec
UPDATE inventory SET on_hand = on_hand + sqlc.arg(delta), updated_at = now()
WHERE warehouse_id = sqlc.arg(warehouse_id) AND sku_id = sqlc.arg(sku_id);

-- name: InsertLotAllocation :exec
INSERT INTO lot_allocations (order_id, lot_id, qty) VALUES (sqlc.arg(order_id), sqlc.arg(lot_id), sqlc.arg(qty));

-- name: InsertMovement :one
-- inserted = false: this exact movement exists already (the once-key). ON CONFLICT DO NOTHING
-- needs no UPDATE privilege, which catalog_app does not have on this append-only table.
WITH m AS (
  INSERT INTO inventory_movements (id, warehouse_id, sku_id, lot_id, delta, reason, ref_id, note, created_by)
  VALUES (sqlc.arg(id), sqlc.arg(warehouse_id), sqlc.arg(sku_id), sqlc.arg(lot_id), sqlc.arg(delta), sqlc.arg(reason), sqlc.arg(ref_id), sqlc.narg(note), sqlc.narg(created_by))
  ON CONFLICT ON CONSTRAINT inventory_movements_once_key DO NOTHING
  RETURNING id
)
SELECT EXISTS (SELECT 1 FROM m)::bool AS inserted;

-- name: LockAllocatedInventory :many
SELECT i.sku_id FROM inventory i
WHERE (i.warehouse_id, i.sku_id) IN (
  SELECT l.warehouse_id, l.sku_id FROM lot_allocations a JOIN inventory_lots l ON l.id = a.lot_id WHERE a.order_id = sqlc.arg(order_id))
ORDER BY i.sku_id FOR UPDATE OF i;

-- name: LockAllocatedLots :many
SELECT a.lot_id, a.qty, l.warehouse_id, l.sku_id,
       (l.expires_on IS NOT NULL AND l.expires_on <= (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date)::bool AS expired
FROM lot_allocations a JOIN inventory_lots l ON l.id = a.lot_id
WHERE a.order_id = sqlc.arg(order_id)
ORDER BY a.lot_id FOR UPDATE OF l;

-- name: LotOrders :many
SELECT order_id, qty FROM lot_allocations WHERE lot_id = sqlc.arg(lot_id) ORDER BY created_at, order_id;

-- name: StaleHeldOrders :many
SELECT order_id FROM stock_reservations
WHERE status = 'HELD' AND expires_at < now() - make_interval(secs => sqlc.arg(grace_seconds)::float8)
GROUP BY order_id ORDER BY min(expires_at), order_id LIMIT 500; -- oldest first: orders that keep failing sit at the front, so any run's progress is up to the 500 oldest

-- name: ExpiredLots :many
SELECT id, warehouse_id, sku_id FROM inventory_lots
WHERE on_hand > 0 AND expires_on <= (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date
ORDER BY expires_on DESC, id LIMIT 500; -- newest expiry first: lots stuck behind a reservation are old, new ones are not starved

-- name: LockInventoryRow :one
SELECT on_hand, reserved FROM inventory
WHERE warehouse_id = sqlc.arg(warehouse_id) AND sku_id = sqlc.arg(sku_id) FOR UPDATE;

-- name: LockExpiredLot :one
-- on_hand of the lot if it is (still) expired, else no row.
SELECT on_hand FROM inventory_lots
WHERE id = sqlc.arg(id) AND expires_on <= (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date FOR UPDATE;

-- name: ReservedMismatches :many
SELECT i.warehouse_id, i.sku_id, i.reserved::bigint AS actual, COALESCE(sum(r.qty), 0)::bigint AS expected
FROM inventory i
LEFT JOIN stock_reservations r ON r.warehouse_id = i.warehouse_id AND r.sku_id = i.sku_id AND r.status = 'HELD'
GROUP BY i.warehouse_id, i.sku_id, i.reserved
HAVING i.reserved <> COALESCE(sum(r.qty), 0);

-- name: OnHandMismatches :many
SELECT i.warehouse_id, i.sku_id, i.on_hand::bigint AS actual, COALESCE(sum(l.on_hand), 0)::bigint AS expected
FROM inventory i
LEFT JOIN inventory_lots l ON l.warehouse_id = i.warehouse_id AND l.sku_id = i.sku_id
GROUP BY i.warehouse_id, i.sku_id, i.on_hand
HAVING i.on_hand <> COALESCE(sum(l.on_hand), 0);

-- name: GetAvailability :many
-- Units that can be bought now per requested SKU, capped at 99 (the most one line may hold): a
-- plain SKU's own unexpired lots minus reserved, a combo's scarcest component (the SKU and its
-- product must be sellable too; no sellable component, or no components, = 0). The lot-expiry predicate is ReserveStock's; the test in
-- inventory_test.go ties the two together.
WITH units AS (
  SELECT s.id AS sku_id,
         CASE WHEN s.is_bundle THEN bc.component_sku_id ELSE s.id END AS unit_id,
         CASE WHEN s.is_bundle THEN bc.qty ELSE 1 END                 AS unit_qty,
         (s.is_active AND sp.status = 'ACTIVE')                       AS sellable
  FROM skus s
  JOIN products sp ON sp.id = s.product_id
  LEFT JOIN bundle_components bc ON bc.bundle_sku_id = s.id AND s.is_bundle
  WHERE s.id = ANY(sqlc.arg(sku_ids)::uuid[])
)
SELECT u.sku_id,
       LEAST(99, COALESCE(min(CASE WHEN u.sellable AND c.is_active AND cp.status = 'ACTIVE' THEN
         GREATEST(0, COALESCE((SELECT sum(l.on_hand) FROM inventory_lots l
                               WHERE l.warehouse_id = i.warehouse_id AND l.sku_id = i.sku_id
                                 AND (l.expires_on IS NULL OR l.expires_on > (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date)), 0)
                    - COALESCE(i.reserved, 0)) / u.unit_qty
         ELSE 0 END), 0))::int AS available
FROM units u
LEFT JOIN skus c ON c.id = u.unit_id
LEFT JOIN products cp ON cp.id = c.product_id
LEFT JOIN inventory i ON i.warehouse_id = (SELECT id FROM warehouses WHERE is_default) AND i.sku_id = c.id
GROUP BY u.sku_id;
