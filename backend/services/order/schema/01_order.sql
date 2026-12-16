-- Desired schema of `order`, B6.4: only §5.1 of docs/database-design.html (the source of truth; change both in
-- the same PR). Shipping, promotion and loyalty tables arrive with their steps.

CREATE TABLE orders (
  id                uuid PRIMARY KEY,
  -- Mã cho khách/CSKH đọc qua điện thoại: 'NB-7K3QX9MD' (8 ký tự Crockford base32 ngẫu nhiên, ~40 bit).
  -- Không dùng số tăng dần (lộ số đơn/ngày); không dùng UUID (không đọc được qua điện thoại).
  -- Sinh ở app, trùng (xác suất cực nhỏ) → UNIQUE báo lỗi → sinh lại.
  order_number      text NOT NULL UNIQUE,
  user_id           uuid,                          -- NULL sau khi xoá tài khoản (đơn vẫn giữ — nghĩa vụ kế toán)
  status            text NOT NULL CHECK (status IN (
                      'PENDING_PAYMENT','CONFIRMED','SHIPPED','DELIVERED','DELIVERY_FAILED',
                      'RETURNING_TO_SENDER','RETURN_REQUESTED','RETURNED','CANCELLED')),
  -- ZERO_TOTAL: voucher/điểm trả hết — đơn xác nhận thẳng, không tạo giao dịch thanh toán
  payment_method    text NOT NULL CHECK (payment_method IN ('COD','VNPAY','MOMO','ZALOPAY','ZERO_TOTAL')),
  subtotal          bigint NOT NULL CHECK (subtotal > 0),
  promo_discount    bigint NOT NULL DEFAULT 0 CHECK (promo_discount >= 0),
  voucher_discount  bigint NOT NULL DEFAULT 0 CHECK (voucher_discount >= 0),
  points_discount   bigint NOT NULL DEFAULT 0 CHECK (points_discount >= 0),
  shipping_fee      bigint NOT NULL DEFAULT 0 CHECK (shipping_fee >= 0),
  shipping_discount bigint NOT NULL DEFAULT 0 CHECK (shipping_discount >= 0),
  total             bigint NOT NULL CHECK (total >= 0),
  -- Snapshot địa chỉ giao hàng lúc đặt. Giữ tới hết thời hạn lưu chứng từ, sau đó job ẩn danh hoá (§10)
  ship_recipient_name text CHECK (length(ship_recipient_name) <= 100),
  ship_phone_e164     text,
  ship_province_code  text,
  ship_ward_code      text,
  ship_street_line    text CHECK (length(ship_street_line) <= 200),
  ship_address_text   text,                        -- chuỗi đầy đủ đã ghép tên tỉnh/xã lúc đặt (in lên vận đơn)
  anonymized_at       timestamptz,
  customer_note       text CHECK (length(customer_note) <= 500),
  locale              text NOT NULL CHECK (locale IN ('vi','en')),  -- ngôn ngữ gửi thông báo cho đơn này
  placed_at           timestamptz NOT NULL DEFAULT now(),
  confirmed_at        timestamptz,
  delivered_at        timestamptz,
  cancelled_at        timestamptz,
  cancel_reason       text CHECK (length(cancel_reason) <= 500),
  version             int NOT NULL DEFAULT 0,
  updated_at          timestamptz NOT NULL DEFAULT now(),
  -- Tên ràng buộc KHÔNG được là orders_total_check (trùng tên Postgres tự đặt cho CHECK của cột total)
  CONSTRAINT orders_amounts_check CHECK (
    total = subtotal - promo_discount - voucher_discount - points_discount + shipping_fee - shipping_discount),
  CONSTRAINT orders_shipping_discount_cap_check CHECK (shipping_discount <= shipping_fee),
  CONSTRAINT orders_zero_total_check CHECK ((payment_method = 'ZERO_TOTAL') = (total = 0)),
  -- Chưa ẩn danh hoá thì phải đủ thông tin giao hàng
  CONSTRAINT orders_ship_info_check CHECK (anonymized_at IS NOT NULL OR (
    ship_recipient_name IS NOT NULL AND ship_phone_e164 IS NOT NULL AND ship_province_code IS NOT NULL
    AND ship_ward_code IS NOT NULL AND ship_street_line IS NOT NULL AND ship_address_text IS NOT NULL))
);
-- "Đơn của tôi" — trang tài khoản, mới nhất trước, phân trang cursor
CREATE INDEX orders_user_placed_idx ON orders (user_id, placed_at DESC, id) WHERE user_id IS NOT NULL;
-- Job hết hạn thanh toán (backend-plan.html §5.1) chỉ quét đơn đang chờ
CREATE INDEX orders_pending_payment_idx ON orders (placed_at) WHERE status = 'PENDING_PAYMENT';
-- Đối soát COD: đơn COD đã giao
CREATE INDEX orders_cod_delivered_idx ON orders (delivered_at) WHERE status = 'DELIVERED' AND payment_method = 'COD';
-- Danh sách đơn của nhân viên: một trạng thái, mới nhất trước, phân trang keyset
CREATE INDEX orders_status_placed_idx ON orders (status, placed_at DESC, id DESC);
-- CSKH tra đơn theo số điện thoại người nhận
CREATE INDEX orders_ship_phone_idx ON orders (ship_phone_e164) WHERE ship_phone_e164 IS NOT NULL;
-- Job ẩn danh hoá sau thời hạn lưu chứng từ
CREATE INDEX orders_not_anonymized_idx ON orders (placed_at) WHERE anonymized_at IS NULL;

CREATE TABLE order_items (
  order_id              uuid NOT NULL REFERENCES orders(id),
  line_no               smallint NOT NULL,
  sku_id                uuid NOT NULL,             -- tham chiếu mềm sang catalog (có thể là SKU combo)
  product_id            uuid NOT NULL,
  -- Snapshot: đơn phải hiển thị đúng như lúc mua, kể cả khi sản phẩm bị đổi tên/ngừng bán
  product_name          text NOT NULL,
  variant_label         text NOT NULL DEFAULT '',
  sku_code              text NOT NULL,
  unit_price            bigint NOT NULL CHECK (unit_price >= 0),
  qty                   int    NOT NULL CHECK (qty > 0),
  line_promo_discount   bigint NOT NULL DEFAULT 0 CHECK (line_promo_discount >= 0),
  line_voucher_discount bigint NOT NULL DEFAULT 0 CHECK (line_voucher_discount >= 0),
  line_points_discount  bigint NOT NULL DEFAULT 0 CHECK (line_points_discount >= 0),
  line_total            bigint NOT NULL,
  is_gift               boolean NOT NULL DEFAULT false,   -- quà tặng kèm (gift_rules §5.3), giá 0
  flash_sale_id         uuid,                      -- dòng này được tính giá flash sale nào (để trả suất khi huỷ)
  promotion_restricted  boolean NOT NULL,          -- snapshot cờ lúc mua — bằng chứng đã không khuyến mãi sai luật
  PRIMARY KEY (order_id, line_no),
  CONSTRAINT order_items_line_total_check CHECK (
    line_total = unit_price * qty - line_promo_discount - line_voucher_discount - line_points_discount
    AND line_total >= 0),
  CONSTRAINT order_items_gift_price_check CHECK (is_gift = (unit_price = 0)),
  -- Sản phẩm hạn chế khuyến mãi: không giảm dưới mọi hình thức, không flash sale, không làm quà tặng
  CONSTRAINT order_items_restricted_check CHECK (NOT promotion_restricted OR (
    line_promo_discount = 0 AND line_voucher_discount = 0 AND line_points_discount = 0
    AND NOT is_gift AND flash_sale_id IS NULL))
);

-- Lịch sử chuyển trạng thái: ai/cái gì đổi, lúc nào, vì sao — chỉ ghi thêm
CREATE TABLE order_status_history (
  id          uuid PRIMARY KEY,
  order_id    uuid NOT NULL REFERENCES orders(id),
  from_status text,
  to_status   text NOT NULL,
  actor       text NOT NULL,                       -- 'system:saga', 'carrier:ghn', 'admin:<user_id>'
  reason      text,
  event_id    uuid,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX order_status_history_order_idx ON order_status_history (order_id, created_at);

-- Idempotency-Key (backend-plan.html §5.3)
CREATE TABLE idempotency_keys (
  user_id      uuid NOT NULL,
  key          text NOT NULL CHECK (length(key) BETWEEN 16 AND 64),
  request_hash bytea NOT NULL,                     -- SHA-256 của body chuẩn hoá → phát hiện IDEMPOTENCY_KEY_REUSED
  status       text NOT NULL CHECK (status IN ('IN_PROGRESS','COMPLETED')),
  order_id     uuid NOT NULL,                      -- sinh và lưu ngay lúc giành khoá (backend-plan.html §5.1 bước 0)
  response     jsonb,                              -- payload trả lại khi gặp lại key
  locked_until timestamptz NOT NULL,               -- hết hạn → request sau được tiếp quản
  -- Fencing: mỗi lần tiếp quản tăng số này; mọi lần ghi của một request kèm WHERE lock_version = <số của nó>
  -- → request gốc chạy chậm quá hạn không ghi đè được kết quả của request đã tiếp quản
  lock_version int NOT NULL DEFAULT 0,
  created_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, key)
) WITH (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.05);
CREATE INDEX idempotency_keys_created_idx ON idempotency_keys (created_at);   -- job xoá key quá 24h
