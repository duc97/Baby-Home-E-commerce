-- The shared infrastructure tables config needs (docs/database-design.html §1.1, the source of truth: change both in the same PR):
-- the outbox (config.changed) and the admin audit log. No processed_events or failed_events: config consumes no events.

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
