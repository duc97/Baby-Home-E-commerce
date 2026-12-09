# Database Design — RDBMS (PostgreSQL) & NoSQL

Tài liệu này là **nguồn sự thật cho schema** của toàn bộ backend. `backend-plan.md` §4 ghi các _nguyên tắc_ dữ liệu và §5 giải thích _vì sao_ các luồng nghiệp vụ được thiết kế như vậy; ở đây là _thiết kế cụ thể_: bảng, cột, ràng buộc, index, **các câu SQL giữ/nhả/chốt kho**, key cache, stream, topic. Migration thật (`backend/services/<svc>/migrations/*.sql`) được viết từ tài liệu này; khi hai bên lệch nhau, sửa tài liệu trong cùng PR với migration.

**Sơ đồ quan hệ giữa các bảng (tương tác, mở bằng trình duyệt): [`database-diagram.html`](./database-diagram.html)** — sinh tự động từ các khối `CREATE TABLE` trong tài liệu này bằng `python3 docs/tools/gen_db_diagram.py`; sửa schema ở đây thì chạy lại lệnh đó.

Đọc cùng: [`backend-plan.md`](./backend-plan.md) (§2 ranh giới service, §4 dữ liệu, §5 luồng nghiệp vụ) và [`backend-steps.md`](./backend-steps.md) (thứ tự dựng). **Mọi khối SQL ở đây đã chạy thử trên PostgreSQL 17** — tạo bảng và các kiểm tra hành vi ghi ở từng mục.

---

## 0. Chọn kho dữ liệu nào cho việc gì

"RDBMS hay NoSQL" không phải câu hỏi chọn một — mỗi loại dữ liệu có hình dạng và yêu cầu riêng, và hệ thống này dùng **đúng loại cho đúng việc**:

| Loại dữ liệu                                                                | Kho                                               | Vì sao                                                                                                                      |
| --------------------------------------------------------------------------- | ------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| **Dữ liệu nghiệp vụ** — sản phẩm, tồn kho, đơn, tiền, tài khoản             | **PostgreSQL** (RDBMS), mỗi service một DB        | Cần transaction, ràng buộc (`CHECK`, `UNIQUE`, FK), truy vấn quan hệ. Đây là dữ liệu **không được phép sai**                |
| **Dữ liệu bán cấu trúc** — thuộc tính sản phẩm theo loại, nội dung bài viết | **`jsonb` trong PostgreSQL**                      | Linh hoạt như document store nhưng vẫn nằm trong cùng transaction với dữ liệu quan hệ — không phải chạy thêm MongoDB        |
| **Cache, bộ đếm, dữ liệu tạm có TTL** — cache sản phẩm, rate limit, OTP     | **Redis/Dragonfly** (NoSQL key-value, §7)         | Đọc/ghi dưới 1 ms, TTL tự hết hạn, thao tác nguyên tử (`INCR`, Lua). **Được phép mất** — không có gì ở đây là nguồn sự thật |
| **Event nghiệp vụ giữa service**                                            | **NATS JetStream** (NoSQL log/stream, §8)         | Log bền, at-least-once, replay; nhẹ cho khối lượng nhỏ                                                                      |
| **Luồng hành vi người dùng cho AI**                                         | **Kafka** (NoSQL log phân tán, §9)                | Khối lượng lớn nhất hệ thống, cần giữ nhiều ngày và replay, bên ngoài đọc                                                   |
| **File nhị phân** — ảnh sản phẩm, ảnh bài viết, file xuất dữ liệu           | **Object storage** (R2/B2, `backend-plan.md` §13) | DB chỉ lưu **key** của file (`products/<product_id>/<image_id>.webp`), không lưu URL đầy đủ và không lưu bytes              |

**Vì sao không có MongoDB/document DB riêng**: mọi dữ liệu nghiệp vụ ở đây đều quan hệ chặt (đơn → dòng hàng → SKU → tồn kho → lô hàng; tiền phải cộng khớp). Phần linh hoạt thật sự (thuộc tính sản phẩm khác nhau theo danh mục, block nội dung bài viết) chỉ là một cột — `jsonb` giải quyết được mà không mất transaction, không thêm một hệ thống phải vận hành/backup (~0,5–1 GB RAM với self-host). Thêm document/search store chỉ khi có số đo chứng minh cần (Meilisearch cho tìm kiếm và facet — `backend-plan.md` §12).

---

## 1. Quy ước chung (áp dụng mọi database)

Mở rộng từ `backend-plan.md` §4.2:

| Quy ước                                | Chi tiết                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| -------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Tên**                                | `snake_case`, bảng số nhiều (`orders`, `order_items`), khoá ngoại `<bảng số ít>_id`. Index: `<bảng>_<cột>_idx`, unique: `<bảng>_<cột>_key`, check: `<bảng>_<ý nghĩa>_check` — đặt tên tường minh để lỗi vi phạm ràng buộc đọc được trong log. ⚠️ Tên ràng buộc bảng không được trùng tên Postgres tự đặt cho `CHECK` của cột (`<bảng>_<cột>_check`) — đã gặp thật với `orders_total_check`                                                                                                                           |
| **Khoá chính**                         | `uuid`, **UUIDv7 sinh ở app** (không `DEFAULT gen_random_uuid()` — đó là v4). Riêng bảng tra cứu tĩnh dùng mã tự nhiên (`admin_divisions.code`)                                                                                                                                                                                                                                                                                                                                                                      |
| **Tiền**                               | `bigint` đơn vị đồng, luôn có `CHECK (x >= 0)`. Không `numeric`, không `float`. Phần trăm lưu **× 100** (`1000` = 10%)                                                                                                                                                                                                                                                                                                                                                                                               |
| **Thời gian**                          | `timestamptz`, UTC. Mọi bảng có `created_at timestamptz NOT NULL DEFAULT now()`; bảng có cập nhật có `updated_at` (app tự set — không dùng trigger, để câu `UPDATE` đọc là biết hết nó làm gì)                                                                                                                                                                                                                                                                                                                       |
| **Trạng thái / loại**                  | `text` + `CHECK (status IN (...))`, **không dùng kiểu `ENUM` của Postgres**: thêm giá trị vào `ENUM` là thao tác khó rút lại, đổi tên/xoá giá trị gần như không làm được; `CHECK` thay bằng một migration bình thường. **Một bộ từ vựng chung**: cùng một ý nghĩa dùng cùng một tên ở mọi bảng (`RETURNING_TO_SENDER` ở cả `orders` lẫn `shipments`)                                                                                                                                                                 |
| **Khoá lạc quan (optimistic locking)** | Chỉ cho thao tác có người **đọc rồi sửa qua form** (màn quản trị): `products`, `articles` (có `version int NOT NULL DEFAULT 0`). Một câu `UPDATE … SET version = version + 1 WHERE id = $1 AND version = $2` vừa khoá dòng, vừa kiểm phiên bản đã đọc, vừa tăng; 0 dòng = `VERSION_CONFLICT`, đọc lại rồi quyết định. `idempotency_keys.lock_version` là **fencing token** (request đã bị tiếp quản thì không ghi được nữa), không phải khoá lạc quan. |
| **Khoá bi quan (pessimistic locking)** | Mọi transaction phía server có tranh chấp (`orders`, `payments`, `loyalty_accounts` + lô điểm, `carts`, `users`, `inventory`, `shipments`): `SELECT … FOR UPDATE` (hoặc `FOR NO KEY UPDATE`) trên dòng gốc, rồi **đọc lại và kiểm trạng thái dưới khoá**. Khoá nhiều dòng thì khoá theo một thứ tự cố định, trong **một câu** có `ORDER BY` (kho: `sku_id`, §2.4). Bộ đếm có giới hạn (`inventory`, `flash_sale_items.sold`, `vouchers.used_count`, `voucher_user_usage`) dùng `UPDATE`/upsert **có điều kiện** nguyên tử thay cho khoá. Cột `version` của `orders` và `payments` chỉ được tăng, không bao giờ được so; của `users` chỉ tăng khi xoá tài khoản; của `loyalty_accounts` không dùng — **không code nào được dựa vào chúng**. |
| **Isolation và deadlock** | Mặc định **Read Committed**, cố ý (không `SERIALIZABLE`: mọi đọc-rồi-ghi đã nằm dưới một trong ba cơ chế trên, và `SERIALIZABLE` bắt thêm thử lại ở mọi nơi). Luật: một `SELECT` không khoá chỉ được dùng để lọc sớm, **không** để quyết định ghi. Duy nhất ngoại lệ là transaction chỉ-đọc `RepeatableRead` của xuất dữ liệu (`user`). `40P01` (deadlock) và `40001` là lỗi **thử lại được**: trả `ErrRetryable`/`ErrBusy` (gRPC `Unavailable`) sau khi đã rollback, không bao giờ là lỗi nội bộ. |
| **Không có khoá ngoại xuyên database** | Postgres không làm được FK giữa hai database, và đó là **cố ý**: `order_items.sku_id` trỏ sang `catalog` chỉ là một `uuid`, không phải FK. Tính đúng giữa service giữ bằng: (1) **snapshot** dữ liệu cần thiết lúc tạo (tên, giá, biến thể lưu thẳng vào dòng đơn); (2) event (§8). **Trong** một database thì FK dùng đầy đủ                                                                                                                                                                                        |
| **Soft delete**                        | Không mặc định (`backend-plan.md` §4.2). Chỉ dùng trạng thái có nghĩa nghiệp vụ (`products.status = 'ARCHIVED'`, `users.status = 'DELETED'` + ẩn danh hoá)                                                                                                                                                                                                                                                                                                                                                           |
| **`jsonb`**                            | Chỉ cho dữ liệu mà hệ thống **không truy vấn theo từng trường** hoặc hình dạng thật sự khác nhau theo bản ghi. Trường nào bị lọc/sắp xếp/join thường xuyên → thành cột riêng                                                                                                                                                                                                                                                                                                                                         |
| **Chữ tự do**                          | Mọi cột chữ người dùng nhập có `CHECK (length(x) <= n)` — lưới cuối sau validate ở service (`backend-plan.md` §6.2)                                                                                                                                                                                                                                                                                                                                                                                                  |
| **Locale**                             | `text CHECK (locale IN ('vi','en'))` ở bảng bản dịch. Thêm ngôn ngữ = sửa một `CHECK`. **`en` bắt buộc, `vi` tùy chọn**: đọc ngôn ngữ thiếu bản dịch thì trả nguyên dòng `en` (không trộn từng trường) và báo ngôn ngữ thực sự trả về; không có `en` thì không hiển thị (§2.3)                                                                                                                                                                                                                                                                                                                                                                                                                                |
| **Quyền**                              | Mỗi service một role, chỉ `CONNECT` vào database của mình (`backend-plan.md` §4.1). Role runtime **không có quyền DDL** — migration chạy bằng role `<svc>_migrator` sở hữu schema, kèm `ALTER DEFAULT PRIVILEGES` để bảng mới tự cấp quyền đúng cho role runtime. **Bảng chỉ-ghi-thêm** (`user_consents`, `loyalty_ledger`, `inventory_movements`, `sku_price_history`, `order_status_history`, `admin_audit_log`): `REVOKE UPDATE, DELETE` khỏi role runtime (riêng `loyalty_ledger` chỉ `REVOKE UPDATE`: `DELETE` giữ lại vì xoá tài khoản, §10) — "chỉ ghi thêm" được DB bảo đảm, không chỉ là quy ước |
| **Row-level security**                 | Không dùng: ranh giới đã là database-per-service + kiểm quyền theo đối tượng ở service (`backend-steps.md` B4.5)                                                                                                                                                                                                                                                                                                                                                                                                     |

### 1.1. Bảng hạ tầng dùng chung

Bốn bảng này có **cùng một định nghĩa** ở mọi database cần chúng, do package dùng chung trong `backend/libs/go-common` quản lý (`backend-plan.md` §5.4, §10.4). Ba bảng đầu có ở mọi database có phát/nghe event; `admin_audit_log` có ở mọi database có API quản trị ghi dữ liệu.

```sql
-- Transactional outbox (backend-plan.md §5.4): ghi cùng transaction với dữ liệu nghiệp vụ
CREATE TABLE outbox (
  id             uuid PRIMARY KEY,               -- UUIDv7 = event_id, dùng luôn làm Nats-Msg-Id
  aggregate_type text        NOT NULL,           -- 'order', 'payment', ...
  aggregate_id   uuid        NOT NULL,
  event_type     text        NOT NULL,           -- 'order.confirmed'
  payload        bytea       NOT NULL,           -- Protobuf theo backend/libs/proto/events
  headers        jsonb       NOT NULL DEFAULT '{}', -- trace context, request_id
  created_at     timestamptz NOT NULL DEFAULT now(),
  sent_at        timestamptz
);
-- Relay chỉ đọc dòng chưa gửi — partial index nhỏ, không phình theo lịch sử
CREATE INDEX outbox_unsent_idx ON outbox (id) WHERE sent_at IS NULL;
-- Job dọn dòng đã gửi quá 7 ngày
CREATE INDEX outbox_sent_idx ON outbox (sent_at) WHERE sent_at IS NOT NULL;

-- Chống xử lý trùng phía consumer (backend-plan.md §5.3)
CREATE TABLE processed_events (
  consumer     text        NOT NULL,             -- 'cart.order-confirmed'
  event_id     uuid        NOT NULL,
  processed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (consumer, event_id)
);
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
  request_id    text,                            -- nối sang log/trace (backend-plan.md §8.1)
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX admin_audit_log_entity_idx ON admin_audit_log (entity_type, entity_id, created_at DESC);
CREATE INDEX admin_audit_log_actor_idx  ON admin_audit_log (actor_user_id, created_at DESC);
```

**Dọn dẹp** (job định kỳ trong chính service): `outbox` đã gửi quá 7 ngày; `processed_events` quá 14 ngày (phải dài hơn thời gian giữ của stream NATS — 7 ngày, §8 — để một bản trùng tới muộn vẫn bị nhận ra). `admin_audit_log` giữ theo chính sách lưu chứng từ (`backend-plan.md` §13).

**Quy ước ghi `admin_audit_log`** (package `go-common/audit`, B4.6a): ghi trong cùng transaction với thay đổi (mọi thay đổi được audit; từ chối và lỗi chỉ được ghi log); `actor_user_id = uuid.Nil` (toàn số 0) nghĩa là lệnh dòng lệnh của người vận hành — không có tài khoản nào đứng sau, `request_id` dạng `cli-<uuid>`; `before`/`after` là hàng thay đổi (NULL khi tạo/xoá), chỉ id và enum. Cấp ADMIN đầu tiên có `user_roles.granted_by` = chính người nhận (FK cần user thật); dòng audit mới là sự thật.

---

## 2. `catalog` — sản phẩm, biến thể, giá, kho, lô hàng, đánh giá

Database `catalog`. Module con: `internal/product`, `internal/inventory` (`backend-plan.md` §2), `internal/review`.

### 2.1. Sơ đồ quan hệ

```
brands ──< products >── categories (cây, parent_id, path)
             ├──< product_translations / product_slug_history / product_images / reviews
             ├──  product_stats (1-1, số liệu tổng hợp)
             ├──< product_options ──< option_values          (trục biến thể: dung tích, màu...)
             └──< skus ──< sku_translations
                    ├──< sku_option_values                    (SKU = một tổ hợp giá trị trục)
                    ├──< bundle_components                    (SKU combo = nhiều SKU thành phần)
                    ├──< sku_price_schedules / sku_price_history
                    └──< inventory (theo kho) ──< inventory_lots (theo lô + hạn dùng)
warehouses ──< inventory          stock_reservations ──> inventory      lot_allocations ──> inventory_lots
inventory_movements (sổ cái mọi biến động on_hand, theo kho + lô)
```

**Ba quyết định định hình bảng tồn kho:**

- **Tồn kho theo SKU, không theo sản phẩm.** `Product` là thứ khách _xem_ (tên, mô tả, ảnh, đánh giá); `SKU` là thứ khách _mua_ (giá, tồn kho, mã vạch, khối lượng). Sản phẩm không có biến thể vẫn có **đúng một** SKU. Giỏ, dòng đơn, phiếu giữ kho đều tham chiếu `sku_id`.
- **Theo kho ngay từ đầu** (`warehouse_id` trong khoá chính của `inventory`), dù hiện chỉ có **một kho mặc định**. Thêm kho sau này mà khoá chính chưa có `warehouse_id` là phải đổi khoá chính của bảng nóng nhất hệ thống — làm lúc có dữ liệu thật là rủi ro lớn; làm bây giờ gần như miễn phí.
- **Theo lô + hạn sử dụng** (`inventory_lots`): sữa và thực phẩm phải **xuất lô hết hạn trước** (FEFO — First Expired, First Out) và phải **thu hồi được theo lô** ("những đơn nào đã nhận lô X?"). `inventory.on_hand` là tổng của các lô — bất biến được job đối chiếu kiểm mỗi đêm.

### 2.2. DDL

```sql
CREATE EXTENSION IF NOT EXISTS unaccent;
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS btree_gist;   -- cho EXCLUDE ở sku_price_schedules

-- unaccent() là STABLE nên không dùng được trong index/generated column (backend-plan.md §4.5)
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
  -- Sữa công thức cho trẻ dưới 24 tháng: cấm voucher/điểm/flash sale/quà tặng (backend-plan.md §13)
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
-- Làm mới bởi job mỗi phút từ inventory_movements (SALE/RETURN_RESTOCK, 30 ngày gần nhất) và reviews — không ghi trong Commit.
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
  -- "sua cong thuc" phải khớp "Sữa công thức" (backend-plan.md §4.5); đã kiểm: "Đặc Biệt" → "dac biet"
  search_name text GENERATED ALWAYS AS (lower(f_unaccent(name))) STORED,
  PRIMARY KEY (product_id, locale),
  UNIQUE (locale, slug)
);
CREATE INDEX product_translations_search_trgm_idx
  ON product_translations USING gin (search_name gin_trgm_ops);

-- Đổi tên → slug đổi → link cũ 301 về slug mới (backend-plan.md §4.2)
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

-- Hai người duyệt (admin-security-plan.md P3b): giảm giá thường hơn 50% là một YÊU CẦU, chỉ chạy khi ADMIN khác duyệt. `version` là phiên bản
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

-- Tồn kho (backend-plan.md §5.2): 1 dòng mỗi (kho, SKU) — dòng nóng nhất hệ thống lúc flash sale.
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
  expires_at   timestamptz NOT NULL,               -- 20 phút (backend-plan.md §5.1); sweeper nhả ở expires_at + 40 phút
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (order_id, sku_id),
  FOREIGN KEY (warehouse_id, sku_id) REFERENCES inventory (warehouse_id, sku_id)
);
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
CREATE INDEX reviews_product_published_idx ON reviews (product_id, published_at DESC, id DESC) WHERE status = 'PUBLISHED';   -- keyset (published_at, id)
CREATE INDEX reviews_pending_idx ON reviews (created_at) WHERE status = 'PENDING';   -- hàng đợi duyệt
CREATE INDEX reviews_user_idx ON reviews (user_id) WHERE user_id IS NOT NULL;
```

### 2.3. Quyết định đáng chú ý

- **Số liệu tổng hợp nằm ở `product_stats`, cập nhật bởi job** chứ không trong transaction `Commit`. Lần đầu thiết kế đặt `sold_count` ngay trên `products` và cộng trong `Commit` — đo thử: 0/200 lần cập nhật là HOT (cột có index), mỗi đơn khoá luôn dòng `products` dùng chung cho mọi SKU, và làm phình bảng mà mọi trang danh sách đọc. Con số "Đã bán 2,1k" trễ một phút là không ai thấy.
- **`rating_sum` + `rating_count`, không lưu `rating_avg`**: lưu sẵn số trung bình một chữ số thập phân rồi cộng dồn sai dần (đo thử: điểm thật 4,33 bị lưu thành 4,5), và không gỡ được một đánh giá bị huỷ duyệt.
- **`fillfactor = 70` cho `inventory`**: chừa chỗ trong page để Postgres dùng HOT update. Không áp cho `products` vì `products` không còn là dòng nóng.
- **`listing_price` chỉ để sắp xếp và lọc**, không phải giá bán. Giá bán luôn do `GetPrices` tính (lịch giá đang hiệu lực nếu có, không thì `skus.price`) — một chỗ duy nhất, `cart` và `order` đều gọi (`backend-plan.md` §5.5). Job (B2.10a, mỗi phút) tính `listing_price` = MIN trên SKU `is_active` của `promotion_restricted ? skus.price : COALESCE(lịch giá hiệu lực, skus.price)` (lịch `[starts_at, ends_at)`; sản phẩm `promotion_restricted` bỏ qua lịch giá như `GetPrices`), chỉ ghi khi đổi; sản phẩm không còn SKU bán được giữ giá cũ. `sold_count` = số đơn vị bán trong **30 ngày** gần nhất (`-Σ delta` của SALE + RETURN_RESTOCK, tối thiểu 0; đơn combo tính cho sản phẩm thành phần). Mỗi job chạy trong một transaction mở bằng `pg_try_advisory_xact_lock` (`2026102001` listing_price, `2026102002` product_stats): nhiều instance chỉ chạy một.
- **Lọc độ tuổi** (B2.10b): cửa sổ số nguyên nửa mở `[from, to)` tháng, cả hai hoặc không có (0 ≤ from < to ≤ 32767), giao với `[age_min_months, age_max_months)` đã lưu: `age_min_months < $to AND age_max_months > $from`, kèm `audience = 'BABY'` (sản phẩm cho mẹ/bầu lưu 0..32767 nên nếu không thì khớp mọi cửa sổ). "0–6 tháng" = `[0, 6)`; sản phẩm "không giới hạn tuổi" (0..32767) có mặt. "Bầu" không phải độ tuổi mà là `audience = 'PREGNANCY'` (bộ lọc `audience` riêng: BABY/MOTHER/PREGNANCY). Không có lọc theo thương hiệu (chưa có API liệt kê id thương hiệu).
- **`en` bắt buộc, `vi` tùy chọn, dự phòng về `en`**: mọi truy vấn đọc `JOIN` bản `en` (bắt buộc) và `LEFT JOIN` bản được yêu cầu, rồi lấy nguyên dòng bản được yêu cầu nếu có, không thì nguyên dòng `en` — tên tiếng Việt không bao giờ đi cùng mô tả tiếng Anh. Kết quả mang `locale` thực sự (frontend gắn `lang` cho phần dự phòng); `slugs` luôn đủ mọi ngôn ngữ, thiếu bản dịch thì dùng slug `en`. Sản phẩm/danh mục thiếu `en` không hiển thị ở đâu. Không có ràng buộc DB cho "phải có dòng `en`" (cần trigger — trái quy ước §1): seed kiểm tra, sau này trang quản trị kiểm tra khi chuyển sang `ACTIVE`.
- **Thuộc tính theo danh mục** (sữa có độ tuổi, tã có cỡ, xe đẩy có tải trọng…): **biến thể là quan hệ** (`product_options`/`option_values`/`skus`, để tồn kho và giá bám vào SKU); **bộ lọc dùng chung là cột thật** (`age_min_months`/`age_max_months`, `audience`, `listing_price`, thương hiệu); **thông số riêng của từng danh mục nằm ở `products.attributes` (jsonb)**, kiểm theo lược đồ của danh mục ở API quản trị (B4.7), không bằng ràng buộc DB. Chưa lọc theo `attributes` nên chưa có chỉ mục: **thêm GIN chỉ khi lọc theo thuộc tính ra mắt**, và khi đó lọc facet theo thuộc tính đi cùng việc chuyển sang Meilisearch (`backend-plan.md` §12) chứ không dựa vào Postgres. **MongoDB đã cân nhắc và loại**: catalog dùng chung transaction với tồn kho (B2.7: `Reserve/Commit/Release` cập nhật `inventory` và `inventory_movements` cùng lúc) — bỏ Postgres là bỏ transaction đó; còn tìm kiếm có facet vốn đã giao cho Meilisearch (`backend-plan.md` §12).
- **Không cho xoá cứng `products`/`skus`**: đơn cũ tham chiếu `sku_id` — dùng `status = 'ARCHIVED'` / `is_active = false`.
- **Đếm facet theo khoảng giá** ("Dưới 200k (34)") chạy bằng `COUNT(*) FILTER (WHERE ...)` trên danh mục đang xem — đủ nhanh ở vài chục nghìn sản phẩm. Khi không còn đủ (search p95 > 200 ms): chuyển danh sách + facet sang Meilisearch (`backend-plan.md` §12).
- **Ghi từ trang quản trị** (B4.7a, `queries/admin.sql`): mọi thao tác ghi một sản phẩm bắt đầu bằng `UPDATE products SET version = version + 1 … WHERE id = $1 AND version = $2` — một câu vừa khoá dòng, vừa kiểm phiên bản admin đã đọc (lệch → `VERSION_CONFLICT`), vừa tăng; không có `FOR UPDATE` riêng. **Slug**: sinh bằng SQL khi không gửi (`f_unaccent`, chữ thường, mọi đoạn không phải `a-z0-9` thành một dấu `-`, tối đa 120 ký tự rồi cắt `-` hai đầu; rỗng → `SLUG_REQUIRED`); một slug "đã có chủ" khi **sản phẩm khác** giữ nó ở **bất kỳ ngôn ngữ nào**, hiện tại hay trong `product_slug_history` (vì `ResolveSlug` tìm xuyên ngôn ngữ) — chính sản phẩm đó dùng lại ở ngôn ngữ khác thì được; mọi transaction ghi slug lấy `pg_advisory_xact_lock(2026102003)` trước tiên nên "slug này còn trống" không cũ đi giữa lúc kiểm và lúc commit (`UNIQUE (locale, slug)` và PK của history là chốt chặn cuối → cũng `SLUG_TAKEN`). Đổi slug đẩy slug cũ vào history; slug quay về thì dòng history của chính nó bị xoá. `category_path` copy từ `categories.path` trong cùng câu `INSERT`/`UPDATE` khi tạo và khi đổi `category_id`. Tổ hợp biến thể không có ràng buộc DB (cần migration): app kiểm dưới khoá dòng sản phẩm, **tính cả SKU đã ngừng bán** (kích hoạt lại thay vì tạo trùng), bỏ qua combo; `skus.sku_code`/`barcode` trùng → `SKU_CODE_TAKEN`/`BARCODE_TAKEN` theo tên constraint. Kích hoạt (`DRAFT`→`ACTIVE`) cần bản dịch `en` và ≥1 SKU đang bán, và tính `listing_price` trong cùng transaction (nếu không `products_active_priced_check` từ chối); tạo SKU, đổi `is_active` của SKU và đổi `promotion_restricted` cũng tính lại trong transaction, **không** lấy khoá advisory của job (đúng thứ tự khoá: job giữ khoá advisory rồi mới khoá dòng) nên job có thể ghi đè bằng ảnh chụp cũ hơn tối đa 1 phút. Không có thao tác xoá bản dịch.
- **Giá, lịch giá, combo từ trang quản trị** (B4.7b, `repository/admin_price.go`): đổi giá thường = một transaction `bump` → `UPDATE skus` → `INSERT sku_price_history` → `outbox` (`catalog.price_changed`, proto `events/catalog/v1`) → tính lại `listing_price` → audit. Lịch giá do admin tạo luôn `source = 'CAMPAIGN'`, giá < `skus.price`; `EXCLUDE` là chốt chặn chồng thời gian (SQLSTATE `23P01`); kết thúc = xoá nếu chưa bắt đầu, `ends_at = now()` nếu đang chạy. Combo: `LockComponents` khoá `FOR SHARE` dòng `skus` **và** `products` của thành phần (cùng thứ tự `ORDER BY s.id`) rồi mới kiểm "đang bán"; `CountBundleRestrictionGaps` giữ luật `promotion_restricted` giữa combo và thành phần của nó ở cả hai chiều. Không có ràng buộc DB cho các luật này (cần nhiều dòng) nên chúng nằm ở app dưới khoá dòng.
- **Nhập kho và kiểm kê từ trang quản trị** (B4.7c, `repository/admin_stock.go`): theo đúng luật khoá của §2.4 — khoá advisory theo `(reason, id phiếu)` rồi **một** câu khoá `inventory` `ORDER BY sku_id FOR UPDATE`, sau đó mới tới lô. Phiếu nhập tạo dòng `inventory` còn thiếu (`INSERT … ON CONFLICT DO NOTHING`) và lô (`UNIQUE (warehouse_id, sku_id, lot_code)`); mỗi dòng ghi `inventory_movements` (`PURCHASE_RECEIPT` hoặc `ADJUSTMENT`, `ref_id` = id phiếu do client sinh, `created_by`, `note`) rồi mới cộng `on_hand`. "Gửi lại" nhận ra bằng `inventory_movements_once_key` cộng một phép so các dòng đã ghi với các dòng gửi lên. Kiểm kê chỉ ghi khi `on_hand` của lô đúng bằng số người đếm bắt đầu từ đó, và không đếm tăng lô đã hết hạn. Kiểm kê **giảm lô còn hạn** bị từ chối `BELOW_RESERVED` khi hàng còn bán được của SKU (tổng lô chưa hết hạn, cùng vị từ với `Reserve`/FEFO) xuống dưới `reserved` — `inventory_reserved_check` so với `on_hand` gồm cả lô hết hạn nên không tự chặn được; chỉ phiếu *làm giảm* hàng còn hạn mới bị xét, để một lô vừa hết hạn lúc nửa đêm không chặn mọi phiếu kiểm kê.
- **Giới hạn đã biết, cố ý chưa sửa** (rà soát khoá 2026-12-07, `docs/locking-hardening-plan.md`): (1) `order.flash_sale_ended` cho **một SKU** tới `catalog` trước `ScheduleFlashSale` không để lại dấu (chỉ kết thúc cả đợt mới có tombstone) — nếu lần tạo đầu lỗi tạm thời, người vận hành thử lại sau, và trong lúc đó SKU bán hết suất, trang sản phẩm hiện giá sale tới hết giờ dù checkout từ chối; chỉ sai hiển thị, giá được kiểm lại ở `cart`/`order`. Sửa cần migration (`flash_sale_tombstones` thêm `sku_id`, bỏ khoá chính `source_ref`, `UNIQUE … NULLS NOT DISTINCT`, và `HasFlashTombstone`/phép so "lặp lại" ở `ScheduleFlashSale` phải biết SKU bị bỏ qua) — làm khi cửa sổ này thành vấn đề thật. (2) `Reserve` kiểm "còn bán được" trước khi khoá kho: admin ngừng bán một SKU đúng lúc đó vẫn để một đơn giữ hàng — đơn hợp lệ tại lúc khách bấm, cửa sổ vài mili giây. (3) Đơn online chờ thanh toán (≤ 15 phút) qua mốc 0 giờ giờ Việt Nam, khi hàng giữ chỉ còn ở lô hết hạn đúng hôm đó: `Commit` trả `OUT_OF_STOCK`, đơn bị huỷ và hoàn tiền — đúng nghiệp vụ (không bán hàng hết hạn); COD chốt ngay lúc đặt nên không gặp. (4) Job `listing_price` là một câu `UPDATE … FROM priced` khoá dòng theo thứ tự kế hoạch thực thi, còn `ScheduleFlashSale` khoá sản phẩm tăng dần: hai bên có thể deadlock — một lượt job lỗi (ghi log, phút sau chạy lại) hoặc flash nhận `ErrRetryable`; không dựng được test tất định nên chưa sửa (hướng sửa: CTE khoá trước `ORDER BY id FOR NO KEY UPDATE` chỉ trên dòng có giá đổi).

### 2.4. Giữ, chốt, nhả, nhập lại kho — câu SQL chuẩn

`backend-plan.md` §5.1–§5.2 giải thích _vì sao_; đây là câu lệnh thật. Mọi thao tác idempotent theo `order_id`. `order` gửi nguyên dòng (SKU hoặc combo, số lượng 1–99, tối đa 100 dòng); **`catalog` tự tách combo trong transaction `Reserve`**: đọc `bundle_components`, nhân số lượng thành phần × số combo, rồi **cộng dồn mọi dòng trùng SKU** (hai combo chung một thành phần, combo + SKU lẻ, hoặc chính input lặp SKU) — phiếu giữ kho có khoá `(order_id, sku_id)`, mỗi SKU đúng một dòng, và một SKU lặp trong `INSERT … ON CONFLICT DO UPDATE` làm Postgres báo "command cannot affect row a second time". Combo lồng combo, combo không thành phần, SKU lạ và SKU/thành phần không bán được (`skus.is_active` và `products.status = 'ACTIVE'`) bị từ chối. "Hôm nay" ở mọi chỗ dưới đây là `(now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date`: server chạy UTC nên `current_date` sẽ bán lô hết hạn hôm nay thêm 7 tiếng.

⚠️ **Quy tắc thứ tự khoá (đã tái hiện deadlock thật trên Postgres 17)**: câu `UPDATE … FROM` khoá `inventory` theo thứ tự heap và `ON CONFLICT DO UPDATE` khoá dòng phiếu kể cả khi `WHERE` sai, nên bản đầu của các câu dưới đây deadlock ở 4 kịch bản: Reserve-retry với Release hoặc Commit của **cùng** đơn, và Release với Commit của hai đơn **khác** chung SKU. Luật: **mọi thao tác ghi (Reserve, Release, Commit, Restock, xoá lô hết hạn; sweeper đi qua Release) bắt đầu bằng ĐÚNG MỘT câu khoá các dòng `inventory` liên quan `ORDER BY sku_id FOR UPDATE`**, rồi mới đụng phiếu và lô. Với Release/Commit/Restock tập dòng đến từ chính câu khoá (không đọc `sku_id` về app trước): `… WHERE (i.warehouse_id, i.sku_id) IN (SELECT warehouse_id, sku_id FROM stock_reservations WHERE order_id = $1) ORDER BY i.sku_id FOR UPDATE OF i` (Restock: lấy từ `lot_allocations ⋈ inventory_lots`). Khoá lô (FEFO, Restock, xoá lô) luôn sau khoá `inventory`. Giới hạn: tập khoá của Release/Commit đọc từ snapshot, nên `Reserve` của **cùng đơn** chạy đồng thời và thêm một SKU mới vẫn có thể khoá lệch thứ tự → `40P01` → `ErrRetryable` + rollback, không hỏng dữ liệu; B6 không được chạy `Reserve` và `Release`/`Commit` của một đơn song song.

**Hàng bán được** (điều kiện trong `upd` của Reserve) = `SUM(on_hand các lô chưa hết hạn) − reserved` (cùng vị từ hạn dùng với FEFO của Commit), không phải `on_hand − reserved`: hàng quá hạn không bán được, và phần dư đang giữ của lô quá hạn (sau xoá lô) không được bán lại khi một phiếu nhả. Các lô không cần khoá riêng vì chỉ đổi dưới khoá dòng `inventory` mà transaction đã giữ. `Reserve` lại cùng `order_id` với dòng khác (khác SKU hay số lượng so với phiếu còn HELD/COMMITTED) → `INVALID_ARGUMENT`, vì không thì `touched = 0` báo thành công mà vẫn giữ số cũ. `Reserve` có thêm: số dòng khoá được < số SKU xin → `OUT_OF_STOCK` ngay (dòng tồn kho thiếu nếu không sẽ nổ thành vi phạm FK).

**Reserve(order_id, warehouse_id, lines[])** — một transaction:

```sql
-- Bước 1: khoá các dòng tồn kho THEO THỨ TỰ sku_id trước. Thứ tự khoá ở câu gộp của bước 2 phụ thuộc
-- kế hoạch thực thi, không phụ thuộc thứ tự dòng truyền vào — nên phải khoá tường minh ở đây để tránh deadlock.
SELECT sku_id FROM inventory
WHERE warehouse_id = $2 AND sku_id = ANY($3::uuid[])
ORDER BY sku_id FOR UPDATE;

-- Bước 2: tạo phiếu mới, hoặc "hồi sinh" phiếu đã bị nhả (RELEASED); phiếu HELD/COMMITTED giữ nguyên.
WITH req AS (
  SELECT * FROM unnest($3::uuid[], $4::int[]) AS r(sku_id, qty)
), res AS (
  INSERT INTO stock_reservations (order_id, sku_id, warehouse_id, qty, status, expires_at)
  SELECT $1, sku_id, $2, qty, 'HELD', now() + interval '20 minutes' FROM req
  ON CONFLICT (order_id, sku_id) DO UPDATE
    SET status = 'HELD', qty = EXCLUDED.qty, expires_at = EXCLUDED.expires_at, updated_at = now()
    WHERE stock_reservations.status = 'RELEASED'
  RETURNING sku_id, qty
), upd AS (
  UPDATE inventory i SET reserved = i.reserved + r.qty, updated_at = now()
  FROM res r
  WHERE i.warehouse_id = $2 AND i.sku_id = r.sku_id
    AND (SELECT COALESCE(sum(l.on_hand), 0) FROM inventory_lots l          -- hàng bán được = lô CHƯA hết hạn − reserved
         WHERE l.warehouse_id = i.warehouse_id AND l.sku_id = i.sku_id
           AND (l.expires_on IS NULL OR l.expires_on > (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date)) - i.reserved >= r.qty
  RETURNING i.sku_id
)
SELECT (SELECT count(*) FROM res) AS touched,     -- số phiếu vừa tạo hoặc vừa hồi sinh
       (SELECT count(*) FROM upd) AS reserved;    -- số dòng giữ kho được
```

| Kết quả                  | Nghĩa                                                     | Làm gì                                       |
| ------------------------ | --------------------------------------------------------- | -------------------------------------------- |
| `touched = 0`            | Mọi phiếu đã HELD/COMMITTED từ lần gọi trước              | Thành công (idempotent), không đụng tồn kho  |
| `touched = reserved > 0` | Giữ kho thành công (lần đầu, hoặc giữ lại sau khi bị nhả) | COMMIT                                       |
| `reserved < touched`     | Có dòng hết hàng                                          | **ROLLBACK** cả transaction → `OUT_OF_STOCK` |

⚠️ **Vì sao phải có nhánh "hồi sinh"**: phiếu bị sweeper nhả vẫn còn dòng (RELEASED) với cùng khoá `(order_id, sku_id)`. Nếu dùng `ON CONFLICT DO NOTHING`, lần giữ lại sau `RESERVATION_EXPIRED` (`backend-plan.md` §5.1) ra `touched = 0` — bị hiểu là "đã giữ từ trước" trong khi **không giữ gì cả** → đơn đã trả tiền mà không có hàng. Đã tái hiện lỗi này trên Postgres thật trước khi sửa.

**Commit(order_id)** — một transaction:

```sql
WITH c AS (
  UPDATE stock_reservations SET status = 'COMMITTED', updated_at = now()
  WHERE order_id = $1 AND status = 'HELD'
  RETURNING sku_id, warehouse_id, qty
)
UPDATE inventory i SET reserved = i.reserved - c.qty, on_hand = i.on_hand - c.qty, updated_at = now()
FROM c WHERE i.warehouse_id = c.warehouse_id AND i.sku_id = c.sku_id
RETURNING i.sku_id, c.qty;
-- 0 dòng: phiếu đã COMMITTED → thành công (idempotent); phiếu RELEASED → RESERVATION_EXPIRED (backend-plan.md §5.1)
```

Trong cùng transaction, với mỗi dòng vừa chốt: **phân bổ lô theo FEFO** — đọc `inventory_lots ... WHERE on_hand > 0 ORDER BY expires_on NULLS LAST, received_at FOR UPDATE`, trừ dần từng lô, ghi `lot_allocations` và `inventory_movements (reason = 'SALE', lot_id)`. Lô đã hết hạn không bao giờ được phân bổ (`expires_on IS NULL OR expires_on > hôm nay`, giờ Việt Nam; lô hết hạn đúng hôm nay không xuất); lô sắp hết hạn trong N ngày có cảnh báo riêng. Phân bổ ghi `lot_allocations` + `inventory_movements (SALE, −qty, ref_id = order_id, lot_id)` **rồi mới** trừ `on_hand` lô. **Không đủ lô chưa hết hạn** (kho còn hàng nhưng là hàng quá hạn) → rollback cả transaction, `OUT_OF_STOCK`. Kết quả Commit: có dòng vừa chốt, hoặc mọi phiếu của đơn đã COMMITTED → thành công; **bất kỳ phiếu RELEASED nào** của đơn → `RESERVATION_EXPIRED` (rollback; đơn lẫn COMMITTED + RELEASED sweeper không tạo ra vì nó nhả cả đơn); không có phiếu → `NOT_FOUND`.

**Release(order_id)**:

```sql
WITH r AS (
  UPDATE stock_reservations SET status = 'RELEASED', updated_at = now()
  WHERE order_id = $1 AND status = 'HELD'
  RETURNING sku_id, warehouse_id, qty
)
UPDATE inventory i SET reserved = i.reserved - r.qty, updated_at = now()
FROM r WHERE i.warehouse_id = r.warehouse_id AND i.sku_id = r.sku_id;
-- Gọi lại → 0 dòng → không nhả hai lần
```

(Release, Commit đều đứng sau câu khoá `LockOrderInventory` ở trên.)

**Sweeper** (lưới an toàn, `backend-plan.md` §5.1) — chạy `Release` cho các phiếu `status = 'HELD' AND expires_at < now() - interval '40 minutes'` (tức 60 phút sau khi giữ). Mốc thời gian nằm trong dữ liệu (`expires_at`), không phải hằng số rải trong code.

**Restock(order_id)** — hàng bị trả về kho (`backend-plan.md` §5.9): khoá `inventory` của các SKU đã xuất, rồi các lô trong `lot_allocations` của đơn; mỗi lô ghi `inventory_movements (RETURN_RESTOCK, +qty, ref_id = order_id) ON CONFLICT ON CONSTRAINT inventory_movements_once_key DO NOTHING RETURNING` (chạy được với `catalog_app` không có quyền UPDATE) và **chỉ dòng vừa ghi mới** cộng `on_hand` của đúng lô đó và của `inventory`. Lô đã hết hạn thì ghi **cặp** `RETURN_RESTOCK (+qty)` + `EXPIRED_WRITE_OFF (−qty, ref_id = order_id)` và không cộng `on_hand` (ròng 0, tổng sổ cái vẫn khớp `on_hand` của lô). Đơn không có phân bổ → `NOT_FOUND`. Trả **một phần** đơn cần mô hình đổi/trả riêng (RMA) — chưa làm, xem §11.

**Xoá lô hết hạn** (job mỗi giờ, mỗi lô một transaction: khoá dòng `inventory` rồi lô; kiểm lại lô còn hết hạn và còn hàng): xoá `LEAST(on_hand của lô, inventory.on_hand − inventory.reserved)` — xoá cả phần đang được giữ sẽ vi phạm `inventory_reserved_check`; ghi `EXPIRED_WRITE_OFF (−n)` với `ref_id` là UUIDv7 **mới mỗi lần** (dùng `lot_id` thì lần xoá phần còn lại đụng `inventory_movements_once_key` và lặng lẽ không làm gì), rồi trừ `on_hand` lô và kho. Phần còn lại (đang bị giữ) ghi WARN và để lượt sau, khi phiếu đã nhả.

**Job đối chiếu** (mỗi giờ; mỗi bất biến một câu SQL nên cùng một snapshot) — ba bất biến, lệch là cảnh báo:
`inventory.reserved = SUM(qty của phiếu HELD)`; `inventory.on_hand = SUM(inventory_lots.on_hand)`; `loyalty_accounts.balance = SUM(loyalty_lots.points_remaining)` (§5.4).

---

## 3. `user` — tài khoản, hồ sơ bé, địa chỉ, consent

Database `user`. Đây là database chứa **nhiều dữ liệu cá nhân nhất** (§10).

⚠️ **Role runtime `user_app` không có `DELETE` trên `users`**: `user_consents.user_id` là `ON DELETE CASCADE`, và hành động tham chiếu chạy bằng quyền của **chủ bảng**, nên xoá một user bằng `user_app` sẽ xoá luôn bằng chứng consent dù `user_app` không được `DELETE` trực tiếp trên `user_consents` (đã tái hiện trong một transaction rollback). Đóng tài khoản = `status = 'DELETED'` + scrub (§10), không xoá dòng. Migration tay `…031000_no_hard_delete_users` thu quyền này; việc xoá hẳn một dòng, nếu sau này cần, dùng role riêng.

```sql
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

-- Hai người duyệt (admin-security-plan.md P3a): cấp/thu hồi ADMIN và mã đăng ký passkey là một YÊU CẦU của ADMIN A, chỉ chạy khi ADMIN B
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

-- Passkey/WebAuthn — cách DUY NHẤT để tài khoản quản trị đăng nhập (backend-plan.md §2, B4.6b). Thu hồi vai trò CUỐI CÙNG của một người xoá hết passkey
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

-- Refresh token xoay vòng theo "họ" (backend-plan.md §6.1): dùng lại token cũ → thu hồi cả family.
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
);
CREATE INDEX refresh_tokens_family_idx ON refresh_tokens (family_id);
CREATE INDEX refresh_tokens_user_active_idx ON refresh_tokens (user_id) WHERE revoked_at IS NULL;
CREATE INDEX refresh_tokens_expires_idx ON refresh_tokens (expires_at);
-- Dọn theo từng dòng, bằng expires_at (job hằng ngày của `user`, B4.3), theo lô để transaction ngắn:
-- DELETE FROM refresh_tokens WHERE ctid IN (
--   SELECT ctid FROM refresh_tokens WHERE expires_at < now() - interval '1 day' LIMIT 10000);
-- Không dọn theo họ: token cha hết hạn mà token con còn sống thì chỉ cha bị xoá; họ chết hẳn khi token cuối hết hạn
-- (tối đa 90 ngày sau lần đăng nhập). Dùng index refresh_tokens_expires_idx.

-- Hồ sơ bé: dữ liệu về trẻ em — tối thiểu hoá (backend-plan.md §6.3)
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
```

### 3.1. Danh mục địa giới hành chính

```sql
-- Nạp từ danh mục chính thức (backend-plan.md §13), không nhập tay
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
```

Vì sao có `effective_from/effective_to` thay vì chỉ danh sách hiện hành: địa giới Việt Nam **đã đổi và sẽ còn đổi** (sáp nhập 1/7/2025 là ví dụ gần nhất). Địa chỉ cũ trỏ tới mã đã hết hiệu lực vẫn hiển thị được và được nhắc cập nhật. Giới hạn đã biết: nếu một mã chính thức bị **dùng lại** cho một đơn vị khác, khoá chính `code` không giữ được cả hai phiên bản — nhận đổi sang khoá `(code, effective_from)` khi danh mục chính thức thật sự có trường hợp đó. Ánh xạ sang mã của nhà vận chuyển nằm ở `order.carrier_division_map` (§5.2).

### 3.2. OTP không nằm ở đây

OTP là dữ liệu sống 5 phút, mất thì khách chỉ việc xin lại — đúng hình dạng của **Redis** (§7.2), không phải Postgres. Postgres chỉ giữ thứ bắt buộc phải bền: **ngân sách gửi OTP toàn hệ thống** (vì bị mất = mở cửa cho SMS pumping):

```sql
CREATE TABLE otp_send_budget (
  hour_bucket timestamptz PRIMARY KEY,             -- date_trunc('hour', now())
  sent_count  int NOT NULL DEFAULT 0 CHECK (sent_count >= 0)
);
-- Mỗi lần gửi (upsert — giờ mới chưa có dòng nào):
--   INSERT INTO otp_send_budget (hour_bucket, sent_count) VALUES ($1, 1)
--   ON CONFLICT (hour_bucket) DO UPDATE SET sent_count = otp_send_budget.sent_count + 1
--   WHERE otp_send_budget.sent_count < $limit;
-- 0 dòng = hết ngân sách → từ chối (fail-closed, backend-plan.md §6.2).
-- (Bản đầu dùng UPDATE thuần → mỗi giờ mới đều báo "hết ngân sách" vì chưa có dòng. Đã tái hiện.)
```

---

## 4. `cart` — giỏ hàng, yêu thích

Database `cart`.

```sql
CREATE TABLE carts (
  user_id    uuid PRIMARY KEY,                     -- một giỏ mỗi user; giỏ khách vãng lai nằm ở localStorage
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE cart_items (
  user_id          uuid NOT NULL REFERENCES carts(user_id) ON DELETE CASCADE,
  sku_id           uuid NOT NULL,                  -- tham chiếu mềm sang catalog (có thể là SKU combo)
  qty              int  NOT NULL CHECK (qty BETWEEN 1 AND 99),
  unit_price_seen  bigint NOT NULL CHECK (unit_price_seen > 0),  -- giá lúc thêm — để phát hiện PRICE_CHANGED (backend-plan.md §5.5)
  added_at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, sku_id)
);

-- Gộp giỏ idempotent (backend-plan.md §5.7): mỗi guestCartId chỉ gộp một lần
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
```

**Vì sao giỏ hàng ở Postgres chứ không ở Redis**: giỏ của người đã đăng nhập phải sống nhiều tuần và qua mọi lần khởi động lại; theo §7, Redis chỉ giữ thứ **được phép mất**. Tên/ảnh/giá hiện tại của sản phẩm **không** lưu ở đây — lấy qua DataLoader từ `catalog` lúc hiển thị (`backend-plan.md` §3.4).

---

## 5. `order` — đơn hàng, vận chuyển, khuyến mãi, điểm thưởng

Database `order`. Module con: `internal/order`, `internal/shipping`, `internal/promotion`, `internal/loyalty`.

### 5.1. Đơn hàng

**Tiền trên đơn** — mọi khoản giảm được **phân bổ xuống từng dòng hàng**, để luật "sản phẩm bị hạn chế khuyến mãi không được giảm" kiểm được ở từng dòng. Chỉ kiểm ở tổng đơn thì một voucher tiền cố định áp lên giỏ chỉ có sữa công thức vẫn lọt qua mọi ràng buộc — đã tái hiện trước khi sửa.

```
dòng:  line_subtotal = unit_price × qty
       line_total    = line_subtotal − line_promo_discount − line_voucher_discount − line_points_discount
đơn:   subtotal         = Σ line_subtotal                 (trước mọi khoản giảm)
       promo_discount   = Σ line_promo_discount           voucher_discount = Σ line_voucher_discount
       points_discount  = Σ line_points_discount
       total = subtotal − promo_discount − voucher_discount − points_discount + shipping_fee − shipping_discount
```

Phép cộng dọc (`Σ` các dòng = cột của đơn) không viết được bằng `CHECK` (so nhiều dòng) — repository kiểm trước khi ghi, và job đối chiếu kiểm lại mỗi đêm. Voucher miễn phí vận chuyển giảm vào `shipping_discount`, không phân bổ xuống dòng.

```sql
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
-- Job hết hạn thanh toán (backend-plan.md §5.1) chỉ quét đơn đang chờ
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

-- Idempotency-Key (backend-plan.md §5.3)
CREATE TABLE idempotency_keys (
  user_id      uuid NOT NULL,
  key          text NOT NULL CHECK (length(key) BETWEEN 16 AND 64),
  request_hash bytea NOT NULL,                     -- SHA-256 của body chuẩn hoá → phát hiện IDEMPOTENCY_KEY_REUSED
  status       text NOT NULL CHECK (status IN ('IN_PROGRESS','COMPLETED')),
  order_id     uuid NOT NULL,                      -- sinh và lưu ngay lúc giành khoá (backend-plan.md §5.1 bước 0)
  response     jsonb,                              -- payload trả lại khi gặp lại key
  locked_until timestamptz NOT NULL,               -- hết hạn → request sau được tiếp quản
  -- Fencing: mỗi lần tiếp quản tăng số này; mọi lần ghi của một request kèm WHERE lock_version = <số của nó>
  -- → request gốc chạy chậm quá hạn không ghi đè được kết quả của request đã tiếp quản
  lock_version int NOT NULL DEFAULT 0,
  created_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, key)
);
CREATE INDEX idempotency_keys_created_idx ON idempotency_keys (created_at);   -- job xoá key quá 24h
```

**Quyết định: đặt hàng phải đăng nhập** (`orders.user_id` có giá trị lúc tạo). Đăng nhập bằng OTP chỉ mất vài giây, và bắt buộc đăng nhập giữ cho idempotency, "đơn của tôi", điểm thưởng, quyền xoá dữ liệu đơn giản hơn nhiều. Nếu kinh doanh cần mua không đăng nhập — ghi ở `backend-plan.md` §13, đổi `idempotency_keys` sang khoá theo phiên.

**Hoá đơn điện tử và thuế** chưa có bảng (bối cảnh pháp lý ở `backend-plan.md` §13, thêm khi chốt nhà cung cấp hoá đơn — §11).

### 5.2. Vận chuyển

```sql
CREATE TABLE shipments (
  id              uuid PRIMARY KEY,
  order_id        uuid NOT NULL REFERENCES orders(id),
  carrier         text NOT NULL CHECK (carrier IN ('GHN','GHTK','VIETTEL_POST')),
  tracking_code   text,                            -- mã vận đơn của nhà vận chuyển
  status          text NOT NULL CHECK (status IN (
                    'CREATED','PICKED_UP','IN_TRANSIT','DELIVERED','DELIVERY_FAILED',
                    'RETURNING_TO_SENDER','RETURNED','CANCELLED')),
  fee             bigint NOT NULL CHECK (fee >= 0),
  cod_amount      bigint NOT NULL DEFAULT 0 CHECK (cod_amount >= 0),   -- số tiền nhà vận chuyển thu hộ
  weight_grams    int NOT NULL CHECK (weight_grams > 0),
  -- Webhook tới sai thứ tự: chỉ áp sự kiện mới hơn sự kiện đã áp
  --   UPDATE shipments SET status = $s, last_event_at = $t WHERE id = $id AND (last_event_at IS NULL OR last_event_at <= $t)
  last_event_at   timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);
-- Một vận đơn sống mỗi đơn, một mã vận đơn sống mỗi hãng; vận đơn đã huỷ nhả cả hai để ghi lại (B7.4b)
CREATE UNIQUE INDEX shipments_live_idx ON shipments (order_id) WHERE status <> 'CANCELLED';
CREATE UNIQUE INDEX shipments_tracking_idx ON shipments (carrier, tracking_code) WHERE status <> 'CANCELLED';

-- Inbox webhook nhà vận chuyển: UNIQUE chặn xử lý trùng khi họ gửi lại
CREATE TABLE shipment_events (
  id                uuid PRIMARY KEY,
  shipment_id       uuid NOT NULL REFERENCES shipments(id),
  carrier_event_key text NOT NULL,                 -- id sự kiện của họ, hoặc hash(tracking_code, status, thời điểm)
  status            text NOT NULL,
  -- Payload gốc — để điều tra. CÓ chứa tên/số điện thoại/địa chỉ người nhận → job xoá sau 90 ngày (§10)
  raw               jsonb,
  raw_scrubbed_at   timestamptz,
  occurred_at       timestamptz NOT NULL,
  received_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (shipment_id, carrier_event_key),
  CONSTRAINT shipment_events_raw_check CHECK ((raw IS NULL) = (raw_scrubbed_at IS NOT NULL))
);
CREATE INDEX shipment_events_scrub_idx ON shipment_events (received_at) WHERE raw IS NOT NULL;

-- Mã địa giới chính thức → mã của từng nhà vận chuyển (mỗi hãng một bộ mã riêng)
CREATE TABLE carrier_division_map (
  carrier       text NOT NULL,
  division_code text NOT NULL,                     -- admin_divisions.code (database user) — bản sao dữ liệu tham chiếu
  carrier_code  text NOT NULL,
  PRIMARY KEY (carrier, division_code)
);
```

### 5.3. Khuyến mãi, quà tặng, flash sale

```sql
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

-- Hai người duyệt (admin-security-plan.md P3b): voucher vượt ngưỡng (giảm cố định lớn, giảm % cao, giới hạn dùng lớn hoặc không giới hạn)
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

CREATE TABLE flash_sales (
  id        uuid PRIMARY KEY,
  name      text NOT NULL,
  starts_at timestamptz NOT NULL,
  ends_at   timestamptz NOT NULL,
  CONSTRAINT flash_sales_period_check CHECK (ends_at > starts_at)
);

-- Suất flash sale: Postgres là nguồn sự thật (sold ≤ quota). Giá sale nằm ở catalog.sku_price_schedules,
-- nhưng "dòng này có được giá sale không" do order quyết định bằng câu UPDATE dưới đây, trong transaction đặt hàng:
--   UPDATE flash_sale_items i SET sold = i.sold + $qty FROM flash_sales s
--   WHERE i.flash_sale_id = $fs AND i.sku_id = $sku AND s.id = i.flash_sale_id AND i.sale_price = $price
--     AND i.sold + $qty <= i.quota AND clock_timestamp() >= s.starts_at AND clock_timestamp() < s.ends_at;   -- 0 dòng → PRICE_CHANGED kèm giá thường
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

-- Giới hạn mua mỗi người (backend-plan.md §5.2)
CREATE TABLE flash_sale_purchases (
  flash_sale_id uuid NOT NULL,
  sku_id        uuid NOT NULL,
  user_id       uuid NOT NULL,
  qty           int NOT NULL CHECK (qty > 0),
  PRIMARY KEY (flash_sale_id, sku_id, user_id),
  FOREIGN KEY (flash_sale_id, sku_id) REFERENCES flash_sale_items(flash_sale_id, sku_id)
);
-- INSERT ... ON CONFLICT (flash_sale_id, sku_id, user_id)
--   DO UPDATE SET qty = flash_sale_purchases.qty + EXCLUDED.qty
--   WHERE flash_sale_purchases.qty + EXCLUDED.qty <= $per_user_limit
-- 0 dòng = vượt giới hạn → PURCHASE_LIMIT_EXCEEDED.
-- Nhánh INSERT (lần mua đầu) không đi qua WHERE của DO UPDATE → app từ chối qty > per_user_limit trước khi chạy.
```

**Vì sao voucher, flash sale và điểm thưởng nằm trong `order`**: dùng chúng là một phần của **cùng transaction** với việc tạo đơn. Đặt ở service khác thì checkout có thêm các bước saga phải bù trừ — thêm chỗ có thể lệch mà không mang lại gì ở quy mô này (`backend-plan.md` §12).

### 5.4. Điểm thưởng & hạng thành viên

```sql
-- Bất biến: loyalty_accounts.balance = Σ loyalty_ledger.delta = Σ loyalty_lots.points_remaining.
CREATE TABLE loyalty_accounts (
  user_id    uuid PRIMARY KEY,
  balance    int  NOT NULL DEFAULT 0 CHECK (balance >= 0),
  tier       text NOT NULL DEFAULT 'MEMBER' CHECK (tier IN ('MEMBER','SILVER','GOLD')),
  version    int  NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- Mỗi lần tích điểm là một "lô" có hạn dùng; tiêu điểm trừ lô hết hạn sớm nhất trước. UNIQUE (order_id): một đơn một lô, tích hai lần không được
CREATE TABLE loyalty_lots (
  id               uuid PRIMARY KEY,
  user_id          uuid NOT NULL REFERENCES loyalty_accounts(user_id),
  order_id         uuid UNIQUE REFERENCES orders(id),
  points_earned    int  NOT NULL CHECK (points_earned > 0),
  points_remaining int  NOT NULL CHECK (points_remaining >= 0),
  expires_at       timestamptz NOT NULL,
  created_at       timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT loyalty_lots_remaining_check CHECK (points_remaining <= points_earned)
);
CREATE INDEX loyalty_lots_spend_idx ON loyalty_lots (user_id, expires_at) WHERE points_remaining > 0;
CREATE INDEX loyalty_lots_expiry_idx ON loyalty_lots (expires_at) WHERE points_remaining > 0;

-- Sổ cái chỉ ghi thêm (role runtime không UPDATE). Hai index UNIQUE một phần chặn làm hai lần cùng một việc cho một đơn;
-- ADJUST và EXPIRE không bị chặn (có thể có nhiều dòng)
CREATE TABLE loyalty_ledger (
  id         uuid PRIMARY KEY,
  user_id    uuid NOT NULL REFERENCES loyalty_accounts(user_id),
  delta      int  NOT NULL CHECK (delta <> 0),
  reason     text NOT NULL CHECK (reason IN ('EARN_ORDER','REDEEM_ORDER','REVERSE_EARN','REVERSE_REDEEM','EXPIRE','ADJUST')),
  order_id   uuid REFERENCES orders(id),
  lot_id     uuid REFERENCES loyalty_lots(id),
  note       text,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX loyalty_ledger_once_idx ON loyalty_ledger (order_id, reason) WHERE reason IN ('EARN_ORDER','REVERSE_EARN');
CREATE UNIQUE INDEX loyalty_ledger_lot_once_idx ON loyalty_ledger (order_id, reason, lot_id) WHERE reason IN ('REDEEM_ORDER','REVERSE_REDEEM');
CREATE INDEX loyalty_ledger_user_idx ON loyalty_ledger (user_id, created_at DESC);
```

- **Tích** khi đơn `DELIVERED` (không phải lúc đặt — bom hàng thì không được điểm): tạo một lô, `EARN_ORDER` — 1 điểm cho mỗi 1.000 đ khách trả trên các dòng không hạn chế, không quà; `floor`; hạn 12 tháng.
- **Tiêu** khi đặt đơn dùng điểm: trừ các lô theo `expires_at` tăng dần, `REDEEM_ORDER`. Đơn huỷ → hoàn về đúng các lô đã trừ, `REVERSE_REDEEM`.
- **Thu hồi khi trả hàng** (`REVERSE_EARN`): trừ phần còn lại của lô đã tích từ đơn đó. **Nếu khách đã tiêu mất phần điểm đó thì số dư hạ về 0, không âm**; phần thiếu ghi một dòng `ADJUST` (có `note`) để đối soát. Chính sách này đã chốt — số dư không bao giờ âm, dễ giải thích với khách. Ghi `ADJUST` **trước** `REVERSE_EARN` (số dư không âm giữa hai dòng) và đóng lô (`expires_at = now()`) để điểm hoàn về sau khi huỷ đơn đã dùng điểm không "sống lại".
- **Hết hạn**: job hằng ngày đưa lô quá hạn về 0, `EXPIRE`.

---

## 6. `payment`, `content`, `notification`

### 6.1. `payment`

```sql
CREATE TABLE payments (
  id                      uuid PRIMARY KEY,
  order_id                uuid NOT NULL,           -- tham chiếu mềm sang order
  attempt_no              smallint NOT NULL DEFAULT 1,   -- khách thử thanh toán lại sau khi thất bại
  method                  text NOT NULL CHECK (method IN ('COD','VNPAY','MOMO','ZALOPAY')),  -- ZERO_TOTAL không tạo payment
  status                  text NOT NULL CHECK (status IN (
                            'PENDING','SUCCEEDED','SUCCEEDED_ORPHAN','FAILED','EXPIRED',
                            'PENDING_COD','COD_COLLECTED','COD_FAILED')),
  amount                  bigint NOT NULL CHECK (amount > 0),
  -- Tổng đã hoàn: một cột trên đúng dòng giao dịch → DB bảo đảm "hoàn không vượt số đã trả"
  refunded_total          bigint NOT NULL DEFAULT 0 CHECK (refunded_total >= 0),
  provider_txn_ref        text,                    -- mã mình gửi cổng (vnp_TxnRef) — cổng trả lại trong IPN
  provider_transaction_no text,                    -- mã giao dịch phía cổng
  provider_transaction_date timestamptz,           -- ngày giao dịch phía cổng: querydr và hoàn tiền của VNPay cần cả hai
  expires_at              timestamptz,             -- hạn thanh toán ở cổng: 10 phút (backend-plan.md §5.1)
  succeeded_at            timestamptz,
  version                 int NOT NULL DEFAULT 0,
  created_at              timestamptz NOT NULL DEFAULT now(),
  updated_at              timestamptz NOT NULL DEFAULT now(),
  UNIQUE (order_id, attempt_no),                   -- CreatePayment idempotent theo (order_id, attempt_no)
  UNIQUE (method, provider_txn_ref),
  CONSTRAINT payments_refund_check CHECK (refunded_total <= amount)
);
-- Tối đa một giao dịch đang mở cho mỗi đơn
CREATE UNIQUE INDEX payments_one_open_per_order_key
  ON payments (order_id) WHERE status IN ('PENDING','PENDING_COD');
-- Tối đa một giao dịch "được ghi nhận là tiền của đơn". Tiền về cho một lần thử đã bị thay thế
-- (callback trễ của lần thử 1 sau khi đã mở lần thử 2) → SUCCEEDED_ORPHAN → tự động hoàn tiền
CREATE UNIQUE INDEX payments_one_accounted_per_order_key
  ON payments (order_id) WHERE status IN ('SUCCEEDED','COD_COLLECTED');
CREATE INDEX payments_pending_expiry_idx ON payments (expires_at) WHERE status = 'PENDING';
CREATE INDEX payments_orphan_idx ON payments (created_at) WHERE status = 'SUCCEEDED_ORPHAN' AND refunded_total < amount;

-- Inbox callback (IPN): lưu MỌI callback, kể cả sai chữ ký — bằng chứng khi tranh chấp.
-- Chống trùng CHỈ tính callback có chữ ký hợp lệ: nếu tính cả callback giả, kẻ gian gửi trước một callback
-- giả với cùng mã giao dịch là callback thật bị bỏ qua (đã tái hiện trước khi sửa).
-- dedup_key = vnp_TxnRef:vnp_TransactionStatus (TxnRef là mã của mình): vnp_TransactionNo có thể bằng 0 khi khách huỷ,
-- dùng nó thì callback huỷ của hai đơn khác nhau trùng khoá.
CREATE TABLE provider_callbacks (
  id              uuid PRIMARY KEY,
  provider        text NOT NULL,
  dedup_key       text NOT NULL,                   -- mã giao dịch của mình (vnp_TxnRef) + trạng thái cổng báo
  payment_id      uuid REFERENCES payments(id),    -- NULL nếu không khớp giao dịch nào
  payload         jsonb NOT NULL,
  signature_valid boolean NOT NULL,
  amount_matches  boolean,                         -- vnp_Amount = amount × 100 (backend-plan.md §5.6)
  received_at     timestamptz NOT NULL DEFAULT now(),
  processed_at    timestamptz
);
CREATE UNIQUE INDEX provider_callbacks_dedup_key ON provider_callbacks (provider, dedup_key) WHERE signature_valid;
CREATE INDEX provider_callbacks_payment_idx ON provider_callbacks (payment_id);
-- Đếm callback sai chữ ký trong phút vừa qua (trần ghi) không quét cả bảng
CREATE INDEX provider_callbacks_rejected_idx ON provider_callbacks (received_at) WHERE NOT signature_valid;

CREATE TABLE refunds (
  id                  uuid PRIMARY KEY,
  payment_id          uuid NOT NULL REFERENCES payments(id),
  amount              bigint NOT NULL CHECK (amount > 0),
  status              text NOT NULL CHECK (status IN ('PENDING','SUCCEEDED','FAILED')),
  reason              text NOT NULL CHECK (reason IN ('ORDER_CANCELLED','OUT_OF_STOCK_AFTER_PAYMENT','ORPHAN_PAYMENT','RETURN','GOODWILL')),
  provider_refund_ref text,
  idempotency_key     uuid NOT NULL UNIQUE,        -- gửi lại yêu cầu hoàn tiền không hoàn hai lần
  created_at          timestamptz NOT NULL DEFAULT now(),
  completed_at        timestamptz
);
CREATE INDEX refunds_payment_idx ON refunds (payment_id);
-- Tạo refund: trong cùng transaction
--   UPDATE payments SET refunded_total = refunded_total + $amount WHERE id = $p   (CHECK chặn vượt amount)
-- Refund FAILED → trả lại refunded_total. Trạng thái hoàn tiền nằm ở bảng refunds, không lặp lại trong payments.status.

-- Đối soát tiền thu hộ COD với nhà vận chuyển (backend-plan.md §5.9). Cộng dồn theo đơn: một đơn có thể nằm trong nhiều
-- bảng kê (hãng trả thiếu rồi bù), đủ tiền thì COD_COLLECTED, thừa hoặc trùng thì báo OVERPAID.
CREATE TABLE cod_settlements (
  id            uuid PRIMARY KEY,
  carrier       text NOT NULL,
  statement_ref text NOT NULL,                     -- mã bảng kê của nhà vận chuyển
  period_start  date NOT NULL,
  period_end    date NOT NULL,
  total_amount  bigint NOT NULL CHECK (total_amount >= 0),
  imported_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (carrier, statement_ref)
);
CREATE TABLE cod_settlement_lines (
  settlement_id uuid NOT NULL REFERENCES cod_settlements(id),
  order_id      uuid NOT NULL,
  amount        bigint NOT NULL CHECK (amount >= 0),
  PRIMARY KEY (settlement_id, order_id)
);
CREATE INDEX cod_settlement_lines_order_idx ON cod_settlement_lines (order_id);  -- tổng đã đối soát của một đơn

-- Kết quả đối soát với báo cáo của cổng (backend-steps.md B7.3)
CREATE TABLE reconciliation_mismatches (
  id          uuid PRIMARY KEY,
  run_date    date NOT NULL,
  provider    text NOT NULL,
  payment_id  uuid,
  kind        text NOT NULL CHECK (kind IN ('MISSING_LOCAL','MISSING_PROVIDER','AMOUNT_DIFF','STATUS_DIFF')),
  details     jsonb NOT NULL,
  resolved_at timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now()
);
```

`payments` **không có dữ liệu cá nhân** (không tên, không số thẻ — `backend-plan.md` §5.6). Hoàn tiền cho đơn COD cần thông tin chuyển khoản của khách — là dữ liệu cá nhân, chưa mô hình hoá (§11).

### 6.2. `content`

```sql
CREATE TABLE authors (
  id   uuid PRIMARY KEY,
  name text NOT NULL CONSTRAINT authors_name_length CHECK (length(name) BETWEEN 1 AND 100),
  role jsonb NOT NULL DEFAULT '{}'                 -- {"vi": "Chuyên gia dinh dưỡng", "en": "Nutritionist"}
);

CREATE TABLE articles (
  id              uuid PRIMARY KEY,
  author_id       uuid NOT NULL REFERENCES authors(id),
  status          text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','PUBLISHED','ARCHIVED')),
  cover_image_key text,
  read_minutes    smallint NOT NULL CHECK (read_minutes > 0),
  view_count      bigint NOT NULL DEFAULT 0,       -- đồng bộ từ bộ đếm Redis (§7.2), không UPDATE mỗi lượt xem
  version         int NOT NULL DEFAULT 0,          -- khoá lạc quan (§1)
  published_at    timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT articles_published_check CHECK (status <> 'PUBLISHED' OR published_at IS NOT NULL)
);
-- id DESC too: the keyset of the public list sorts (published_at DESC, id DESC), which (…, id) cannot serve
CREATE INDEX articles_published_idx ON articles (published_at DESC, id DESC) WHERE status = 'PUBLISHED';

CREATE TABLE article_translations (
  article_id uuid NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
  locale     text NOT NULL CHECK (locale IN ('vi','en')),
  title      text NOT NULL CHECK (length(title) <= 200),
  slug       text NOT NULL CONSTRAINT article_translations_slug_format CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND length(slug) <= 200),
  excerpt    text NOT NULL CHECK (length(excerpt) <= 500),
  -- Nội dung dạng block (heading/text/quote/list — khớp ArticleBlock của frontend): đọc cả cục → jsonb (§1)
  body       jsonb NOT NULL CHECK (jsonb_typeof(body) = 'array') CONSTRAINT article_translations_body_size CHECK (octet_length(body::text) <= 65536),
  PRIMARY KEY (article_id, locale),
  UNIQUE (locale, slug)
);

CREATE TABLE article_slug_history (
  locale     text NOT NULL,
  old_slug   text NOT NULL,
  article_id uuid NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
  PRIMARY KEY (locale, old_slug)
);

CREATE TABLE tags (
  id    uuid PRIMARY KEY,
  slug  text NOT NULL UNIQUE,
  names jsonb NOT NULL                             -- {"vi": "Ăn dặm", "en": "Weaning"}
);
CREATE TABLE article_tags (
  article_id uuid NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
  tag_id     uuid NOT NULL REFERENCES tags(id),
  PRIMARY KEY (article_id, tag_id)
);
CREATE INDEX article_tags_tag_idx ON article_tags (tag_id);
```

**Ngôn ngữ** (ngoại lệ có lý do của quy ước `en` bắt buộc ở §1): bài viết gốc bằng tiếng Việt nên **`vi` là bản bắt buộc** (DB không ép: API viết ở PR2 phải kiểm trước khi đăng, bài thiếu `vi` hiện bị loại khỏi mọi lệnh đọc); đọc ngôn ngữ thiếu bản dịch thì trả nguyên bản `vi` và báo `locale` thực. Slug tìm được ở mọi ngôn ngữ và trong `article_slug_history` (nút đổi ngôn ngữ giữ nguyên đường dẫn), như catalog. `content_app` không có DELETE trên `authors`, `articles`, `article_translations`, `tags` (bài được lưu trữ, không xoá); chỉ `article_tags` và `article_slug_history` xoá được dòng. Không có `user_id` ở đâu trong database này nên không có dòng nào ở §10. **Bất biến (B8.1 PR2)**: bài nào cũng có bản `vi` — `CreateArticle` bắt buộc và không có DELETE trên `article_translations` — nên đăng bài không cần kiểm lại. `content` có thêm `admin_audit_log` (§1.1; chỉ INSERT/SELECT cho `content_app`) cho API của biên tập viên; before/after chỉ ghi id, trạng thái, slug — không ghi nội dung bài hay tên tác giả. Ghi slug luôn qua khoá advisory chung của `content` (slug tìm được ở mọi ngôn ngữ và trong lịch sử, nên "slug này còn trống" phải đúng cho tới lúc commit).

### 6.3. `notification`

```sql
CREATE TABLE notifications (
  id                  uuid PRIMARY KEY,
  event_id            uuid NOT NULL,               -- the event that asked for it
  order_id            uuid NOT NULL,               -- what the message is about (support looks messages up by order)
  template_key        text NOT NULL CHECK (template_key IN ('order_confirmed','order_cancelled','payment_refunded')),
  channel             text NOT NULL CHECK (channel IN ('ZNS')),
  params              jsonb NOT NULL DEFAULT '{}', -- values that are not personal: the reason code, the refund's amount
  status              text NOT NULL CHECK (status IN ('QUEUED','FAILED','SENT','SKIPPED','DEAD')),
  attempts            smallint NOT NULL DEFAULT 0, -- failed sends: only the provider's errors count
  claims              int NOT NULL DEFAULT 0,      -- how many times a sender took it: fences a slow sender's late result
  next_attempt_at     timestamptz NOT NULL DEFAULT now(),
  provider_message_id text,
  last_error          text CONSTRAINT notifications_last_error_length CHECK (length(last_error) <= 100), -- a short code, never a phone
  created_at          timestamptz NOT NULL DEFAULT now(),
  sent_at             timestamptz,
  UNIQUE (event_id, template_key, channel)         -- one event never makes two messages of a kind
);
CREATE INDEX notifications_due_idx ON notifications (next_attempt_at) WHERE status IN ('QUEUED','FAILED');
CREATE INDEX notifications_order_idx ON notifications (order_id);
```

`notification` không giữ dữ liệu cá nhân và không có `user_id`: số điện thoại và việc người dùng có bật tin `ORDER` (`user.notification_preferences`, mặc định bật) hỏi `user` bằng gRPC, tên/số/tổng tiền của đơn hỏi `order`, đều **lúc gửi** (không giữ bản sao, không lưu nội dung đã điền). `params` chỉ chứa mã lý do và số tiền hoàn của event. Tin có 3 loại (từ `order.confirmed`, `order.cancelled`, `payment.refunded`); đơn bị huỷ vì khách bỏ thanh toán (`PAYMENT_FAILED`, `PAYMENT_EXPIRED`) không có tin. Event cũ hơn 1 giờ lúc ghi → `SKIPPED` (`STALE`); tin chưa gửi được sau 24 giờ → `DEAD` (`EXPIRED`). Chỉ lỗi của nhà cung cấp tính vào `attempts` (tối đa 8, backoff 1 phút nhân đôi, trần 1 giờ); `order`/`user` không trả lời thì thử lại mà không tính. `claims` + `next_attempt_at` là lease: một bên gửi lấy một dòng, gửi ngoài transaction, ghi kết quả có rào `claims`. `notification_app` không có DELETE trên `notifications`. Bảng `notification_templates` (template ZNS đã duyệt) **chưa tạo**, chờ nhà cung cấp thật.

### 6.4. Không có database: `gateway`, `tracking`; Unleash tự quản

- `gateway`, `tracking`: không database (`backend-plan.md` §2). Trạng thái consent của `tracking` nằm ở Kafka compacted topic (§9).
- **Unleash**: database `unleash` + role riêng trên cùng cụm Postgres, **schema do Unleash tự migrate** — không viết tay, không sửa tay (`backend-plan.md` §9.6). **Ngoại lệ quy tắc hai role**: chỉ **một** role `unleash`, sở hữu database (và qua đó schema `public`, PG15+) — Unleash migrate lúc khởi động bằng chính role runtime nên không tách được `_migrator`/`_app`. Vẫn `REVOKE` khỏi PUBLIC, `CONNECTION LIMIT 6`, `statement_timeout 30s` (`infra/postgres/init/04-unleash.sh`); mật khẩu sinh ngẫu nhiên, nằm ở Vault KV (`secret/unleash`).

---

## 7. NoSQL key-value — Redis / Dragonfly

### 7.1. Luật số một: không có gì ở đây được phép là nguồn sự thật

Cùng một instance vừa làm cache vừa giữ bộ đếm. Khi đầy RAM, Redis **tự xoá key** (eviction); khi khởi động lại mà không bật persistence, **mất hết**. Vì vậy mỗi key dưới đây đã được kiểm tra câu hỏi "mất key này thì sao?" — và câu trả lời phải là "chậm hơn hoặc mất một chút tiện lợi, không sai dữ liệu, **không chặn bán hàng**". Thứ nào mất mà gây sai (ngân sách OTP, idempotency, giỏ hàng, **suất flash sale**) **nằm ở Postgres**.

Cấu hình:

- **`maxmemory`** = ~80% giới hạn container, **`maxmemory-policy allkeys-lru`**: đầy thì xoá key ít dùng nhất. (`noeviction` sai cho cache — đầy là mọi lệnh ghi lỗi.)
- **Không bật persistence** (không RDB, không AOF): cache khởi động lại rỗng là hành vi đúng, và tiết kiệm IO đĩa.
- **Cờ thật trong compose (dev)**: Redis `--maxmemory 256mb --maxmemory-policy allkeys-lru --save '' --appendonly no` (mặc định của image là `save 3600 1 300 100 60 10000`, không giới hạn bộ nhớ, `noeviction` — sai cả ba). Dragonfly (`docker-compose.dragonfly.yml`) `--proactor_threads=2 --maxmemory=512mb --cache_mode=true --dbfilename=` (mặc định của nó chụp snapshot lúc tắt và nạp lại lúc bật; `cache_mode=false` thì đầy là lỗi `OOM`). `cache_mode` **không phải LRU** và việc xoá key có thể **trễ so với một đợt ghi dồn**: đo được hàng chục nghìn lỗi `OOM` khi ghi 80 nghìn key vào cache gần đầy — caller coi đó như cache chết (catalog bỏ qua cache, gateway fail-open), dữ liệu không sai.
- **Mọi key đều có TTL** — kể cả key "gần như vĩnh viễn" (ví dụ 24h). Không có TTL = rò rỉ bộ nhớ chậm không ai thấy.
- Cảnh báo khi `evicted_keys` tăng đều: dấu hiệu cache quá nhỏ.

### 7.2. Bảng key

Khoá có tiền tố service (`backend-plan.md` §4.4), dấu `:` phân cấp:

| Key                                     | Kiểu                                              | TTL                     | Ai ghi → ai đọc                                                    | Mất thì sao                                                                                                                                                                           |
| --------------------------------------- | ------------------------------------------------- | ----------------------- | ------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `catalog:product:v1:{product_id}:{locale}` | String (JSON của `model.Product`; tăng `v1` khi đổi cấu trúc) | 5 phút                  | catalog                                                            | Đọc Postgres, chậm hơn (`singleflight` chống stampede)                                                                                                                                |
| `catalog:slug:v1:{locale}:{slug}`       | String (product_id)                               | 1 giờ                   | catalog                                                            | Như trên                                                                                                                                                                              |
| `catalog:category-tree:{locale}`        | String                                            | 10 phút                 | catalog                                                            | Như trên                                                                                                                                                                              |
| `catalog:price:{sku_id}`                | String (bigint)                                   | **3 giây**              | catalog                                                            | Như trên — TTL cực ngắn vì giá (`backend-plan.md` §4.4)                                                                                                                               |
| `order:flash:{flash_sale_id}:{sku_id}` (chưa làm — B11) | String (số suất còn lại)                          | tới hết flash sale + 1h | order (Lua, dưới)                                                  | Script tự nạp lại từ Postgres (`quota - sold`) → chậm một lần, **không chặn ai, không bán quá** (suất thật ở `flash_sale_items`, §5.3)                                                |
| `gateway:rl:{field}:{client}`           | String (ms, lúc bucket đầy lại — GCRA, không có cửa sổ) | tới lúc bucket đầy lại (`PX`) | gateway                                                            | Giới hạn được đặt lại → fail-open (`backend-plan.md` §6.2)                                                                                                                            |
| `gateway:rl:admin-auth:{ip}`            | String (ms, lúc bucket đầy lại — GCRA)            | tới lúc bucket đầy lại (`PX`) | gateway (`staff-api`, B4.6b2)                                  | Một bucket chung 10 lần + 1 lần/6 giây cho `login/begin` và `register/begin` của một IP (/64 với IPv6); mất = đặt lại → fail-open. Sau Envoy, IP chỉ đúng khi có `X-Edge-Secret` (B9) — không thì mọi người dùng chung một bucket |
| `otp:{request_id}`                      | Hash `{phone_hash, code_hmac, attempts, purpose}` | 5 phút                  | user                                                               | Khách xin OTP mới. `attempts` nằm cùng hash với mã → bị xoá thì mã cũng mất. **Không lưu số điện thoại dạng rõ** — lúc xác minh, client gửi lại số điện thoại, server so `phone_hash` |
| `otp:cooldown:{phone_hash}`             | String                                            | 60 giây                 | user                                                               | Khách xin lại sớm hơn một chút — ngân sách toàn hệ thống vẫn ở Postgres (§3.2) chặn lạm dụng                                                                                          |
| `otp:phone:{phone_hash}`                | String (counter)                                  | 1 giờ (từ lần đầu)      | user (Lua `otp_store.lua`)                                         | Số đó được xin thêm tối đa 5 mã/giờ nữa — ngân sách toàn hệ thống (§3.2) vẫn chặn ở Postgres. `phone_hash` = HMAC-SHA256 có khoá của số E.164, không phải số                       |
| `otp:cooldown:DELETE_ACCOUNT:{phone_hash}`, `otp:phone:DELETE_ACCOUNT:{phone_hash}` | String / String (counter) | 60 giây / 1 giờ | user (cùng `otp_store.lua`) | Bộ đếm **riêng** cho mã xoá tài khoản (B4.5c), tối đa **2 mã/giờ** (`NonSignInSendsPerHr`): người gọi đã đăng nhập (có thể là token bị đánh cắp) không được làm đầy hạn mức đăng nhập của chủ số. Key của đăng nhập giữ nguyên. Ngân sách gửi toàn hệ thống (Postgres) vẫn dùng chung |
| `otp:ip:{ip}`                           | String (counter)                                  | 1 giờ (từ lần đầu)      | user (Lua `otp_ip.lua`, chạy **trước** Turnstile)                  | IP đó được xin thêm tối đa **200** lần/giờ (IPv6 tính theo /64) — chỉ là chốt chặn lũ trước Turnstile, **không** là giới hạn chặt vì NAT của nhà mạng VN (CGNAT, `backend-plan.md` §6.2) gộp hàng nghìn người vào một IP; giới hạn chặt là theo số và ngân sách toàn hệ thống. Cùng hậu quả như trên                                                                                                     |
| `content:views:{article_id}`            | String (counter)                                  | 2 giờ                   | content (`INCR`) → job flush vào `articles.view_count` mỗi 15 phút | Mất vài phút lượt xem — chấp nhận được với một con số hiển thị                                                                                                                        |
| `gateway:jwks`                          | String                                            | 10 phút                 | gateway                                                            | Tải lại JWKS từ `user` (`backend-plan.md` §6.1)                                                                                                                                       |
| `admin:enroll:{sha256(mã)}`             | String (user_id)                                  | 15 phút                 | user (lệnh vận hành `-enroll-passkey`, B4.6b) → user (đọc, rồi `GETDEL` khi đăng ký xong) | Mã đăng ký passkey (128 bit, base32) mất thì người vận hành cấp mã mới. Chỉ lưu hash; không bao giờ ở log                                                                      |
| `admin:ceremony:{id}`                   | String (JSON `webauthn.SessionData` + user_id, mã, OTP request) | 5 phút      | user (begin) → user (finish, **`GETDEL`**: dùng một lần)           | Phải làm lại từ đầu (begin). Một ceremony hỏng cũng bị huỷ: challenge không bao giờ được đưa ra hai lần                                                                                  |
| `admin:session:{sha256(token)}`         | String (JSON `{user_id, created}`)                | 30 phút rảnh, gia hạn mỗi refresh, **tối đa 8 giờ** từ lúc đăng nhập | user | Phiên mất = **phải đăng nhập lại bằng passkey**                                                                                                                                       |
| `admin:stepup:{id}`                     | String (JSON `{user_id, sid, binding, verified, session}`) | 2 phút | user (begin → finish đánh dấu `verified` → consume bằng **`GETDEL`**) | Phải xin step-up mới; bị tiêu kể cả khi request phía sau thất bại (`admin-security-plan.md` P2) |
| `admin:stepup-strikes:{sid}`            | String (số chữ ký sai liên tiếp)                  | 30 phút     | user | 5 lần liên tiếp → xoá `admin:session:{sid}`; chữ ký đúng xoá bộ đếm |

**Các key `otp:*` và tiền tố**: bảng trên dùng tiền tố theo *chức năng* `otp:` cho cả bốn key của OTP (chỉ `user` ghi/đọc; **không có key chặn số hay đếm sai theo số** — nó cho phép khoá số của người khác chỉ bằng vài captcha) thay vì `user:otp:…`; `request_id` luôn 32 ký tự hex nên không đụng `otp:phone:`, `otp:ip:`, `otp:cooldown:`. Mọi key đi qua `KEYS[]` của script (chạy được trên Dragonfly). ⚠️ **Giới hạn OTP trong cache không phải chốt chặn cứng**: khi cache chết, `user` từ chối gửi (fail-closed), nhưng `allkeys-lru` (Redis) hay `cache_mode` (Dragonfly) có thể **xoá một key giới hạn âm thầm** — đếm lại từ 0, không có lỗi để bắt. Chốt chặn cứng là ngân sách theo giờ ở Postgres (§3.2); chấp nhận rủi ro còn lại (nhiều nhất thêm một đợt cooldown/đếm cho một số hay một IP). **Chặn dò mã**: mỗi yêu cầu 5 lần thử × tối đa 5 lần gửi/giờ/số = ≤ 25 lần đoán/giờ/số, xác suất trúng ≈ 25/10⁶ = 2,5·10⁻⁵ mỗi giờ.

**Cổng lọc flash sale** (một script Lua, khai báo đủ key qua `KEYS[]` để chạy được cả trên Dragonfly — `backend-plan.md` §4.4):

```
nếu KEYS[1] không tồn tại → trả "SEED" (app đọc quota - sold từ Postgres, SET kèm TTL, gọi lại)
còn lại = DECRBY KEYS[1] qty
nếu còn lại < 0 → INCRBY KEYS[1] qty, trả "SOLD_OUT"
trả "PASS" (vẫn phải qua UPDATE flash_sale_items ở Postgres — cổng lọc chỉ để bớt tải, không quyết định)
```

⚠️ Bản đầu dùng `DECRBY` thẳng: key bị xoá thì `DECRBY` trả `-1` và tạo key **không có TTL** → mọi người bị báo hết suất trong khi còn hàng. Đã tái hiện.

**Không có key session cho khách**: xác thực dùng JWT tự kiểm chữ ký (`backend-plan.md` §6.1). **Phiên quản trị là ngoại lệ có chủ đích** (`admin:session:*`, B4.6b): nhân viên ít, cần thu hồi được, và mỗi lần refresh `user` kiểm lại Postgres (tài khoản `ACTIVE`, còn vai trò). ⚠️ **`allkeys-lru` / `cache_mode` có thể đá một phiên quản trị ra giữa chừng — đó là đăng xuất ép buộc, an toàn (fail closed), không phải lỗi**: các key `admin:*` không bao giờ cho phép thêm quyền khi mất, chỉ bớt đi. Mã OTP `ENROLL_PASSKEY` dùng bộ đếm riêng như `DELETE_ACCOUNT` (2 mã/giờ/số). **ACL theo service** (mỗi service chỉ đọc/ghi được tiền tố của mình) — bật khi nhiều service cùng dùng instance ở production (§11).

---

## 8. NoSQL log — NATS JetStream (event nghiệp vụ)

| Stream     | Subject               | Giữ    | Dedup window | Ghi chú                                                                            |
| ---------- | --------------------- | ------ | ------------ | ---------------------------------------------------------------------------------- |
| `ORDERS`   | `order.>`             | 7 ngày | 2 phút       | `order.created`, `.confirmed`, `.cancelled`, `.shipped`, `.delivered`, `.returned` |
| `PAYMENTS` | `payment.>`           | 7 ngày | 2 phút       | `payment.succeeded`, `.failed`, `.cod_collected`, `.refunded`                      |
| `USERS`    | `user.>`, `consent.>` | 7 ngày | 2 phút       | `user.registered`, `.logged_in`, `.deleted`, `consent.changed`                     |
| `CATALOG`  | `catalog.>`           | 7 ngày | 2 phút       | `catalog.price_changed`, `.stock_low`                                              |
| `CONTENT`  | `content.>`           | 7 ngày | 2 phút       | `content.published`                                                                |

- Lưu trên đĩa (`file` storage), **1 bản** ở giai đoạn một máy; 3 bản khi lên k8s (`backend-plan.md` §9.5).
- **Consumer durable, tên `<service>-<mục đích>`** (`cart-order-confirmed`), ack tường minh, `max_deliver` 10 với backoff tăng dần. Quá 10 lần → consumer ghi vào `failed_events` (§1.1) của chính nó rồi ack — JetStream không có dead-letter queue sẵn.
- **Dedup window 2 phút** (mặc định) chặn bản trùng khi relay outbox gửi lại ngay; bản trùng tới muộn hơn do `processed_events` chặn (§1.1).
- Payload: Protobuf theo `backend/libs/proto/events`, **chỉ id + dữ liệu tối thiểu, không dữ liệu cá nhân** (`backend-plan.md` §2).
- Giới hạn dung lượng stream (`max_bytes`), cảnh báo consumer tụt lại, `ack_wait`/`max_ack_pending`: chốt ở B9 (§11).

**Ai nghe `user.deleted`** — mỗi service tự xử lý phần của mình theo **đúng bảng ở §10**: `cart`, `order`, `catalog`, `tracking`.

---

## 9. NoSQL log — Kafka (hành vi người dùng)

Chi tiết ở `backend-plan.md` §5.8; tóm tắt phần "schema":

| Topic                | Khoá partition                            | Partition | Giữ                           | Cleanup       |
| -------------------- | ----------------------------------------- | --------- | ----------------------------- | ------------- |
| `user-behavior.v1`   | `anonymous_id`                            | 6         | 7 ngày + `retention.bytes`    | `delete`      |
| `commerce-events.v1` | `anonymous_id` (hoặc mã ẩn danh của user) | 6         | 7 ngày                        | `delete`      |
| `user-privacy.v1`    | mã ẩn danh của user                       | 3         | 30 ngày                       | `delete`      |
| `user-consent.v1`    | `anonymous_id` / mã ẩn danh               | 3         | vô hạn (chỉ giữ bản mới nhất) | **`compact`** |
| `user-behavior.dlq`  | như topic gốc                             | 1         | 14 ngày                       | `delete`      |

`compact` nghĩa là Kafka chỉ giữ **bản ghi mới nhất cho mỗi khoá** — đúng hình dạng "trạng thái consent hiện tại của từng người". Mỗi topic do code tạo (`go-common/kafka` `EnsureTopics`; broker **không** tự tạo topic): topic đã có thì chỉ đưa cấu hình về như bảng, còn **số partition khác bảng là lỗi và không bao giờ tự đổi** (thêm partition làm khoá chuyển sang partition khác, mất thứ tự của một người dùng). Dev: replication factor 1, `user-behavior.v1` có `retention.bytes` 1 GiB mỗi partition, `user-consent.v1` có `retention.ms=-1`. Cấu hình chi tiết (tombstone khi xoá tài khoản, `segment.ms`, `retention.bytes` cho mọi topic, `min.insync.replicas`): chốt trước khi đưa Kafka lên production (§11).

---

## 10. Dữ liệu cá nhân — bảng quy tắc duy nhất khi xoá tài khoản

**Đây là nguồn duy nhất** cho việc xoá tài khoản; `backend-plan.md` §6.3 và `backend-steps.md` B4.5 trỏ về đây. Nguyên tắc: **xoá** thứ không có nghĩa vụ giữ; **giữ nhưng cắt liên kết** thứ luật bắt giữ (chứng từ bán hàng, bằng chứng consent); **không để sót `user_id`** ở bất kỳ bảng nào — sót một chỗ là nối lại được danh tính bằng một phép join.

| Dữ liệu                                                                   | Database.bảng                                                                                                                                                                                       | Khi xoá tài khoản                                                                                                                                                                  |
| ------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Số điện thoại, email, họ tên, ngày sinh, tỉnh, giai đoạn, mật khẩu        | `user.users`                                                                                                                                                                                        | Tất cả → `NULL`, `status = 'DELETED'` — `CHECK users_deleted_scrubbed_check` bảo đảm không sót. Giữ `id` để bảng khác không trỏ vào hư không                                       |
| Hồ sơ bé, sổ địa chỉ, refresh token, passkey, tuỳ chọn thông báo | `user.children`, `addresses`, `refresh_tokens`, `webauthn_credentials`, `notification_preferences`                                                                                    | Xoá                                                                                                                                                                                |
| Vai trò quản trị | `user.user_roles` | **Từ chối xoá khi tài khoản còn giữ vai trò** (phải thu hồi trước, B4.6) — không xoá im lặng, vì nhật ký quản trị còn tham chiếu. Hàng mà tài khoản đã **cấp cho người khác** (`granted_by`) **giữ nguyên**: chỉ là id giả danh trong lịch sử cấp quyền |
| Consent                                                                   | `user.user_consents`                                                                                                                                                                                | **Giữ** — bằng chứng pháp lý đã có/rút đồng ý; không còn nối được tới người thật sau khi `users` đã xoá sạch                                                                       |
| Giỏ, yêu thích, lịch sử gộp giỏ                                           | `cart.carts`, `cart_items`, `wishlist_items`, `merged_guest_carts`                                                                                                                                  | Xoá                                                                                                                                                                                |
| Đơn hàng                                                                  | `order.orders`                                                                                                                                                                                      | `user_id → NULL` ngay; `customer_note → NULL` ngay. `ship_*` **giữ tới hết thời hạn lưu chứng từ** (`backend-plan.md` §13), rồi job ẩn danh hoá (`ship_* → NULL`, `anonymized_at`) |
| Voucher, flash sale, điểm thưởng, idempotency                             | `order.voucher_redemptions` (`user_id → NULL`); `voucher_assignments`, `voucher_user_usage`, `flash_sale_purchases`, `idempotency_keys`, `loyalty_ledger`, `loyalty_lots`, `loyalty_accounts` (xoá) | Như cột bên trái. Điểm thưởng còn lại bị huỷ theo tài khoản                                                                                                                        |
| Payload webhook vận chuyển                                                | `order.shipment_events.raw`                                                                                                                                                                         | Không phụ thuộc xoá tài khoản: **luôn xoá sau 90 ngày** (chứa tên/số điện thoại người nhận)                                                                                        |
| Tên hiển thị trên đánh giá                                                | `catalog.reviews`                                                                                                                                                                                   | `display_name → 'Khách hàng'`, `user_id → NULL`; nội dung đánh giá giữ                                                                                                             |
| Nội dung bài viết, tác giả | `content.*` | Không có dữ liệu của người dùng: `authors` là hồ sơ tác giả do biên tập viên nhập, không gắn với tài khoản. Không nghe `user.deleted`. |
| Nhật ký gửi thông báo                                                     | `notification.notifications`                                                                                                                                                                        | Không giữ `user_id` và không giữ số điện thoại/nội dung — không có gì để xoá hay gỡ liên kết |
| Giao dịch, callback cổng thanh toán                                       | `payment.*`                                                                                                                                                                                         | Không có `user_id` — không phải làm gì. `provider_callbacks.payload` giữ làm chứng từ (kiểm với từng cổng xem có trường định danh không)                                           |
| Nhật ký quản trị                                                          | `*.admin_audit_log`                                                                                                                                                                                 | Giữ (bằng chứng thao tác quản trị) — chỉ chứa id                                                                                                                                   |
| Dữ liệu hành vi đã gửi bên AI                                             | Kafka `user-privacy.v1`                                                                                                                                                                             | Phát `user_deleted` (`backend-plan.md` §5.8)                                                                                                                                       |
| OTP                                                                       | Redis `otp:*`                                                                                                                                                                                       | Tự hết hạn sau 5 phút; không chứa số điện thoại dạng rõ                                                                                                                            |
| Log tập trung (VictoriaLogs 14 ngày + file Docker 10 MB×5/container) | VictoriaLogs, Docker | Giữ `user_id`, `order_id` và IP khách (log của Envoy) tới hết 14 ngày, **không** xoá khi xoá tài khoản — **ghi rõ trong chính sách quyền riêng tư** |
| Backup (PITR 7 ngày), Kafka (7–30 ngày)                                   | object storage, Kafka                                                                                                                                                                               | Tự hết hạn — **ghi rõ khoảng thời gian này trong chính sách quyền riêng tư**                                                                                                       |

**`user_id` còn lại sau khi xoá** (có chủ ý, mỗi chỗ có lý do): `users.id` (hàng giữ, đã scrub), `user_consents.user_id`, `outbox` (`aggregate_id` và payload của `user.deleted`/`consent.changed` tới khi relay gửi và job dọn xoá), `admin_audit_log`, `user_roles.granted_by`, và ở catalog các cột actor (`sku_price_history.changed_by`, `inventory_movements.created_by`). Ngoài danh sách này mà tìm thấy id (hoặc số điện thoại) là lỗi: test quét của từng service (`backend/services/user/internal/testdb`) kiểm điều đó. Đăng ký lại cùng số điện thoại tạo **tài khoản mới** (id mới), không nối với hàng cũ.

Bảo vệ ở tầng lưu trữ: phân quyền theo role (§1), backup mã hoá (`backend-plan.md` §9.3), log không chứa các cột trên (`backend-plan.md` §8.1). **Không mã hoá từng cột** ở giai đoạn này: số điện thoại phải tra cứu được (đăng nhập) và đọc được để gửi SMS — mã hoá cột mà khoá nằm cùng máy chỉ thêm độ phức tạp, không thêm bảo vệ thật trước kẻ đã vào được máy.

---

## 11. Khối lượng, chia bảng, và những gì cố ý chưa làm

Theo §0 của `backend-plan.md` (1,5 nghìn đơn/ngày, 150 nghìn người dùng hoạt động/ngày):

| Bảng                                    | Tăng / quy mô                                                                      | Hành động                                                                               |
| --------------------------------------- | ---------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------- |
| `refresh_tokens`                        | **~1 triệu dòng/ngày**, 30–45 triệu dòng với 30 ngày giữ — có thể là bảng lớn nhất | Dọn theo `expires_at` (§3) hằng ngày, theo lô 10.000 (đo B4.3: 230.000 dòng xoá trong 0,22 giây trên 300.000 dòng); partition theo `expires_at` khi job dọn chậm                |
| `orders`                                | ~550 nghìn/năm                                                                     | Không cần gì — Postgres xử lý hàng trăm triệu dòng với index đúng                       |
| `order_items`, `lot_allocations`        | ~1,5–2 triệu/năm                                                                   | Như trên. `lot_allocations` không bị dọn (thu hồi theo lô)                              |
| `notifications`                         | ~3–5 triệu/năm                                                                     | Partition theo tháng khi vượt ~50 triệu dòng                                            |
| `provider_callbacks`, `shipment_events` | vài triệu/năm                                                                      | Như `notifications`                                                                     |
| `outbox`, `processed_events`            | ổn định (dọn định kỳ)                                                              | Cảnh báo khi số dòng tăng bất thường (job dọn chết)                                     |
| `stock_reservations`                    | ~1–2 triệu/năm                                                                     | Job dọn phiếu COMMITTED/RELEASED quá 30 ngày (an toàn vì Restock đọc `lot_allocations`) |

**Partition chưa dùng ngay**: partition làm mọi truy vấn phải có khoá partition và làm migration phức tạp hơn. Dưới vài chục triệu dòng, index đúng là đủ.

**Cố ý chưa làm — và thời điểm phải làm nếu dự án trở thành sản phẩm thật:**

| Chưa có                                                                     | Làm khi                                                                       |
| --------------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| Hoá đơn điện tử: thuế suất theo dòng, bảng `invoices`, mã số thuế người mua | Ngay khi chốt nhà cung cấp hoá đơn (bối cảnh pháp lý — `backend-plan.md` §13) |
| Đổi/trả một phần đơn (RMA: `returns`, `return_items`)                       | Trước khi mở tính năng đổi trả cho khách                                      |
| Thông tin chuyển khoản để hoàn tiền đơn COD                                 | Khi mở hoàn tiền COD                                                          |
| Cấu hình chi tiết NATS/Kafka (dung lượng, cảnh báo tụt lại, tombstone)      | B9 — trước khi lên production                                                 |
| Xác thực NATS và quyền publish/subscribe theo subject cho từng service (hiện không xác thực: container nào trong mạng `dev` cũng publish được `user.deleted`) | B9 — trước khi lên production |
| ACL Redis theo service                                                      | B9 — trước khi lên production                                                 |
| Dọn `merged_guest_carts` theo tuổi (mỗi lần gộp một dòng, chỉ lớn lên; xoá theo `user_id` khi xoá tài khoản đã có) | Khi bảng vượt vài triệu dòng — một guest cart cũ hơn vài tuần không còn quay lại (B11)  |

---

## 12. Thứ tự tạo (khớp `backend-steps.md`)

| Bước      | Database / thành phần                                                                                                       |
| --------- | --------------------------------------------------------------------------------------------------------------------------- |
| B0.2      | Cụm Postgres, Redis (cấu hình §7.1), NATS                                                                                   |
| B1.6      | Phần đầu của `catalog` §2 (làm sớm vì sqlc cần bảng thật): `brands`, `categories`, `products`, `product_translations` + `unaccent`, `pg_trgm`, `f_unaccent` — `backend/services/catalog/schema/01_products.sql`, migration `20261002035415_init_products` |
| B2.1      | Phần còn lại của `catalog` §2: trục biến thể, SKU, combo, lịch giá (+ `btree_gist`), kho, lô, tồn kho, phiếu giữ kho, sổ cái (trừ `reviews`) + §1.1 — ✅ `schema/00_shared.sql` + `01_catalog.sql` là bản sao nguyên văn các khối SQL ở đây; `EXCLUDE` và `REVOKE` chỉ bảng chỉ-ghi-thêm thêm tay vào migration (công cụ diff không sinh) |
| B2.7      | Các câu SQL giữ/chốt/nhả/nhập lại kho §2.4, `lot_allocations`, job đối chiếu                                                |
| B2.9      | Database `unleash`                                                                                                          |
| B4.1–B4.5 | `user` §3, `admin_divisions` nạp dữ liệu, `otp_send_budget` — ✅ chỉ phần database: `schema/00_shared.sql` + `01_user.sql` là bản sao nguyên văn các khối SQL ở đây (§1.1, §3), `admin_divisions` mới có dữ liệu giả |
| B4.6      | Vai trò quản trị, passkey, `admin_audit_log`                                                                                |
| B4.7      | API quản trị catalog (ghi `sku_price_history`, `inventory_movements`, `admin_audit_log`)                                    |
| B5        | `cart` §4 (giỏ, gộp giỏ, yêu thích)                                                                                         |
| B6        | `order` §5.1 + stream NATS §8; B6.6 voucher + quà tặng §5.3; B6.7 flash sale §5.3; B6.8 điểm thưởng §5.4                    |
| B7        | `payment` §6.1, `order` §5.2 (vận chuyển), B7.5 `catalog.reviews` + job `product_stats`                                     |
| B8        | `content` §6.2, `notification` §6.3, topic Kafka §9                                                                         |

Mỗi migration theo checklist ở `backend-plan.md` §4.3 (`lock_timeout`, `CREATE INDEX CONCURRENTLY` cho bảng đã có dữ liệu, tương thích ngược với bản trước).
