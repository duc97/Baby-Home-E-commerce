-- Flash sale (docs/database-design.html §5.3): order owns the terms and the quota; catalog only shows the price.

CREATE TABLE flash_sales (
  id        uuid PRIMARY KEY,
  name      text NOT NULL,
  starts_at timestamptz NOT NULL,
  ends_at   timestamptz NOT NULL,
  CONSTRAINT flash_sales_period_check CHECK (ends_at > starts_at)
);

-- Suất flash sale: Postgres là nguồn sự thật (sold ≤ quota). Giá sale nằm ở catalog.sku_price_schedules,
-- nhưng "dòng này có được giá sale không" do order quyết định bằng câu UPDATE dưới đây, trong transaction đặt hàng:
--   UPDATE flash_sale_items SET sold = sold + $qty
--   WHERE flash_sale_id = $fs AND sku_id = $sku AND sold + $qty <= quota;   -- 0 dòng → hết suất → tính giá thường
-- Đơn huỷ → sold = sold - qty. Redis chỉ là bộ lọc trước, tự nạp lại từ quota - sold (§7.2)
CREATE TABLE flash_sale_items (
  flash_sale_id  uuid NOT NULL REFERENCES flash_sales(id),
  sku_id         uuid NOT NULL,
  sale_price     bigint NOT NULL CHECK (sale_price > 0),  -- order giữ điều khoản; catalog.sku_price_schedules chỉ là giá hiển thị
  quota          int NOT NULL CHECK (quota > 0),
  sold           int NOT NULL DEFAULT 0 CHECK (sold >= 0),
  per_user_limit int NOT NULL DEFAULT 2 CHECK (per_user_limit > 0),
  PRIMARY KEY (flash_sale_id, sku_id),
  CONSTRAINT flash_sale_items_sold_within_quota_check CHECK (sold <= quota)
);

-- Giới hạn mua mỗi người (backend-plan.html §5.2)
CREATE TABLE flash_sale_purchases (
  flash_sale_id uuid NOT NULL,
  sku_id        uuid NOT NULL,
  user_id       uuid NOT NULL,
  qty           int NOT NULL CHECK (qty > 0),
  PRIMARY KEY (flash_sale_id, sku_id, user_id),
  FOREIGN KEY (flash_sale_id, sku_id) REFERENCES flash_sale_items(flash_sale_id, sku_id)
);
