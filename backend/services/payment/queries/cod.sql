-- B7.4 PR B: the carriers' COD statements. 0 rows: the carrier sent this statement_ref before.
-- name: InsertCODSettlement :execrows
INSERT INTO cod_settlements (id, carrier, statement_ref, period_start, period_end, total_amount)
VALUES (sqlc.arg(id), sqlc.arg(carrier), sqlc.arg(statement_ref), sqlc.arg(period_start)::text::date, sqlc.arg(period_end)::text::date, sqlc.arg(total_amount))
ON CONFLICT (carrier, statement_ref) DO NOTHING;

-- The statement sent before, with its lines, to compare with the one that came again.
-- name: CODSettlementByRef :one
SELECT s.id, s.period_start::text AS period_start, s.period_end::text AS period_end, s.total_amount,
       array_agg(l.order_id ORDER BY l.order_id)::uuid[] AS order_ids, array_agg(l.amount ORDER BY l.order_id)::bigint[] AS amounts
FROM cod_settlements s JOIN cod_settlement_lines l ON l.settlement_id = s.id
WHERE s.carrier = sqlc.arg(carrier) AND s.statement_ref = sqlc.arg(statement_ref) GROUP BY s.id;

-- Locked in order_id order, so two statements with orders in common cannot wait for each other.
-- name: LockCODPayments :many
SELECT id, order_id, status, amount FROM payments
WHERE order_id = ANY(sqlc.arg(order_ids)::uuid[]) AND method = 'COD' AND attempt_no = 1 ORDER BY order_id FOR UPDATE;

-- name: InsertCODLines :exec
INSERT INTO cod_settlement_lines (settlement_id, order_id, amount) SELECT sqlc.arg(settlement_id), unnest(sqlc.arg(order_ids)::uuid[]), unnest(sqlc.arg(amounts)::bigint[]);

-- A statement of its own after the locks: it sees the lines other statements committed meanwhile.
-- name: SettledCOD :many
SELECT order_id, sum(amount)::bigint AS settled FROM cod_settlement_lines WHERE order_id = ANY(sqlc.arg(order_ids)::uuid[]) GROUP BY order_id;

-- name: CollectCOD :exec
UPDATE payments SET status = 'COD_COLLECTED', succeeded_at = now(), version = version + 1, updated_at = now()
WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND status = 'PENDING_COD';
