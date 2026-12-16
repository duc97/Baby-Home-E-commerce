-- docs/database-design.html §6.4 is the source of truth: change both in the same PR.

-- Mỗi lần ghi là một dòng mới, không bao giờ sửa hay xoá: bảng này vừa là lịch sử vừa là nhật ký (ai, khi nào, vì sao).
CREATE TABLE config_versions (
  scope_id       text        NOT NULL CONSTRAINT config_versions_scope_format CHECK (scope_id ~ '^[a-z0-9][a-z0-9_-]{0,62}$'),
  version        bigint      NOT NULL CHECK (version >= 1),      -- 1, 2, 3...: chỉ tăng, rollback cũng là một version mới
  schema_version int         NOT NULL CHECK (schema_version >= 1), -- hình dạng của payload; chỉ được thêm trường (có mặc định)
  -- JSON object, service giới hạn 256 KiB thô; CHECK này rộng hơn vì jsonb in ra có thêm khoảng trắng (lưới cuối)
  payload        jsonb       NOT NULL CHECK (jsonb_typeof(payload) = 'object') CONSTRAINT config_versions_payload_size CHECK (octet_length(payload::text) <= 1048576),
  comment        text        NOT NULL DEFAULT '' CHECK (length(comment) <= 500),
  created_by     uuid        NOT NULL,                           -- tham chiếu mềm sang user (tài khoản quản trị)
  created_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (scope_id, version)
);

-- Con trỏ tới version hiện hành. Ghi là UPDATE ... WHERE version = <version người sửa đã đọc> (CAS), nên hai người
-- ghi cùng lúc thì một người thắng và người kia nhận VERSION_CONFLICT, không phải lỗi 500.
CREATE TABLE config_heads (
  scope_id   text        PRIMARY KEY CONSTRAINT config_heads_scope_format CHECK (scope_id ~ '^[a-z0-9][a-z0-9_-]{0,62}$'),
  version    bigint      NOT NULL CHECK (version >= 1),
  updated_at timestamptz NOT NULL DEFAULT now(),
  -- kiểm tra lúc commit: UPDATE con trỏ chạy trước INSERT version trong cùng transaction
  CONSTRAINT config_heads_version_fk FOREIGN KEY (scope_id, version) REFERENCES config_versions (scope_id, version) DEFERRABLE INITIALLY DEFERRED
);

-- Trạng thái MỚI NHẤT thiết bị báo (upsert, không phải hàng đợi): "đã lưu" khác "đã áp dụng".
CREATE TABLE config_applied (
  device_id   text        NOT NULL CONSTRAINT config_applied_device_format CHECK (device_id ~ '^[a-z0-9][a-z0-9_-]{0,62}$'),
  scope_id    text        NOT NULL,
  version     bigint      NOT NULL,
  schema_max  int         NOT NULL CHECK (schema_max >= 1),      -- schema_version cao nhất bản build của thiết bị hiểu
  status      text        NOT NULL CHECK (status IN ('applied','rejected','pending_restart')),
  error       text        NOT NULL DEFAULT '' CHECK (length(error) <= 500),
  reported_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (device_id, scope_id),
  CONSTRAINT config_applied_version_fk FOREIGN KEY (scope_id, version) REFERENCES config_versions (scope_id, version)
);
CREATE INDEX config_applied_scope_idx ON config_applied (scope_id, device_id);

-- Thông tin đăng nhập của thiết bị, MỖI thiết bị một cái, gắn với ĐÚNG MỘT scope. Chỉ giữ SHA-256 của token (32 byte ngẫu nhiên,
-- nên không cần hash chậm); token chỉ hiện một lần lúc đăng ký. Thu hồi = đặt revoked_at, không xoá (còn dấu vết).
CREATE TABLE config_devices (
  device_id  text        PRIMARY KEY CONSTRAINT config_devices_device_format CHECK (device_id ~ '^[a-z0-9][a-z0-9_-]{0,62}$'),
  scope_id   text        NOT NULL CONSTRAINT config_devices_scope_format CHECK (scope_id ~ '^[a-z0-9][a-z0-9_-]{0,62}$'),
  token_hash bytea       NOT NULL CONSTRAINT config_devices_token_hash_len CHECK (octet_length(token_hash) = 32),
  created_at timestamptz NOT NULL DEFAULT now(),
  revoked_at timestamptz
);
CREATE INDEX config_devices_scope_idx ON config_devices (scope_id, device_id);
