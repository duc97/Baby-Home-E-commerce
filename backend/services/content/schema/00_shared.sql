-- The shared infrastructure table content needs (docs/database-design.html §1.1, the source of truth: change both in the same PR).
-- No outbox or consumers here: content neither publishes nor listens to events.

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
