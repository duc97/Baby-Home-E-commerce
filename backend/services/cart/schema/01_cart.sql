-- cart's desired schema — verbatim from docs/database-design.html §4, the source of truth: change both in the same PR.

CREATE TABLE carts (
  user_id    uuid PRIMARY KEY,                     -- một giỏ mỗi user; giỏ khách vãng lai nằm ở localStorage
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE cart_items (
  user_id          uuid NOT NULL REFERENCES carts(user_id) ON DELETE CASCADE,
  sku_id           uuid NOT NULL,                  -- tham chiếu mềm sang catalog (có thể là SKU combo)
  qty              int  NOT NULL CHECK (qty BETWEEN 1 AND 99),
  unit_price_seen  bigint NOT NULL CHECK (unit_price_seen > 0),  -- giá lúc thêm — để phát hiện PRICE_CHANGED (backend-plan.html §5.5)
  added_at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, sku_id)
);

-- Gộp giỏ idempotent (backend-plan.html §5.7): mỗi guestCartId chỉ gộp một lần
CREATE TABLE merged_guest_carts (
  guest_cart_id uuid PRIMARY KEY,
  user_id       uuid NOT NULL,
  merged_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX merged_guest_carts_user_idx ON merged_guest_carts (user_id);   -- xoá khi user xoá tài khoản

-- Yêu thích (tab "Yêu thích" trang tài khoản) — theo sản phẩm, không theo SKU
CREATE TABLE wishlist_items (
  user_id    uuid NOT NULL,
  product_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, product_id)
);
