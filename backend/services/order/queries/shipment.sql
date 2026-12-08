-- B7.4b. Read as a statement of its own after the order's row lock: one statement that waits for a lock keeps its first
-- snapshot for the rest of it, so a shipment committed meanwhile would be missed.
-- name: LiveShipmentOfOrder :one
SELECT id, carrier, tracking_code, cod_amount FROM shipments WHERE order_id = sqlc.arg(order_id) AND status <> 'CANCELLED';

-- name: InsertShipment :exec
INSERT INTO shipments (id, order_id, carrier, tracking_code, status, fee, cod_amount, weight_grams)
VALUES (sqlc.arg(id), sqlc.arg(order_id), sqlc.arg(carrier), sqlc.arg(tracking_code), 'CREATED', sqlc.arg(fee), sqlc.arg(cod_amount), sqlc.arg(weight_grams));

-- Without a lock: RecordShipmentEvent locks the order, then reads the shipment again.
-- name: LiveShipmentByTracking :one
SELECT id, order_id FROM shipments WHERE carrier = sqlc.arg(carrier) AND tracking_code = sqlc.arg(tracking_code) AND status <> 'CANCELLED';

-- name: LockShipment :one
SELECT s.status, s.last_event_at, o.confirmed_at FROM shipments s JOIN orders o ON o.id = s.order_id WHERE s.id = sqlc.arg(id) FOR UPDATE OF s;

-- name: InsertShipmentEvent :execrows
INSERT INTO shipment_events (id, shipment_id, carrier_event_key, status, raw, occurred_at)
VALUES (sqlc.arg(id), sqlc.arg(shipment_id), sqlc.arg(carrier_event_key), sqlc.arg(status), '{"source":"staff"}', sqlc.arg(occurred_at))
ON CONFLICT (shipment_id, carrier_event_key) DO NOTHING;

-- A late event (older than the last applied one) changes nothing; the same minute is applied, the later entry wins.
-- name: ApplyShipmentEvent :execrows
UPDATE shipments SET status = sqlc.arg(status), last_event_at = sqlc.arg(at), updated_at = now()
WHERE id = sqlc.arg(id) AND (last_event_at IS NULL OR last_event_at <= sqlc.arg(at));

-- B7.4d. The staff's order list: one status, newest first, keyset on (placed_at, id).
-- name: ListOrders :many
SELECT o.id, o.order_number, o.status, o.payment_method, o.total, o.placed_at, o.delivered_at,
       s.carrier AS "carrier?", s.status AS "shipment_status?"
FROM orders o LEFT JOIN shipments s ON s.order_id = o.id AND s.status <> 'CANCELLED'
WHERE o.status = sqlc.arg(status)
  AND (sqlc.narg(after_at)::timestamptz IS NULL OR (o.placed_at, o.id) < (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY o.placed_at DESC, o.id DESC LIMIT sqlc.arg(max_rows);

-- name: StaffOrder :one
SELECT o.id, o.order_number, o.status, o.payment_method, o.total, o.placed_at, o.delivered_at,
       o.ship_recipient_name, o.ship_phone_e164, o.ship_address_text,
       s.carrier AS "carrier?", s.tracking_code AS "tracking_code?", s.status AS "shipment_status?", s.cod_amount AS "cod_amount?"
FROM orders o LEFT JOIN shipments s ON s.order_id = o.id AND s.status <> 'CANCELLED'
WHERE o.id = sqlc.arg(id);

-- name: OrderHistory :many
SELECT from_status, to_status, actor, reason, created_at FROM order_status_history WHERE order_id = sqlc.arg(order_id) ORDER BY created_at, id;

-- B7.4 PR B. The orders a COD statement's waybills belong to (live waybills only).
-- name: CODOrdersByTracking :many
SELECT s.tracking_code, o.id, o.order_number, o.payment_method, o.status
FROM shipments s JOIN orders o ON o.id = s.order_id
WHERE s.carrier = sqlc.arg(carrier) AND s.tracking_code = ANY(sqlc.arg(tracking_codes)::text[]) AND s.status <> 'CANCELLED';

-- The COD orders the job checks for cash not collected: delivered more than 7 and less than 90 days ago.
-- name: DeliveredCODOrders :many
SELECT id, order_number FROM orders WHERE status = 'DELIVERED' AND payment_method = 'COD'
  AND delivered_at BETWEEN now() - interval '90 days' AND now() - interval '7 days'
ORDER BY delivered_at LIMIT 1001;
