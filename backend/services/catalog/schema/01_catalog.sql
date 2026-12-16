-- catalog schema — verbatim from docs/database-design.html §2.2, the source of truth: change
-- both in the same PR. `reviews` is left out until B7.5.

CREATE EXTENSION IF NOT EXISTS unaccent;
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS btree_gist;   -- cho EXCLUDE ở sku_price_schedules

-- unaccent() là STABLE nên không dùng được trong index/generated column (backend-plan.html §4.5)
-- → bọc lại, khai báo IMMUTABLE, chỉ định rõ từ điển để kết quả không phụ thuộc search_path
CREATE FUNCTION f_unaccent(text) RETURNS text
  LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT
  AS $$ SELECT public.unaccent('public.unaccent'::regdictionary, $1) $$;

CREATE TABLE brands (
  id             uuid PRIMARY KEY,
  name           text NOT NULL CHECK (length(name) <= 120),
  slug           text NOT NULL UNIQUE,
  origin_country char(2),                        -- ISO 3166-1, để lọc "hàng Việt"
  created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE categories (
  id         uuid PRIMARY KEY,
  parent_id  uuid REFERENCES categories(id),
  -- Chuỗi tổ tiên kể cả chính nó: [gốc, ..., id]. Lọc "mọi sản phẩm thuộc danh mục cha" không cần
  -- truy vấn đệ quy. App cập nhật path của cả cây con khi chuyển danh mục (hiếm, làm trong một transaction).
  path       uuid[] NOT NULL,
  sort_order int  NOT NULL DEFAULT 0,
  is_active  boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT categories_path_check CHECK (path[array_length(path, 1)] = id)
);
CREATE INDEX categories_parent_id_idx ON categories (parent_id);

CREATE TABLE category_translations (
  category_id uuid NOT NULL REFERENCES categories(id) ON DELETE CASCADE,
  locale      text NOT NULL CHECK (locale IN ('vi','en')),
  name        text NOT NULL CHECK (length(name) <= 120),
  slug        text NOT NULL,
  PRIMARY KEY (category_id, locale),
  UNIQUE (locale, slug)
);

CREATE TABLE products (
  id                   uuid PRIMARY KEY,
  brand_id             uuid NOT NULL REFERENCES brands(id),
  category_id          uuid NOT NULL REFERENCES categories(id),
  category_path        uuid[] NOT NULL,          -- bản sao categories.path — lọc danh mục cha bằng GIN
  status               text NOT NULL DEFAULT 'DRAFT'
                         CHECK (status IN ('DRAFT','ACTIVE','ARCHIVED')),
  audience             text NOT NULL DEFAULT 'BABY'
                         CHECK (audience IN ('BABY','MOTHER','PREGNANCY')),
  -- Độ tuổi dạng khoảng tháng [min, max). "Không giới hạn" = 0 và 32767 — không dùng NULL, để điều kiện
  -- lọc là một phép so sánh đơn giản và không có trường hợp NULL bị lọc sai (lỗi đã gặp khi thử).
  age_min_months       smallint NOT NULL DEFAULT 0 CHECK (age_min_months >= 0),
  age_max_months       smallint NOT NULL DEFAULT 32767,
  is_vietnamese        boolean NOT NULL DEFAULT false,
  is_organic           boolean NOT NULL DEFAULT false,
  is_bpa_free          boolean NOT NULL DEFAULT false,
  -- Sữa công thức cho trẻ dưới 24 tháng: cấm voucher/điểm/flash sale/quà tặng (backend-plan.html §13)
  promotion_restricted boolean NOT NULL DEFAULT false,
  attributes           jsonb   NOT NULL DEFAULT '{}',  -- thuộc tính khác nhau theo danh mục
  -- Giá thấp nhất trong các SKU đang bán (tính cả lịch giá đang hiệu lực) — để sắp xếp/lọc theo giá bằng index.
  -- Cập nhật khi đổi giá SKU và bởi job lúc lịch giá bắt đầu/kết thúc (§2.4). Không phải giá để bán — giá bán luôn do GetPrices tính.
  listing_price        bigint CHECK (listing_price > 0),
  version              int NOT NULL DEFAULT 0,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT products_age_range_check CHECK (age_max_months > age_min_months),
  CONSTRAINT products_active_priced_check CHECK (status <> 'ACTIVE' OR listing_price IS NOT NULL)
);
-- Danh sách không lọc danh mục: sắp theo giá, phân trang cursor (không có nó là quét + sort cả bảng)
CREATE INDEX products_active_price_idx   ON products (listing_price, id) WHERE status = 'ACTIVE';
-- Trang danh mục (lá): lọc + sắp theo giá, phân trang cursor
CREATE INDEX products_category_price_idx ON products (category_id, listing_price, id) WHERE status = 'ACTIVE';
-- Danh mục cha: category_path @> ARRAY[$category_id]
CREATE INDEX products_category_path_idx  ON products USING gin (category_path) WHERE status = 'ACTIVE';
CREATE INDEX products_brand_id_idx       ON products (brand_id);
-- Danh sách của trang quản trị: mới sửa trước, phân trang cursor (updated_at, id)
CREATE INDEX products_updated_idx        ON products (updated_at DESC, id DESC);

-- Số liệu tổng hợp tách khỏi products: products là bảng mọi trang danh sách đọc, không được thành dòng nóng.
-- Làm mới bởi job mỗi phút từ inventory_movements (SALE/RETURN_RESTOCK) và reviews — không ghi trong Commit.
CREATE TABLE product_stats (
  product_id   uuid PRIMARY KEY REFERENCES products(id),
  category_id  uuid NOT NULL,                    -- bản sao để sắp "bán chạy trong danh mục" bằng một index
  sold_count   int  NOT NULL DEFAULT 0 CHECK (sold_count >= 0),
  rating_sum   int  NOT NULL DEFAULT 0 CHECK (rating_sum >= 0),
  rating_count int  NOT NULL DEFAULT 0 CHECK (rating_count >= 0),
  refreshed_at timestamptz NOT NULL DEFAULT now()
  -- điểm trung bình = rating_sum / rating_count, tính lúc đọc: lưu sẵn số trung bình rồi cộng dồn thì sai dần
);
CREATE INDEX product_stats_bestseller_idx          ON product_stats (sold_count DESC, product_id);
CREATE INDEX product_stats_category_bestseller_idx ON product_stats (category_id, sold_count DESC, product_id);

CREATE TABLE product_translations (
  product_id  uuid NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  locale      text NOT NULL CHECK (locale IN ('vi','en')),
  name        text NOT NULL CHECK (length(name) <= 200),
  slug        text NOT NULL,
  description text NOT NULL DEFAULT '' CHECK (length(description) <= 20000),
  -- "sua cong thuc" phải khớp "Sữa công thức" (backend-plan.html §4.5); đã kiểm: "Đặc Biệt" → "dac biet"
  search_name text GENERATED ALWAYS AS (lower(f_unaccent(name))) STORED,
  PRIMARY KEY (product_id, locale),
  UNIQUE (locale, slug)
);
CREATE INDEX product_translations_search_trgm_idx
  ON product_translations USING gin (search_name gin_trgm_ops);

-- Đổi tên → slug đổi → link cũ 301 về slug mới (backend-plan.html §4.2)
CREATE TABLE product_slug_history (
  locale     text NOT NULL,
  old_slug   text NOT NULL,
  product_id uuid NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (locale, old_slug)
);

CREATE TABLE product_images (
  id          uuid PRIMARY KEY,
  product_id  uuid NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  storage_key text NOT NULL,                     -- key trong object storage, không phải URL
  sort_order  int  NOT NULL DEFAULT 0,
  alt         jsonb NOT NULL DEFAULT '{}',        -- {"vi": "...", "en": "..."}
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX product_images_product_idx ON product_images (product_id, sort_order);

-- Trục biến thể: một sản phẩm có 0..n trục ("Dung tích", "Màu"), mỗi trục có các giá trị ("400g", "800g")
CREATE TABLE product_options (
  id         uuid PRIMARY KEY,
  product_id uuid NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  position   smallint NOT NULL,
  names      jsonb NOT NULL,                     -- {"vi": "Dung tích", "en": "Size"}
  UNIQUE (product_id, position)
);

CREATE TABLE option_values (
  id        uuid PRIMARY KEY,
  option_id uuid NOT NULL REFERENCES product_options(id) ON DELETE CASCADE,
  position  smallint NOT NULL,
  labels    jsonb NOT NULL,                      -- {"vi": "Hộp 800g", "en": "800g can"}
  UNIQUE (option_id, position),
  UNIQUE (option_id, id)                         -- đích cho FK ghép ở sku_option_values
);

CREATE TABLE skus (
  id                uuid PRIMARY KEY,
  product_id        uuid NOT NULL REFERENCES products(id),
  sku_code          text NOT NULL UNIQUE,          -- mã nội bộ, in trên phiếu kho
  barcode           text UNIQUE,                   -- EAN-13 nếu có
  price             bigint NOT NULL CHECK (price > 0),   -- giá thường, VND
  compare_at_price  bigint,                        -- "giá cũ" gạch ngang (Product.oldPrice)
  weight_grams      int NOT NULL CHECK (weight_grams > 0),
  is_bundle         boolean NOT NULL DEFAULT false, -- combo: không có tồn kho riêng, giữ kho các SKU thành phần
  is_active         boolean NOT NULL DEFAULT true,
  sort_order        int NOT NULL DEFAULT 0,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT skus_compare_at_price_check CHECK (compare_at_price IS NULL OR compare_at_price > price)
);
CREATE INDEX skus_product_id_idx ON skus (product_id, sort_order);
-- Quản trị tìm theo đầu mã SKU: lower(sku_code) LIKE 'hipp-2%'
CREATE INDEX skus_code_prefix_idx ON skus (lower(sku_code) text_pattern_ops);

-- Nhãn biến thể hiển thị ghép sẵn từ các giá trị trục ("Hộp 800g") — dòng đơn chụp lại nhãn này
CREATE TABLE sku_translations (
  sku_id        uuid NOT NULL REFERENCES skus(id) ON DELETE CASCADE,
  locale        text NOT NULL CHECK (locale IN ('vi','en')),
  variant_label text NOT NULL,                     -- rỗng nếu sản phẩm chỉ có một SKU
  PRIMARY KEY (sku_id, locale)
);

-- SKU = một tổ hợp giá trị, mỗi trục đúng một giá trị. FK ghép bảo đảm giá trị thuộc đúng trục.
-- (Hai SKU không được cùng tổ hợp — app kiểm khi tạo SKU; CHECK không so được nhiều dòng)
CREATE TABLE sku_option_values (
  sku_id    uuid NOT NULL REFERENCES skus(id) ON DELETE CASCADE,
  option_id uuid NOT NULL,
  value_id  uuid NOT NULL,
  PRIMARY KEY (sku_id, option_id),
  FOREIGN KEY (option_id, value_id) REFERENCES option_values (option_id, id)
);

-- Combo: một SKU is_bundle = true gồm nhiều SKU thành phần. Giữ kho combo = giữ kho từng thành phần (§2.4)
CREATE TABLE bundle_components (
  bundle_sku_id    uuid NOT NULL REFERENCES skus(id),
  component_sku_id uuid NOT NULL REFERENCES skus(id),
  qty              int  NOT NULL CHECK (qty > 0),
  PRIMARY KEY (bundle_sku_id, component_sku_id),
  CONSTRAINT bundle_components_self_check CHECK (bundle_sku_id <> component_sku_id)
);

-- Giá có thời hạn (flash sale, chương trình) — không ghi đè skus.price.
-- EXCLUDE: hai lịch giá của cùng SKU không được chồng thời gian (đã kiểm: bị từ chối)
CREATE TABLE sku_price_schedules (
  id         uuid PRIMARY KEY,
  sku_id     uuid NOT NULL REFERENCES skus(id),
  price      bigint NOT NULL CHECK (price > 0),
  starts_at  timestamptz NOT NULL,
  ends_at    timestamptz NOT NULL,
  source     text NOT NULL CHECK (source IN ('FLASH_SALE','CAMPAIGN')),
  source_ref uuid,                                 -- id flash sale bên order (§5.3) — tham chiếu mềm
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT sku_price_schedules_period_check CHECK (ends_at > starts_at),
  EXCLUDE USING gist (sku_id WITH =, tstzrange(starts_at, ends_at) WITH &&)
);

-- Đợt flash sale đã kết thúc (order phát order.flash_sale_ended): ScheduleFlashSale của id này không tạo lịch nữa,
-- nên lệnh kết thúc tới trước hay sau lệnh tạo, cuối cùng cũng không còn giá sale. Mỗi đợt một dòng, không xoá.
CREATE TABLE flash_sale_tombstones (
  source_ref uuid PRIMARY KEY,
  ended_at   timestamptz NOT NULL DEFAULT now()
);

-- Lịch sử giá thường: tranh chấp "hôm qua tôi thấy giá khác" tra được; nguồn của catalog.price_changed
CREATE TABLE sku_price_history (
  id         uuid PRIMARY KEY,
  sku_id     uuid NOT NULL REFERENCES skus(id),
  old_price  bigint NOT NULL,
  new_price  bigint NOT NULL,
  changed_by uuid NOT NULL,                        -- user_id admin (tham chiếu mềm sang user)
  changed_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sku_price_history_sku_idx ON sku_price_history (sku_id, changed_at DESC);

-- Hai người duyệt (admin-security-plan.html P3b): giảm giá thường hơn 50% là một YÊU CẦU, chỉ chạy khi ADMIN khác duyệt. `version` là phiên bản
-- sản phẩm lúc yêu cầu: sản phẩm đã đổi từ đó thì lần duyệt bị từ chối. Chạy trong cùng transaction với lần duyệt.
CREATE TABLE pending_price_changes (
  id             uuid PRIMARY KEY,
  product_id     uuid NOT NULL REFERENCES products(id),
  sku_id         uuid NOT NULL REFERENCES skus(id),
  version        integer NOT NULL,
  price          bigint NOT NULL CHECK (price > 0),
  compare_at     bigint NOT NULL DEFAULT 0,
  requested_by   uuid NOT NULL,                    -- user_id admin (tham chiếu mềm sang user)
  requested_at   timestamptz NOT NULL DEFAULT now(),
  expires_at     timestamptz NOT NULL DEFAULT now() + interval '24 hours',
  status         text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','EXECUTED','REJECTED','VOIDED')),
  decided_by     uuid,
  decided_at     timestamptz,
  CONSTRAINT pending_price_changes_distinct_people CHECK (decided_by IS NULL OR decided_by <> requested_by),
  CONSTRAINT pending_price_changes_decided CHECK ((status IN ('PENDING','VOIDED')) = (decided_by IS NULL))
);
CREATE INDEX pending_price_changes_pending_idx ON pending_price_changes (requested_at) WHERE status = 'PENDING';

CREATE TABLE warehouses (
  id            uuid PRIMARY KEY,
  code          text NOT NULL UNIQUE,              -- 'HN-01'
  name          text NOT NULL,
  province_code text NOT NULL,                     -- mã địa giới — để chọn kho gần người nhận khi có nhiều kho
  is_default    boolean NOT NULL DEFAULT false,
  is_active     boolean NOT NULL DEFAULT true,
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX warehouses_one_default_key ON warehouses (is_default) WHERE is_default;

-- Tồn kho (backend-plan.html §5.2): 1 dòng mỗi (kho, SKU) — dòng nóng nhất hệ thống lúc flash sale.
-- Không có dòng cho SKU combo.
CREATE TABLE inventory (
  warehouse_id uuid NOT NULL REFERENCES warehouses(id),
  sku_id       uuid NOT NULL REFERENCES skus(id),
  on_hand      int NOT NULL CHECK (on_hand >= 0),   -- = SUM(inventory_lots.on_hand) — job đối chiếu kiểm
  reserved     int NOT NULL DEFAULT 0,
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (warehouse_id, sku_id),
  CONSTRAINT inventory_reserved_check CHECK (reserved >= 0 AND reserved <= on_hand)
) WITH (fillfactor = 70);   -- chừa chỗ cho HOT update (đã đo: 199/200 lần cập nhật là HOT)
CREATE INDEX inventory_sku_idx ON inventory (sku_id);

-- Lô hàng: cùng SKU, cùng kho, khác hạn sử dụng. expires_on NULL = hàng không có hạn dùng (đồ chơi, quần áo)
CREATE TABLE inventory_lots (
  id           uuid PRIMARY KEY,
  warehouse_id uuid NOT NULL,
  sku_id       uuid NOT NULL,
  lot_code     text NOT NULL,                      -- số lô in trên bao bì
  expires_on   date,
  received_at  timestamptz NOT NULL DEFAULT now(),
  on_hand      int NOT NULL CHECK (on_hand >= 0),
  FOREIGN KEY (warehouse_id, sku_id) REFERENCES inventory (warehouse_id, sku_id),
  UNIQUE (warehouse_id, sku_id, lot_code)
);
-- FEFO: lô hết hạn sớm nhất trước, lô không hạn dùng sau cùng
CREATE INDEX inventory_lots_fefo_idx ON inventory_lots (warehouse_id, sku_id, expires_on NULLS LAST, received_at)
  WHERE on_hand > 0;
CREATE INDEX inventory_lots_expiry_idx ON inventory_lots (expires_on) WHERE on_hand > 0 AND expires_on IS NOT NULL;

CREATE TABLE stock_reservations (
  order_id     uuid NOT NULL,                      -- tham chiếu mềm sang order
  sku_id       uuid NOT NULL,                      -- SKU thành phần (combo đã được tách ra thành từng dòng)
  warehouse_id uuid NOT NULL,
  qty          int  NOT NULL CHECK (qty > 0),
  status       text NOT NULL CHECK (status IN ('HELD','COMMITTED','RELEASED')),
  expires_at   timestamptz NOT NULL,               -- 20 phút (backend-plan.html §5.1); sweeper nhả ở expires_at + 40 phút
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (order_id, sku_id),
  FOREIGN KEY (warehouse_id, sku_id) REFERENCES inventory (warehouse_id, sku_id)
) WITH (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.05);
-- Sweeper và job đối chiếu chỉ nhìn phiếu HELD — partial index giữ index nhỏ
CREATE INDEX stock_reservations_held_expiry_idx ON stock_reservations (expires_at) WHERE status = 'HELD';
CREATE INDEX stock_reservations_held_sku_idx    ON stock_reservations (warehouse_id, sku_id) WHERE status = 'HELD';

-- Lô nào đã xuất cho đơn nào — ghi lúc Commit theo FEFO. Nguồn cho thu hồi theo lô và cho Restock.
-- KHÔNG bị dọn định kỳ (khác stock_reservations), vì trả hàng/thu hồi có thể tới sau nhiều tháng.
CREATE TABLE lot_allocations (
  order_id   uuid NOT NULL,
  lot_id     uuid NOT NULL REFERENCES inventory_lots(id),
  qty        int  NOT NULL CHECK (qty > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (order_id, lot_id)
);
CREATE INDEX lot_allocations_lot_idx ON lot_allocations (lot_id);   -- "đơn nào đã nhận lô X"

-- Sổ cái biến động on_hand: nhập hàng, bán, trả hàng, kiểm kê, huỷ hàng hết hạn.
-- UNIQUE NULLS NOT DISTINCT (Postgres 15+): Restock(order_id) gọi 3 lần chỉ cộng 1 lần, kể cả dòng không có lô
CREATE TABLE inventory_movements (
  id           uuid PRIMARY KEY,
  warehouse_id uuid NOT NULL,
  sku_id       uuid NOT NULL,
  lot_id       uuid REFERENCES inventory_lots(id),
  delta        int  NOT NULL CHECK (delta <> 0),
  reason       text NOT NULL CHECK (reason IN
                 ('PURCHASE_RECEIPT','SALE','RETURN_RESTOCK','ADJUSTMENT','EXPIRED_WRITE_OFF')),
  ref_id       uuid NOT NULL,                      -- order_id / phiếu nhập / phiếu kiểm kê
  note         text CHECK (length(note) <= 500),
  created_by   uuid,
  created_at   timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT inventory_movements_once_key UNIQUE NULLS NOT DISTINCT (reason, ref_id, warehouse_id, sku_id, lot_id)
);
CREATE INDEX inventory_movements_sku_idx ON inventory_movements (sku_id, created_at DESC);
CREATE INDEX inventory_movements_sale_idx ON inventory_movements (created_at) WHERE reason IN ('SALE','RETURN_RESTOCK');

-- Đánh giá: chỉ người đã mua (order_id), mỗi đơn một đánh giá cho mỗi sản phẩm
CREATE TABLE reviews (
  id           uuid PRIMARY KEY,
  product_id   uuid NOT NULL REFERENCES products(id),
  user_id      uuid,                               -- NULL sau khi user xoá tài khoản (ẩn danh hoá)
  order_id     uuid NOT NULL,                      -- tham chiếu mềm; gRPC sang order để xác minh đã mua
  display_name text NOT NULL CHECK (length(display_name) <= 60),  -- "Ngọc A."; thành "Khách hàng" khi xoá tài khoản
  rating       smallint NOT NULL CHECK (rating BETWEEN 1 AND 5),
  body         text NOT NULL DEFAULT '' CHECK (length(body) <= 4000),
  status       text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','PUBLISHED','REJECTED')),
  created_at   timestamptz NOT NULL DEFAULT now(),
  published_at timestamptz,
  UNIQUE (order_id, product_id)
);
CREATE INDEX reviews_product_published_idx ON reviews (product_id, published_at DESC, id DESC) WHERE status = 'PUBLISHED';
CREATE INDEX reviews_pending_idx ON reviews (created_at) WHERE status = 'PENDING';   -- hàng đợi duyệt
CREATE INDEX reviews_user_idx ON reviews (user_id) WHERE user_id IS NOT NULL;
