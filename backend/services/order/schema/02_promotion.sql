-- Desired schema of `order`, B6.6: the voucher and gift tables of §5.3 in docs/database-design.html (the source of truth;
-- change both in the same PR). Flash-sale tables arrive with B6.7, loyalty with B6.8.

CREATE TABLE vouchers (
  id              uuid PRIMARY KEY,
  code            text NOT NULL UNIQUE,
  kind            text NOT NULL CHECK (kind IN ('FIXED','PERCENT','FREE_SHIPPING')),
  value           bigint NOT NULL CHECK (value >= 0),   -- VND với FIXED/FREE_SHIPPING; phần trăm × 100 với PERCENT
  max_discount    bigint CHECK (max_discount > 0),       -- trần cho PERCENT
  min_order_total bigint NOT NULL DEFAULT 0 CHECK (min_order_total >= 0),
  starts_at       timestamptz NOT NULL,
  ends_at         timestamptz NOT NULL,
  usage_limit     int CHECK (usage_limit > 0),     -- NULL = không giới hạn tổng
  per_user_limit  int NOT NULL DEFAULT 1 CHECK (per_user_limit > 0),
  used_count      int NOT NULL DEFAULT 0 CHECK (used_count >= 0),
  is_public       boolean NOT NULL DEFAULT true,   -- false = chỉ user được phát mới dùng được
  created_at      timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT vouchers_code_upper_check CHECK (code = upper(code)),
  CONSTRAINT vouchers_percent_check CHECK (kind <> 'PERCENT' OR (value >= 1 AND value <= 10000 AND max_discount IS NOT NULL)),
  CONSTRAINT vouchers_max_discount_kind_check CHECK (kind = 'PERCENT' OR max_discount IS NULL),
  CONSTRAINT vouchers_period_check CHECK (ends_at > starts_at),
  CONSTRAINT vouchers_usage_check CHECK (usage_limit IS NULL OR used_count <= usage_limit)
);

-- Voucher được phát riêng cho từng người (tab "Ưu đãi của mẹ")
CREATE TABLE voucher_assignments (
  voucher_id  uuid NOT NULL REFERENCES vouchers(id),
  user_id     uuid NOT NULL,
  assigned_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (voucher_id, user_id)
);
CREATE INDEX voucher_assignments_user_idx ON voucher_assignments (user_id);

-- Hai người duyệt (admin-security-plan.html P3b): voucher vượt ngưỡng (giảm cố định lớn, giảm % cao, giới hạn dùng lớn hoặc không giới hạn)
-- và nâng giới hạn dùng lên mức lớn là một YÊU CẦU, chỉ chạy khi ADMIN khác duyệt, trong cùng transaction với lần duyệt. payload = voucher đã
-- kiểm hợp lệ (voucher.create) hoặc {"usage_limit": n} (voucher.usage_limit).
CREATE TABLE pending_voucher_actions (
  id           uuid PRIMARY KEY,
  action       text NOT NULL CHECK (action IN ('voucher.create','voucher.usage_limit')),
  voucher_id   uuid NOT NULL,                      -- id voucher sẽ tạo, hoặc voucher được nâng giới hạn
  payload      jsonb NOT NULL,
  requested_by uuid NOT NULL,                      -- user_id admin (tham chiếu mềm sang user)
  requested_at timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL DEFAULT now() + interval '24 hours',
  status       text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','EXECUTED','REJECTED','VOIDED')),
  decided_by   uuid,
  decided_at   timestamptz,
  CONSTRAINT pending_voucher_actions_distinct_people CHECK (decided_by IS NULL OR decided_by <> requested_by),
  CONSTRAINT pending_voucher_actions_decided CHECK ((status IN ('PENDING','VOIDED')) = (decided_by IS NULL))
);
CREATE INDEX pending_voucher_actions_pending_idx ON pending_voucher_actions (requested_at) WHERE status = 'PENDING';

-- Giới hạn dùng mỗi người: bộ đếm có điều kiện, nguyên tử — hai lần checkout cùng lúc không cùng lọt
--   INSERT INTO voucher_user_usage VALUES ($voucher, $user, 1)
--   ON CONFLICT (voucher_id, user_id) DO UPDATE SET used = voucher_user_usage.used + 1
--   WHERE voucher_user_usage.used < $per_user_limit;       -- 0 dòng → VOUCHER_LIMIT_REACHED
-- Đơn huỷ → trả lượt: used = used - 1 (CHECK chặn âm)
CREATE TABLE voucher_user_usage (
  voucher_id uuid NOT NULL REFERENCES vouchers(id),
  user_id    uuid NOT NULL,
  used       int  NOT NULL CHECK (used >= 0),
  PRIMARY KEY (voucher_id, user_id)
);

CREATE TABLE voucher_redemptions (
  voucher_id      uuid NOT NULL REFERENCES vouchers(id),
  order_id        uuid NOT NULL REFERENCES orders(id),
  user_id         uuid,                            -- NULL sau khi xoá tài khoản
  discount_amount bigint NOT NULL CHECK (discount_amount >= 0),
  status          text NOT NULL CHECK (status IN ('APPLIED','REVERSED')),  -- REVERSED khi đơn huỷ
  created_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (voucher_id, order_id)
);
CREATE INDEX voucher_redemptions_order_idx ON voucher_redemptions (order_id);   -- đường huỷ đơn/trả lượt

-- Quà tặng kèm: mua SKU X (hoặc đơn từ N đồng) tặng SKU Y. Không áp cho giỏ có sản phẩm hạn chế khuyến mãi
CREATE TABLE gift_rules (
  id              uuid PRIMARY KEY,
  name            text NOT NULL,
  trigger_sku_id  uuid,
  min_order_total bigint CHECK (min_order_total > 0),
  gift_sku_id     uuid NOT NULL,
  gift_qty        int  NOT NULL CHECK (gift_qty > 0),
  starts_at       timestamptz NOT NULL,
  ends_at         timestamptz NOT NULL,
  CONSTRAINT gift_rules_trigger_check CHECK ((trigger_sku_id IS NULL) <> (min_order_total IS NULL)),
  CONSTRAINT gift_rules_period_check CHECK (ends_at > starts_at)
);
