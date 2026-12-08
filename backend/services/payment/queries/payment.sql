-- Idempotent per order (attempt 1 only until B7.4's retries): a second call changes nothing and the caller
-- reads the row back.
-- name: InsertPayment :exec
-- An online payment's provider_txn_ref is its id without dashes (VNPay's vnp_TxnRef).
INSERT INTO payments (id, order_id, method, status, amount, expires_at, provider_txn_ref)
VALUES (sqlc.arg(id), sqlc.arg(order_id), sqlc.arg(method), sqlc.arg(status), sqlc.arg(amount), sqlc.arg(expires_at),
        CASE WHEN sqlc.arg(method)::text <> 'COD' THEN replace(sqlc.arg(id)::uuid::text, '-', '') END)
ON CONFLICT (order_id, attempt_no) DO NOTHING;

-- name: GetOrderPayment :one
SELECT id, order_id, method, status, amount FROM payments WHERE order_id = sqlc.arg(order_id) ORDER BY attempt_no DESC LIMIT 1;

-- A result for a payment still open, or one that ran out of time (money may arrive late: it is recorded and
-- order refunds it), or after a failure that turned out to be a mistake; a failure only ends a payment still open. 0 rows: the result came
-- before, or the payment does not exist. The gateway's own transaction number and date are kept for its later calls.
-- name: SettlePayment :one
UPDATE payments SET status = sqlc.arg(status)::text, succeeded_at = CASE WHEN sqlc.arg(status)::text = 'SUCCEEDED' THEN now() END,
                    provider_transaction_no = COALESCE(sqlc.narg(transaction_no), provider_transaction_no), version = version + 1, updated_at = now()
WHERE id = sqlc.arg(id) AND CASE WHEN sqlc.arg(status)::text = 'SUCCEEDED' THEN status IN ('PENDING', 'EXPIRED', 'FAILED') ELSE status = 'PENDING' END
RETURNING order_id, amount;

-- The payment a gateway's callback is about; locked so callbacks, the expiry of its order and a sandbox result take turns.
-- name: LockPaymentByRef :one
SELECT id, amount FROM payments WHERE method = sqlc.arg(method) AND provider_txn_ref = sqlc.arg(ref) FOR UPDATE;

-- Every callback is kept as evidence; only one with a good signature can be a duplicate. 0 rows: it was received before.
-- name: InsertCallback :execrows
INSERT INTO provider_callbacks (id, provider, dedup_key, payment_id, payload, signature_valid, amount_matches, processed_at)
VALUES (sqlc.arg(id), sqlc.arg(provider), sqlc.arg(dedup_key), sqlc.narg(payment_id), sqlc.arg(payload), true, sqlc.narg(amount_matches), now())
ON CONFLICT (provider, dedup_key) WHERE signature_valid DO NOTHING;

-- A callback that is not the gateway's: kept as evidence, but at most 30 a minute (the payload cut to 512 bytes by the
-- caller) so that nobody can fill the table; nothing purges them until B7.3 (the runtime role cannot DELETE).
-- name: InsertRejectedCallback :exec
INSERT INTO provider_callbacks (id, provider, dedup_key, payload, signature_valid)
SELECT sqlc.arg(id), sqlc.arg(provider), '', sqlc.arg(payload), false
WHERE (SELECT count(*) FROM provider_callbacks WHERE NOT signature_valid AND received_at > now() - interval '1 minute') < 30;

-- The order was cancelled: what is still open can never be paid or collected.
-- name: CloseOrderPayments :exec
UPDATE payments SET status = CASE status WHEN 'PENDING' THEN 'EXPIRED' ELSE 'COD_FAILED' END, version = version + 1, updated_at = now()
WHERE order_id = sqlc.arg(order_id) AND status IN ('PENDING', 'PENDING_COD');

-- name: PaidPaymentOfOrder :one
SELECT id FROM payments WHERE order_id = sqlc.arg(order_id) AND status = 'SUCCEEDED';

-- name: LockPayment :one
SELECT order_id, status, amount FROM payments WHERE id = sqlc.arg(id) FOR UPDATE;

-- The idempotency key is derived from the payment id: one full refund per payment, however often it is asked.
-- name: InsertRefund :execrows
INSERT INTO refunds (id, payment_id, amount, status, reason, idempotency_key, completed_at)
VALUES (sqlc.arg(id), sqlc.arg(payment_id), sqlc.arg(amount), 'SUCCEEDED', sqlc.arg(reason), sqlc.arg(idempotency_key), now())
ON CONFLICT (idempotency_key) DO NOTHING;

-- name: AddRefunded :exec
UPDATE payments SET refunded_total = refunded_total + sqlc.arg(amount)::bigint, version = version + 1, updated_at = now() WHERE id = sqlc.arg(id);
