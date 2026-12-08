# Frontend — kế hoạch cho phần còn tồn đọng (2026-12-07)

**Trạng thái (2026-12-07)** — code xong, chưa chạy với backend thật (stack dev cần dựng lại, xem `infra/scripts/dev-up.sh`):
- A: trang `/terms` (placeholder) + link từ form đăng nhập. Kịch bản 3 tab chưa thử.
- B: giỏ server (`lib/server-cart-store.ts`, `lib/use-cart.ts`), merge giỏ khách sau đăng nhập (`guestCartId`), thông báo `userErrors` (`CartNoticeToast`), nút lưu wishlist trên trang sản phẩm.
- C: trang tài khoản thật — hồ sơ + bé + thông báo, sổ địa chỉ (tỉnh → phường), đơn hàng + điểm (E1), wishlist, quyền riêng tư (consent, tải dữ liệu, xoá tài khoản).
- D: mock (nút đặt hàng ở trang giỏ, không gọi `createOrder`).
- F, G1, H, K: bài viết thật, `Cache-Control`, SEO (metadata, JSON-LD, sitemap, robots), Dockerfile standalone + service `storefront` trong compose + Envoy route `/`.
- L: `apps/admin` (passkey, nhân viên, sản phẩm, giá, kho, khuyến mãi, bài viết), xem `apps/admin/README.md`.
- Chưa: E2, G2, G3, I1, I3, J, K2, checkout thật. Vấn đề mở: next-intl gắn `Set-Cookie: NEXT_LOCALE` vào mọi trang (CDN sẽ không cache); header cache công khai cũng đi kèm trang lỗi 500.


Bản nháp, chờ duyệt. Bổ sung cho `docs/frontend-steps.md`: thêm các bước file đó chưa có (checkout, trang tài khoản thật, đơn hàng, bài viết thật, `apps/admin`) và sắp lại thứ tự theo những gì backend **đã có hôm nay**. Duyệt xong thì gộp vào `frontend-steps.md` và xoá file này.

Ký hiệu: **API** = backend đã có, làm được ngay · **Chờ** = bị chặn bởi bước backend/tài khoản ngoài · **PR** = ước lượng số PR nhỏ, mỗi PR một trạng thái chạy được.

## 0. Điều kiện chung trước mọi phase

- **Stack chạy được**: Vault unseal + `vault.sh setup` (bạn tự làm), build 8 image, `docker compose --profile apps up -d`, seed catalog + tỉnh/phường (`tools/catalogseed`, `tools/userseed`), `tools/contentseed`. Không có bước này thì mọi phase dưới đây chỉ kiểm được bằng test giả lập.
- **Quy tắc đã chốt, áp cho mọi phase**:
  - Mọi lệnh từ trình duyệt đi qua `lib/gql.ts` (`X-CSRF-Token`, refresh một lần khi `UNAUTHENTICATED`/`CSRF`).
  - Mỗi document mới phải **đăng ký trusted documents** cùng PR có UI dùng nó (không đăng ký trước: manifest chứa document chết, gateway ngoài dev từ chối document chưa đăng ký).
  - `userErrors` là kết quả bình thường, không phải lỗi: dịch `code` qua `messages/{vi,en}.json`.
  - Trang cá nhân (giỏ, tài khoản, checkout, đơn) là `no-store`, khung SSR, dữ liệu tải ở client (SSR không thấy cookie refresh).
- **Quyết định cần bạn chốt trước Phase B**: xem §Quyết định cuối file.

## Phase A — Chốt 3.4b (đăng nhập) · API · 1 PR

1. Chạy thật với gateway + user: OTP qua sender `log` (đọc mã trong log `user`), Turnstile khoá test.
2. Kịch bản 3 tab của tiêu chí 3.4b (chờ access token hết hạn, 15 phút).
3. Trang `/[locale]/terms/2026-09-01`: văn bản điều khoản tĩnh (vi/en), link từ form đăng nhập. Nội dung pháp lý là của bạn — mình dựng khung + placeholder.
4. Commit 3.4b.

**Xong khi**: tiêu chí 3.4b đạt trên trình duyệt; `POLICY_OUTDATED` thử bằng cách đổi `TERMS_VERSION` tạm thời.

## Phase B — 3.4 Giỏ hàng server + wishlist · API · 3 PR

- **B1 – Đọc giỏ server**: document `Cart` (`viewer.cart`, `CartLine.product(locale)`). `useCart()` chọn nguồn: chưa đăng nhập → `useCartStore` (localStorage, như hiện tại); đã đăng nhập → giỏ server. `CartBadge` và `/cart` dùng chung hook này. Dòng `buyable=false` hoặc `availableQty` < `qty` hiện cảnh báo, không cho checkout.
- **B2 – Mutation giỏ**: `AddToCart`, `SetCartItemQty`, `RemoveCartItem`. Optimistic: cập nhật UI ngay, thay bằng `cart` server trả về; `userErrors` → thông báo (`PRICE_CHANGED` kèm giá mới + nút "cập nhật giá", `OUT_OF_STOCK` kèm số còn, `SKU_UNAVAILABLE`, `LIMIT_REACHED`). `expectedUnitPrice` = `sku.price` của SKU đã chọn.
- **B3 – Merge sau đăng nhập + wishlist**: `guestCartId` (UUID, sinh một lần, lưu cùng giỏ khách); sau `signed-in` gọi `MergeCart`, **chỉ xoá giỏ cục bộ khi mutation trả về**, hiện `notes`; gọi lại cùng id an toàn (`alreadyMerged`). Đăng xuất → về giỏ khách rỗng. Wishlist: nút tim trên `ProductCard`/`PurchaseBox` (`AddToWishlist`/`RemoveFromWishlist`), tab wishlist trong tài khoản (`viewer.wishlist`). Chưa đăng nhập bấm tim → `/login?next=…`.

**Test**: unit cho optimistic update + map `userErrors`; merge không xoá giỏ khi lỗi mạng.
**Xong khi**: tiêu chí 3.4 (thêm khi chưa đăng nhập → đăng nhập → giỏ còn nguyên); hai tab cùng tài khoản thấy cùng giỏ sau reload; đổi giá trong DB → thêm giỏ hiện `PRICE_CHANGED` đúng giá mới.

## Phase C — Trang tài khoản thật · API · 4 PR

Thay `AccountDashboard` mock bằng dữ liệu `Profile`. Mỗi PR một tab:

- **C1 – Khung + hồ sơ**: tải `Profile` ở client, skeleton đúng kích thước; chưa đăng nhập → `/login?next=/account`. Đây là phần "khung rồi dữ liệu" còn thiếu của tiêu chí 3.4b.
- **C2 – Sổ địa chỉ**: thêm/sửa/xoá/đặt mặc định; chọn tỉnh → phường (`Provinces`, `Wards`), số điện thoại VN, `LIMIT_REACHED` (20). Form dùng lại cho checkout (Phase D).
- **C3 – Hồ sơ bé + consent**: màn consent từ `viewer.consents` (3 mục đích, mặc định chưa đồng ý, không tick sẵn); `CONSENT_REQUIRED` khi thêm bé → dẫn tới màn consent; rút `CHILD_DATA` → hộp thoại nói rõ xoá toàn bộ hồ sơ bé, hiện `childrenDeleted`. Tuỳ chọn thông báo (`UpdateNotificationPreferences`).
- **C4 – Dữ liệu & xoá tài khoản**: nút tải dữ liệu (`<a href="/api/v1/me/export" download>`, xử lý 429/401); xoá tài khoản 2 bước (`RequestAccountDeletionOtp` → `DeleteAccount`), `ROLE_HELD`; xong thì `signOut()` + về trang chủ.

**Xong khi**: mọi thao tác phản ánh đúng sau reload; access token hết hạn giữa chừng → thao tác vẫn thành công (một refresh); bàn phím dùng được mọi hộp thoại.

## Phase D — Checkout · API (online: sandbox dev; VNPay thật chờ B7.2) · 3 PR

Bước mới, `frontend-steps.md` chưa có. Route `/[locale]/checkout` (`no-store`, cần đăng nhập).

- **D1 – Trang checkout**: tóm tắt giỏ server, chọn địa chỉ (form C2 dùng lại), phương thức `COD` / online, ghi chú, voucher (`voucherCode`), điểm (`points`, hiện `viewer.loyalty`, 1 điểm = 10 ₫). **Chưa có phí ship (B7.4) và chưa có API xem trước giảm giá**: tổng cuối chỉ biết sau `createOrder` — nói rõ trên UI, không tự tính ở client.
- **D2 – Đặt hàng**: `CreateOrder` với header `Idempotency-Key` (UUID sinh **một lần cho mỗi lần bấm đặt**, giữ nguyên khi gửi lại cùng nội dung; nội dung đổi → key mới). Nút khoá khi đang gửi. Mất mạng/timeout → gửi lại **cùng key**. `userErrors`: `PRICE_CHANGED`/`PURCHASE_LIMIT_EXCEEDED`/`SKU_UNAVAILABLE` theo `skuId`, mã voucher/điểm, mã "đang xử lý" → chờ rồi gửi lại cùng key. Cần: đăng ký `createOrder` vào trusted documents (hiện chưa) và `gql()` nhận thêm header.
- **D3 – Sau đặt hàng**: COD → `/order/[id]` "đặt thành công". Online → `window.location = paymentRedirectUrl`; trang trả về hỏi `viewer.order(id)` mỗi 2–3 giây tới khi hết `PENDING_PAYMENT` (tối đa ~10 phút), hiện thành công / thất bại / hết hạn. Giỏ server sau khi đặt: kiểm khi làm xem backend có tự bỏ các dòng đã đặt không; không thì xoá ở client sau khi đơn được tạo.

**Xong khi**: đặt COD từ giỏ thật → đơn `CONFIRMED`; online qua sandbox `success` và `fail` đều về đúng trang; bấm đặt 2 lần nhanh / tắt mạng rồi bật → chỉ **một** đơn; đổi giá trong DB trước khi bấm → `PRICE_CHANGED`, không đặt theo giá cũ (= tiêu chí 6.4).

## Phase E — Đơn hàng & điểm · API (phần sau giao hàng chờ B7.4) · 2 PR

- **E1**: tab "Đơn hàng" (`viewer.orders`, phân trang `after`), `/[locale]/order/[id]` (dòng, giảm giá, địa chỉ, trạng thái, `cancelReason`), số điểm hiện có.
- **E2 – Chờ B7.4**: trạng thái giao hàng/`shipment` (mã vận đơn), đánh giá sau khi `DELIVERED` (`CreateReview`), hiển thị `reviews` trên trang sản phẩm. Khách tự huỷ đơn: backend chưa có mutation → không làm.

## Phase F — Bài viết thật · API · 1 PR

`/[locale]/article/[slug]` từ `article(slug, locale)` (block → component; slug cũ/ngôn ngữ khác → redirect sang slug đúng; không có → 404), trang danh sách `articles` có phân trang, khối bài viết ở trang chủ. Xoá mock bài viết. Language switcher dùng `slugs` của bài (bài viết có slug theo locale, khác sản phẩm — xem bước 2.4).

## Phase G — Cache, ảnh, CDN (Giai đoạn 4) · 3 PR

- **G1 = 4.1** `Cache-Control` theo route (`s-maxage=60, stale-while-revalidate=600` công khai; `no-store` giỏ/tài khoản/checkout/đơn/đăng nhập). Kiểm bằng `curl -I`. **API**.
- **G2 = 4.3** ảnh: custom loader `next/image` → imgproxy. **Chờ**: imgproxy chưa có trong compose, chưa có ảnh thật (S3 ở B9.2). Làm loader + `width/height` trước.
- **G3 = 4.4** CDN. **Chờ** tài khoản Cloudflare (B9.3 PR2).

## Phase H — SEO (Giai đoạn 5) · 2 PR · API

- **H1 = 5.1 + 5.2**: `generateMetadata` theo sản phẩm/bài viết/locale (title, description, OG); JSON-LD `Product`/`Offer`/`BreadcrumbList`, `Article`.
- **H2 = 5.3**: `sitemap.ts` (vi + en, sản phẩm qua `products` phân trang, bài viết qua `articles`), `robots.ts` (chặn `/cart`, `/account`, `/checkout`, `/login`, `/order`), canonical.

## Phase I — Chất lượng (Giai đoạn 6) · 3 PR

- **I1 = 6.1** a11y: axe trên mọi trang + các hộp thoại mới; contrast `#A89086`/`#B4A196`; luồng mua hàng chỉ bằng bàn phím.
- **I2 = 6.2** Playwright: xem → thêm giỏ → đổi số lượng → xoá → đăng nhập (OTP đọc từ log dev) → checkout COD. Chạy local (CI hoãn). **Dependency mới `@playwright/test` — cần bạn đồng ý.**
- **I3 = 6.3** web-vitals. **Chờ** endpoint nhận số liệu (có thể dùng chung `/api/v1/events` của B8.5).
- 6.4 (bảo vệ giá) được Phase B + D phủ.

## Phase J — Tracking (3.5) · Chờ B8.5 + B8.7 · 2 PR

Như `frontend-steps.md` 3.5. Banner consent dùng chung `PERSONALIZATION` của C3.

## Phase K — Đóng gói (Giai đoạn 7) · 2 PR

Điều chỉnh theo quyết định "Compose một máy, k8s để sau":
- **K1**: `output: 'standalone'`, image (Bazel `rules_oci` hay Dockerfile tạm — §Quyết định), `/api/health`, service `storefront` trong compose (`apps` profile, healthcheck, network `front`, Envoy route `/` → storefront), mọi URL lấy từ env (7.3).
- **K2 = 7.4**: rolling update không 5xx — với Compose một máy cần 2 bản storefront sau Envoy. Đo bằng `curl` liên tục.

## Phase L — `apps/admin` · API (trừ quản lý đơn) · ~7 PR

Staff-api đã có: đăng nhập passkey, nhân viên, catalog, giá/lịch giá/combo, nhập kho/kiểm kho, voucher/flash sale, bài viết. **Chưa có API quản lý đơn hàng** (xem/đổi trạng thái/hoàn tiền) — chờ backend.

- **L1 – Dựng app**: Next.js ở `apps/admin`, `basePath: /admin` sau Envoy cùng origin với storefront (từ 2026-12-07; trước đó cổng 3001 + rewrite `/admin/api/*` → `:8083`), Tailwind dùng lại token.
- **L2 – Đăng nhập passkey**: `/admin/api/v1/auth/*` (WebAuthn), đăng ký passkey bằng mã enroll + OTP, đăng xuất, phiên hết → trang đăng nhập.
- **L3 – Nhân viên** (ADMIN): danh sách, cấp/thu vai trò, tạo mã enroll; xử lý yêu cầu "đăng nhập passkey trong 15 phút".
- **L4 – Sản phẩm**: danh sách/tạo/sửa, bản dịch + slug, trục biến thể → SKU, trạng thái; `version` lạc quan → xung đột hiện "đã có người sửa, tải lại".
- **L5 – Giá & combo**: đổi giá (xác nhận khi > 50%), lịch giá CAMPAIGN, combo.
- **L6 – Kho**: phiếu nhập (lô, hạn dùng), kiểm kho, tồn theo sản phẩm; id phiếu sinh ở client để gửi lại an toàn.
- **L7 – Khuyến mãi & nội dung**: voucher (công khai/riêng theo SĐT), flash sale; tác giả/thẻ/bài viết (nháp → xuất bản → lưu trữ), editor theo block `ArticleBlock`.

**Xong khi** (mỗi PR): thao tác thật qua staff-api, có dòng audit tương ứng trong `admin_audit_log`.

## Thứ tự và phụ thuộc

```
A ─► B ─► D ─► E1
     └─► C ─┘
F, H, G1: độc lập, chen vào lúc nào cũng được
I1/I2 sau D · K sau I2 · L song song với B–E nếu có người thứ hai
Chờ ngoài: G2 (imgproxy/ảnh), G3 (Cloudflare), E2 (B7.4), J (B8.5/B8.7), I3 (endpoint), VNPay thật (B7.2), quản lý đơn trong admin
```

Ước lượng: ~33 PR nhỏ; làm được ngay (A–F trừ E2, G1, H, I1–I2, K, L) ~28.

## Quyết định đã chốt (2026-12-07)

1. Không thêm TanStack Query: `lib/gql.ts` + zustand.
2. `apps/admin` là app độc lập (package.json riêng, không pnpm workspace, không `package.json` ở root).
3. Admin song ngữ vi + en, giống storefront.
4. Không thêm Playwright: Phase I2 bỏ, kiểm tay theo tiêu chí "Xong khi".
5. Image storefront: Dockerfile multi-stage theo mẫu `output: "standalone"` chính thức của Next.js (chuẩn cho Next; `rules_oci` cần dựng `aspect_rules_js` cho cả cây JS, tốn công mà không lợi gì hơn ở quy mô một máy).
6. Trang điều khoản: placeholder do đội dev viết, ghi rõ "bản tạm thời".
7. Checkout (Phase D) tạm để mock: nút đặt hàng ở trang giỏ là bản demo, không gọi `createOrder` và không xoá giỏ server.
