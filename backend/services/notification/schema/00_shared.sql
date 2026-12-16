-- The shared infrastructure tables notification needs (docs/database-design.html §1.1, the source of truth: change both in the same PR).
-- No outbox: notification publishes no events; no admin_audit_log: it has no staff API.

-- Chống xử lý trùng phía consumer (backend-plan.html §5.3)
CREATE TABLE processed_events (
  consumer     text        NOT NULL,             -- 'cart.order-confirmed'
  event_id     uuid        NOT NULL,
  processed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (consumer, event_id)
) WITH (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.05);
CREATE INDEX processed_events_processed_at_idx ON processed_events (processed_at);   -- job dọn quá 14 ngày

-- Event xử lý thất bại quá số lần cho phép — JetStream không có dead-letter queue sẵn (§8)
CREATE TABLE failed_events (
  id           uuid PRIMARY KEY,
  consumer     text        NOT NULL,
  event_id     uuid        NOT NULL,
  event_type   text        NOT NULL,
  payload      bytea       NOT NULL,
  last_error   text        NOT NULL,
  attempts     int         NOT NULL,
  failed_at    timestamptz NOT NULL DEFAULT now(),
  resolved_at  timestamptz,
  UNIQUE (consumer, event_id)
);
CREATE INDEX failed_events_open_idx ON failed_events (failed_at) WHERE resolved_at IS NULL;
