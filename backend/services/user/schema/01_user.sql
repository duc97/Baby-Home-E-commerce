-- user schema — verbatim from docs/database-design.html §3, §3.1 and §3.2, the source of truth:
-- change both in the same PR. The tables hold the most personal data in the system (§10).
-- admin_divisions is loaded from the official catalog in production (backend-plan.html §13); dev
-- data is synthetic (backend/tools/userseed).

CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE users (
  id              uuid PRIMARY KEY,
  phone_e164      text UNIQUE,                     -- '+84912345678' — chuẩn hoá trước khi lưu; NULL sau khi xoá tài khoản
  email           citext UNIQUE,                   -- tuỳ chọn; citext: không phân biệt hoa thường
  full_name       text CHECK (length(full_name) <= 100),
  date_of_birth   date,
  province_code   text,                            -- FK sang admin_divisions ở §3.1
  parenting_stage text CHECK (parenting_stage IN ('PREGNANT','NEWBORN','TODDLER','PRESCHOOL','OTHER')),
  password_hash   text,                            -- argon2id; NULL = chỉ đăng nhập bằng OTP (mặc định)
  status          text NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE','LOCKED','DELETED')),
  deleted_at      timestamptz,
  version         int NOT NULL DEFAULT 0,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT users_deleted_check CHECK ((status = 'DELETED') = (deleted_at IS NOT NULL)),
  CONSTRAINT users_active_has_phone_check CHECK (status = 'DELETED' OR phone_e164 IS NOT NULL),
  -- Tài khoản đã xoá không còn giữ dữ liệu cá nhân nào (§10)
  CONSTRAINT users_deleted_scrubbed_check CHECK (status <> 'DELETED' OR (
    phone_e164 IS NULL AND email IS NULL AND full_name IS NULL AND date_of_birth IS NULL
    AND province_code IS NULL AND parenting_stage IS NULL AND password_hash IS NULL))
);

CREATE TABLE user_roles (
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role       text NOT NULL CHECK (role IN ('ADMIN','CONTENT_EDITOR','SUPPORT')),
  granted_by uuid NOT NULL REFERENCES users(id),
  granted_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, role)
);
-- Cấp/thu hồi quyền ghi vào admin_audit_log (§1.1) — xoá dòng ở đây không làm mất lịch sử

-- Hai người duyệt (admin-security-plan.html P3a): cấp/thu hồi ADMIN và mã đăng ký passkey là một YÊU CẦU của ADMIN A, chỉ chạy khi ADMIN B
-- khác duyệt (cả hai đều ký passkey). Chạy trong cùng transaction với lần duyệt; người duyệt luôn khác người yêu cầu (CHECK).
CREATE TABLE pending_admin_actions (
  id           uuid PRIMARY KEY,
  action       text NOT NULL CHECK (action IN ('role.grant','role.revoke','passkey.enroll_code')),
  target_user  uuid NOT NULL REFERENCES users(id),
  role         text CHECK (role IN ('ADMIN','CONTENT_EDITOR','SUPPORT')),
  requested_by uuid NOT NULL REFERENCES users(id),
  requested_at timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL DEFAULT now() + interval '24 hours',
  status       text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','EXECUTED','REJECTED')),
  decided_by   uuid REFERENCES users(id),
  decided_at   timestamptz,
  CONSTRAINT pending_admin_actions_distinct_people CHECK (decided_by IS NULL OR decided_by <> requested_by),
  CONSTRAINT pending_admin_actions_decided CHECK ((status = 'PENDING') = (decided_by IS NULL))
);
CREATE INDEX pending_admin_actions_pending_idx ON pending_admin_actions (requested_at) WHERE status = 'PENDING';

-- Passkey/WebAuthn — cách DUY NHẤT để tài khoản quản trị đăng nhập (backend-plan.html §2, B4.6b). Thu hồi vai trò CUỐI CÙNG của một người xoá hết passkey
-- của họ trong cùng transaction (audit passkey.revoke_all): cấp lại vai trò thì phải đăng ký passkey mới
CREATE TABLE webauthn_credentials (
  id            uuid PRIMARY KEY,
  user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  credential_id bytea NOT NULL UNIQUE,
  public_key    bytea NOT NULL,
  sign_count    bigint NOT NULL DEFAULT 0,
  backup_eligible boolean NOT NULL,                -- cờ BE lúc đăng ký: không bao giờ đổi — thư viện từ chối nếu lần đăng nhập sau khác (B4.6b)
  backup_state    boolean NOT NULL,                -- cờ BS: được đồng bộ qua iCloud/Google; cập nhật mỗi lần đăng nhập
  label         text CHECK (length(label) <= 60),
  created_at    timestamptz NOT NULL DEFAULT now(),
  last_used_at  timestamptz
);
CREATE INDEX webauthn_credentials_user_idx ON webauthn_credentials (user_id);

-- Refresh token xoay vòng theo "họ" (backend-plan.html §6.1): dùng lại token cũ → thu hồi cả family.
-- Có thể là bảng lớn nhất hệ thống (§11). parent_id KHÔNG có khoá ngoại: khoá ngoại tự tham chiếu làm job dọn
-- token hết hạn lỗi (token cha hết hạn trong khi token con còn sống — trường hợp bình thường). Đã tái hiện.
CREATE TABLE refresh_tokens (
  id          uuid PRIMARY KEY,
  family_id   uuid NOT NULL,                       -- mọi token sinh ra từ một lần đăng nhập
  user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash  bytea NOT NULL UNIQUE,               -- SHA-256 của token ngẫu nhiên 256-bit (đủ entropy, không cần argon2)
  parent_id   uuid,                                -- token mà nó thay thế — để điều tra, không phải khoá ngoại
  device_info text CHECK (length(device_info) <= 200),
  expires_at  timestamptz NOT NULL,
  used_at     timestamptz,                         -- đã được đổi lấy token mới
  revoked_at  timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now()
) WITH (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.05);
CREATE INDEX refresh_tokens_family_idx ON refresh_tokens (family_id);
CREATE INDEX refresh_tokens_user_active_idx ON refresh_tokens (user_id) WHERE revoked_at IS NULL;
CREATE INDEX refresh_tokens_expires_idx ON refresh_tokens (expires_at);
-- Dọn theo từng dòng, bằng expires_at (job hằng ngày của `user`, B4.3), theo lô để transaction ngắn:
-- DELETE FROM refresh_tokens WHERE ctid IN (
--   SELECT ctid FROM refresh_tokens WHERE expires_at < now() - interval '1 day' LIMIT 10000);
-- Không dọn theo họ: token cha hết hạn mà token con còn sống thì chỉ cha bị xoá; họ chết hẳn khi token cuối hết hạn
-- (tối đa 7 ngày sau lần đăng nhập). Dùng index refresh_tokens_expires_idx.

-- Hồ sơ bé: dữ liệu về trẻ em — tối thiểu hoá (backend-plan.html §6.3)
CREATE TABLE children (
  id          uuid PRIMARY KEY,
  user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  nickname    text NOT NULL CHECK (length(nickname) <= 40),  -- "Bé Sóc" — tên gọi ở nhà, không cần tên khai sinh
  birth_month date NOT NULL CHECK (birth_month = date_trunc('month', birth_month)::date),
  gender      text CHECK (gender IN ('FEMALE','MALE')),  -- tuỳ chọn
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX children_user_id_idx ON children (user_id);

CREATE TABLE addresses (
  id             uuid PRIMARY KEY,
  user_id        uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  label          text NOT NULL CHECK (length(label) <= 40),     -- "Nhà riêng", "Nhà ông bà ngoại"
  recipient_name text NOT NULL CHECK (length(recipient_name) <= 100),
  phone_e164     text NOT NULL,
  province_code  text NOT NULL,                    -- mô hình 2 cấp từ 1/7/2025: tỉnh → xã/phường
  ward_code      text NOT NULL,
  street_line    text NOT NULL CHECK (length(street_line) <= 200),  -- "Số 18, ngõ 24 Trần Duy Hưng"
  is_default     boolean NOT NULL DEFAULT false,
  -- Hằng số để FK ghép bắt được "mã tỉnh thật sự là một tỉnh" (§3.1)
  province_level text NOT NULL GENERATED ALWAYS AS ('PROVINCE') STORED,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX addresses_user_id_idx ON addresses (user_id);
-- Mỗi user tối đa một địa chỉ mặc định — DB chặn, không dựa vào code
CREATE UNIQUE INDEX addresses_one_default_key ON addresses (user_id) WHERE is_default;

-- Consent: bảng CHỈ GHI THÊM — bằng chứng pháp lý "đồng ý lúc nào, theo chính sách bản nào"
CREATE TABLE user_consents (
  id             uuid PRIMARY KEY,
  user_id        uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  purpose        text NOT NULL CHECK (purpose IN ('TERMS','PERSONALIZATION','MARKETING','CHILD_DATA')),
  granted        boolean NOT NULL,
  policy_version text NOT NULL,                    -- '2026-09-01'
  source         text NOT NULL CHECK (source IN ('WEB','IOS','ANDROID','SUPPORT')),
  created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX user_consents_current_idx ON user_consents (user_id, purpose, created_at DESC);
-- Trạng thái hiện tại = dòng mới nhất mỗi (user_id, purpose):
-- SELECT DISTINCT ON (purpose) purpose, granted FROM user_consents
--  WHERE user_id = $1 ORDER BY purpose, created_at DESC;

-- Tuỳ chọn nhận thông báo (tab "Thông báo" trang tài khoản): order/tip/promo
CREATE TABLE notification_preferences (
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  topic      text NOT NULL CHECK (topic IN ('ORDER','TIP','PROMO')),
  enabled    boolean NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, topic)
);

-- Nạp từ danh mục chính thức (backend-plan.html §13), không nhập tay
CREATE TABLE admin_divisions (
  code           text PRIMARY KEY,                 -- mã chính thức
  name           text NOT NULL,
  level          text NOT NULL CHECK (level IN ('PROVINCE','WARD')),
  parent_code    text REFERENCES admin_divisions(code),
  effective_from date NOT NULL,
  effective_to   date,                             -- NULL = còn hiệu lực; địa giới đổi thì đóng dòng cũ, không xoá
  CONSTRAINT admin_divisions_parent_check CHECK ((level = 'PROVINCE') = (parent_code IS NULL)),
  UNIQUE (code, level),                            -- đích FK ghép: "mã này là một tỉnh"
  UNIQUE (code, parent_code)                       -- đích FK ghép: "phường này thuộc tỉnh này"
);
CREATE INDEX admin_divisions_parent_idx ON admin_divisions (parent_code) WHERE effective_to IS NULL;

-- Địa chỉ: tỉnh phải là tỉnh; phường phải thuộc đúng tỉnh đó (đã kiểm: phường TP.HCM gán vào Hà Nội bị từ chối)
ALTER TABLE addresses
  ADD CONSTRAINT addresses_province_fk FOREIGN KEY (province_code, province_level) REFERENCES admin_divisions (code, level),
  ADD CONSTRAINT addresses_ward_fk     FOREIGN KEY (ward_code, province_code)      REFERENCES admin_divisions (code, parent_code);
ALTER TABLE users
  ADD CONSTRAINT users_province_fk FOREIGN KEY (province_code) REFERENCES admin_divisions (code);

CREATE TABLE otp_send_budget (
  hour_bucket timestamptz PRIMARY KEY,             -- date_trunc('hour', now())
  sent_count  int NOT NULL DEFAULT 0 CHECK (sent_count >= 0)
);
-- Mỗi lần gửi (upsert — giờ mới chưa có dòng nào):
--   INSERT INTO otp_send_budget (hour_bucket, sent_count) VALUES ($1, 1)
--   ON CONFLICT (hour_bucket) DO UPDATE SET sent_count = otp_send_budget.sent_count + 1
--   WHERE otp_send_budget.sent_count < $limit;
-- 0 dòng = hết ngân sách → từ chối (fail-closed, backend-plan.html §6.2).
-- (Bản đầu dùng UPDATE thuần → mỗi giờ mới đều báo "hết ngân sách" vì chưa có dòng. Đã tái hiện.)
