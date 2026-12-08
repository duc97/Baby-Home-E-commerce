-- B11.2 verdict, read-only (loadtest.sh sets default_transaction_read_only). One line per check: "name|t" or "name|f".
-- Assumes a quiet stack: no reservation on the two SKUs before the run (stock = on_hand - reserved) and no other shopper buying them.
-- Variables: sale, sku1 (the buyers' item), sku2 (the greedy shoppers'), stock1/stock2 (available stock before the run).
\connect order
SELECT coalesce(sum(oi.qty), 0) AS u1 FROM order_items oi JOIN orders o ON o.id = oi.order_id
 WHERE oi.flash_sale_id = :'sale' AND oi.sku_id = :'sku1' AND o.status <> 'CANCELLED' \gset
SELECT coalesce(sum(oi.qty), 0) AS u2 FROM order_items oi JOIN orders o ON o.id = oi.order_id
 WHERE oi.flash_sale_id = :'sale' AND oi.sku_id = :'sku2' AND o.status <> 'CANCELLED' \gset
SELECT 'the buyers item sold out: sold = quota', sold = quota FROM flash_sale_items WHERE flash_sale_id = :'sale' AND sku_id = :'sku1';
SELECT 'sold = units in orders that are not cancelled, ' || sku_id, sold = CASE WHEN sku_id = :'sku1' THEN :u1 ELSE :u2 END FROM flash_sale_items WHERE flash_sale_id = :'sale';
SELECT 'sold = what the shoppers bought, ' || i.sku_id, i.sold = (SELECT coalesce(sum(p.qty), 0) FROM flash_sale_purchases p WHERE p.flash_sale_id = i.flash_sale_id AND p.sku_id = i.sku_id)
  FROM flash_sale_items i WHERE i.flash_sale_id = :'sale';
SELECT 'nobody above the per-shopper limit', NOT EXISTS (SELECT 1 FROM flash_sale_purchases p JOIN flash_sale_items i USING (flash_sale_id, sku_id) WHERE p.flash_sale_id = :'sale' AND p.qty > i.per_user_limit);
SELECT 'no line at the sale price without the sale', NOT EXISTS (SELECT 1 FROM order_items oi JOIN flash_sale_items i ON i.sku_id = oi.sku_id AND i.flash_sale_id = :'sale' WHERE oi.flash_sale_id IS NULL AND oi.unit_price = i.sale_price);
SELECT 'every order of the sale is CONFIRMED (COD)', NOT EXISTS (SELECT 1 FROM orders o JOIN order_items oi ON oi.order_id = o.id WHERE oi.flash_sale_id = :'sale' AND o.status <> 'CONFIRMED');
SELECT 'order.flash_sale_ended written once and sent', count(*) = 1 AND coalesce(bool_and(sent_at IS NOT NULL), false) FROM outbox WHERE aggregate_id = :'sale' AND event_type = 'order.flash_sale_ended';
\connect catalog
SELECT 'on_hand fell by the units sold, ' || v.sku, (SELECT coalesce(sum(on_hand), 0) FROM inventory WHERE sku_id = v.sku::uuid) = v.stock::bigint - v.units::bigint
  FROM (VALUES (:'sku1', :'stock1', :'u1'), (:'sku2', :'stock2', :'u2')) v(sku, stock, units);
SELECT 'no stock left reserved or held', NOT EXISTS (SELECT 1 FROM inventory WHERE sku_id IN (:'sku1', :'sku2') AND reserved <> 0)
  AND NOT EXISTS (SELECT 1 FROM stock_reservations WHERE sku_id IN (:'sku1', :'sku2') AND status = 'HELD');
SELECT 'the sold-out item shows its regular price again', NOT EXISTS (SELECT 1 FROM sku_price_schedules WHERE source_ref = :'sale' AND sku_id = :'sku1' AND ends_at > now());
