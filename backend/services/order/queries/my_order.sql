-- The shopper's own orders. Every read is filtered by user_id, so another shopper's order is as unknown as a wrong id.
-- One order: id set; the list: keyset on (placed_at, id), newest first (orders_user_placed_idx bounds the scan).
-- name: MyOrders :many
SELECT o.id, o.order_number, o.status, o.payment_method, o.subtotal, o.voucher_discount, o.points_discount, o.total,
       o.placed_at, o.delivered_at, o.cancelled_at, o.cancel_reason, o.ship_recipient_name, o.ship_phone_e164, o.ship_address_text,
       s.carrier AS "carrier?", s.tracking_code AS "tracking_code?", s.status AS "shipment_status?"
FROM orders o LEFT JOIN shipments s ON s.order_id = o.id AND s.status <> 'CANCELLED'
WHERE o.user_id = sqlc.arg(user_id)::uuid
  AND (sqlc.narg(id)::uuid IS NULL OR o.id = sqlc.narg(id)::uuid)
  AND (sqlc.narg(after_at)::timestamptz IS NULL OR (o.placed_at, o.id) < (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY o.placed_at DESC, o.id DESC LIMIT sqlc.arg(max_rows);

-- name: OrderItemsOf :many
SELECT order_id, sku_id, product_id, product_name, variant_label, unit_price, qty, is_gift, line_voucher_discount, line_points_discount
FROM order_items WHERE order_id = ANY(sqlc.arg(order_ids)::uuid[]) ORDER BY order_id, line_no;

-- B8.2. What notification needs to tell the shopper about the order, asked when it sends.
-- name: OrderNotice :one
SELECT user_id, order_number, status, locale, total FROM orders WHERE id = sqlc.arg(id);

-- B7.5. Whether the user may review the product: their order, delivered at most 90 days ago, with a line of it that was bought.
-- name: PurchasedLine :one
SELECT 1::int FROM orders o JOIN order_items i ON i.order_id = o.id
WHERE o.id = sqlc.arg(order_id) AND o.user_id = sqlc.arg(user_id)::uuid AND o.status = 'DELIVERED'
  AND o.delivered_at > now() - interval '90 days' AND i.product_id = sqlc.arg(product_id) AND NOT i.is_gift
LIMIT 1;
