-- Shared infrastructure tables (outbox, idempotent consumers, audit) — verbatim from
-- docs/database-design.html §1.1, the source of truth: change both in the same PR.

-- Transactional outbox (backend-plan.html §5.4): ghi cùng transaction với dữ liệu nghiệp vụ
CREATE TABLE outbox (
  id             uuid PRIMARY KEY,               -- UUIDv7 = event_id, dùng luôn làm Nats-Msg-Id
  aggregate_type text        NOT NULL,           -- 'order', 'payment', ...
  aggregate_id   uuid        NOT NULL,
  event_type     text        NOT NULL,           -- 'order.confirmed'
  payload        bytea       NOT NULL,           -- Protobuf theo backend/libs/proto/events
  headers        jsonb       NOT NULL DEFAULT '{}', -- trace context, request_id
  created_at     timestamptz NOT NULL DEFAULT now(),
  sent_at        timestamptz
) WITH (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.05);
-- Relay chỉ đọc dòng chưa gửi — partial index nhỏ, không phình theo lịch sử
CREATE INDEX outbox_unsent_idx ON outbox (id) WHERE sent_at IS NULL;
-- Job dọn dòng đã gửi quá 7 ngày
CREATE INDEX outbox_sent_idx ON outbox (sent_at) WHERE sent_at IS NOT NULL;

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

-- Nhật ký thao tác quản trị: ai đổi gì, lúc nào, trước/sau ra sao — chỉ ghi thêm (§1 Quyền)
CREATE TABLE admin_audit_log (
  id            uuid PRIMARY KEY,
  actor_user_id uuid        NOT NULL,            -- tham chiếu mềm sang user
  action        text        NOT NULL,            -- 'sku.price.update', 'voucher.create', 'role.revoke'
  entity_type   text        NOT NULL,
  entity_id     text        NOT NULL,
  before        jsonb,
  after         jsonb,
  request_id    text,                            -- nối sang log/trace (backend-plan.html §8.1)
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX admin_audit_log_entity_idx ON admin_audit_log (entity_type, entity_id, created_at DESC);
CREATE INDEX admin_audit_log_actor_idx  ON admin_audit_log (actor_user_id, created_at DESC);
