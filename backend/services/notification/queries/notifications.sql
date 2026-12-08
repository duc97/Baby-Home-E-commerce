-- One row per message to send (B8.2). The consumer only inserts; the sender takes a row with a lease, sends outside any
-- transaction, then writes the result, fenced by the number of claims it saw.

-- A repeat of an event is a no-op: the unique key is (event_id, template_key, channel).
-- name: EnqueueNotification :exec
INSERT INTO notifications (id, event_id, order_id, template_key, channel, params, status, last_error)
VALUES (sqlc.arg(id), sqlc.arg(event_id), sqlc.arg(order_id), sqlc.arg(template_key), 'ZNS', sqlc.arg(params), sqlc.arg(status)::text, sqlc.narg(code)::text)
ON CONFLICT (event_id, template_key, channel) DO NOTHING;

-- The most overdue row, locked only for this statement: its lease (next_attempt_at) keeps other senders off while this one
-- works, and a crashed sender's row is taken again when the lease ends.
-- name: ClaimNotification :one
UPDATE notifications SET claims = claims + 1, next_attempt_at = now() + make_interval(secs => sqlc.arg(lease_secs)::int)
WHERE id = (SELECT n.id FROM notifications n WHERE n.status IN ('QUEUED','FAILED') AND n.next_attempt_at <= now()
            ORDER BY n.next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING id, order_id, template_key, params, attempts, claims, created_at;

-- 0 rows: another sender took the row after this one's lease ended, and its result stands.
-- name: FinishNotification :execrows
UPDATE notifications SET status = sqlc.arg(status)::text, last_error = sqlc.narg(code)::text, provider_message_id = sqlc.narg(provider_id)::text,
  attempts = attempts + sqlc.arg(count_attempt)::int, next_attempt_at = now() + make_interval(secs => sqlc.arg(delay_secs)::int),
  sent_at = CASE WHEN sqlc.arg(status)::text = 'SENT' THEN now() END
WHERE id = sqlc.arg(id) AND claims = sqlc.arg(claims);
