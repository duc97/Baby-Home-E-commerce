# Trọn luồng mua hàng — kế hoạch (bản nháp 2026-12-07)

Bản nháp, chờ duyệt. Mục tiêu: một khách thật đi hết **xem → giỏ → đặt (COD hoặc online) → thanh toán → nhân viên giao → nhận hàng → tích điểm**, trên stack dev chạy như production (Envoy, Vault, mọi service trong container). Ba phần, làm theo thứ tự: **P1 dựng và kiểm stack** → **P2 checkout thật** → **P3 quản lý đơn trong admin**. Duyệt xong thì gộp vào `docs/frontend-steps.md` (bước mới 3.6, 3.7) và `docs/frontend-remaining-plan.md`, rồi xoá file này.

Backend **đã có** (không cần làm thêm): `createOrder` (Idempotency-Key, giữ kho 20 phút, COD → `CONFIRMED`, online → `PENDING_PAYMENT` + `paymentRedirectUrl`, hết 15 phút → `CANCELLED`), voucher, điểm, quà tặng, flash sale; sandbox thanh toán dev (`POST /sandbox/pay/{paymentId}/success|fail` trên `payment`); `viewer.order/orders/loyalty`; nhân viên: `GET /admin/api/v1/orders?status=`, `GET /admin/api/v1/orders/{id}`, huỷ, ghi vận đơn, ghi trạng thái vận đơn, nhập bảng kê COD; `DELIVERED` → tích điểm; `RETURNED` → nhập kho + hoàn/đóng tiền; thông báo qua `notification` (dev: sender `log`).

Backend **không có**, plan này **không** làm: phí ship (luôn 0 tới B7.4c), API xem trước giảm giá, khách tự huỷ đơn, VNPay thật (B7.2 PR3), webhook hãng vận chuyển (B7.4c).

---

## P1 — Dựng stack sạch và kiểm từng tầng

**Vì sao trước**: phần frontend từ 3.4 trở đi chưa từng chạy với backend thật; viết checkout trên nền chưa kiểm là chồng lỗi lên lỗi.

### P1.1 Dựng lại (bạn làm — có key/token)

Volume Postgres hiện có trước B9.2 (`pg_hba` còn `trust`, thiếu database `unleash`): script init chỉ chạy trên volume rỗng, nên phải dựng lại.

```bash
cd infra
docker compose --profile apps down -v          # xoá MỌI dữ liệu dev, kể cả Vault
docker compose up -d
scripts/vault.sh init && scripts/vault.sh unseal && scripts/vault.sh setup
scripts/dev-up.sh                               # image, apps, verify, seed
```

Sau đó tạo nhân viên ADMIN đầu tiên theo `infra/README.md` "Staff sign-in" (`-bootstrap-admin`, SĐT nhập qua stdin, rồi `-enroll-passkey`).

### P1.2 Kiểm từng tầng (mình làm; chỉ đọc log/HTTP, không đụng secret)

| Tầng | Kiểm | Đạt khi |
| --- | --- | --- |
| Container | `docker compose --profile apps ps` | mọi service `healthy`, không cái nào restart |
| Vault → DB | `vault.sh verify` | ok cho mọi agent |
| Gateway | `POST /api/graphql` qua Envoy (Home, persisted hash) | `200` + có sản phẩm từ seed |
| Trusted documents | gateway image build **sau** lần `pnpm generate` cuối | mọi document của storefront (kể cả `CreateOrder`) có trong `documents.json` của image |
| Storefront qua Envoy | `/vi`, `/vi/catalog`, `/vi/product/<slug>`, `/vi/article`, `/sitemap.xml` | `200`, HTML có dữ liệu thật; `Cache-Control` đúng loại trang |
| Đăng nhập | `pnpm dev` (:3000) → `/vi/login` → OTP (mã trong log `user`, sender `log`) | đủ 3 cookie; header đổi icon tài khoản |
| Giỏ | thêm khi khách → đăng nhập → giỏ còn nguyên; đổi số lượng; xoá; đổi giá rồi thêm | tiêu chí 3.4; `PRICE_CHANGED` hiện đúng giá mới |
| Tài khoản | thêm địa chỉ (tỉnh → phường), bé (chưa consent → `CONSENT_REQUIRED`), consent, tải dữ liệu | phản ánh đúng sau reload |
| Refresh 3 tab | chờ access token hết hạn (15 phút), thao tác ở cả 3 tab | Network: **một** `POST /api/v1/auth/refresh` |
| Admin | `http://localhost:8088/admin` → passkey → mở sản phẩm theo id, đổi giá, nhập kho | ghi được, có dòng `admin_audit_log` |

Lỗi tìm được: sửa ngay, mỗi lỗi một commit `fix(...)`, kèm test nếu là logic. **Xong khi**: cả bảng đạt; ghi kết quả (kể cả lỗi đã sửa) vào `docs/frontend-steps.md` dưới 3.4/3.4b.

**Rủi ro đã biết**: image storefront đóng cứng rewrite `/api` lúc build → gọi thẳng `:3002` thì `/api` không tới gateway (qua Envoy thì đúng); mọi trang công khai có `Set-Cookie: NEXT_LOCALE` (không chặn chạy, chặn CDN — để sau).

---

## P2 — Checkout thật (storefront)

### P2.0 Thiết kế

- **Route**: `/[locale]/checkout` (đặt hàng), `/[locale]/checkout/result` (sau thanh toán online), `/[locale]/order/[id]` (chi tiết đơn, cũng là trang "đặt thành công"). Cả ba `private, no-store`, noindex (đã có trong `next.config.ts`/`robots.ts` cho `/checkout`, `/order`). Chưa đăng nhập → `/login?next=…` rồi quay lại; `next` chỉ nhận đường dẫn nội bộ bắt đầu bằng một `/` (chống open redirect).
- **Trang giỏ** bỏ khối giao hàng/thanh toán mock, còn danh sách + tóm tắt + nút "Đặt hàng" → `/checkout`. Khách chưa đăng nhập bấm → đăng nhập → giỏ được merge (đã có) → `/checkout`.
- **Dữ liệu** lấy ở client: giỏ server (`useCart`), `Profile.addresses`, `viewer.loyalty`. **Không tính giảm giá ở client**: không có API xem trước, mọi quy tắc (voucher, điểm ≤ 50%/dòng, sữa công thức, quà, flash sale) chỉ backend biết. Trang hiện **tạm tính** (Σ giá × số lượng), dòng "Giảm giá, điểm và quà được áp dụng khi đặt hàng", phí ship "Miễn phí". Tổng thật hiện trên trang đơn.
- **Idempotency-Key** — trọng tâm của thiết kế:
  - Sinh `crypto.randomUUID()` khi khách bấm "Đặt hàng" lần đầu cho **một nội dung** (dòng + địa chỉ + phương thức + ghi chú + voucher + điểm + locale).
  - Giữ key trong `sessionStorage` cùng dấu vân tay nội dung (JSON sắp khoá ổn định). Bấm lại với **cùng nội dung** (sau timeout/mất mạng/reload giữa chừng) → **cùng key** → backend trả đúng đơn cũ, không bao giờ đơn thứ hai. Nội dung đổi → key mới.
  - Refusal (`userErrors`) giải phóng key ở backend: gửi lại cùng key là đúng hợp đồng; nội dung đã đổi thì key mới theo quy tắc trên — cả hai đều an toàn.
  - `IDEMPOTENCY_IN_PROGRESS` → chờ 1 s, 2 s, 4 s (tổng ~10 s) rồi gửi lại cùng key; vẫn vậy thì báo "đơn đang xử lý" + link "Đơn hàng của tôi".
  - `IDEMPOTENCY_KEY_REUSED` = lỗi của client → xoá key, báo lỗi chung, không tự thử lại.
  - Xoá key khi đã có đơn.
- **`gql()`** thêm tham số `headers` tuỳ chọn (gửi `Idempotency-Key`). Lần thử lại do refresh (`UNAUTHENTICATED`/`CSRF`) dùng lại cùng header — an toàn vì cùng key.
- **Lỗi mạng/timeout** khi `createOrder` **không** phải thất bại: nút đổi thành "Thử lại" (cùng key). Khách rời trang rồi quay lại với cùng nội dung → cùng key → nhận lại đơn.
- **Giỏ sau khi có đơn**: backend không xoá giỏ. Client gọi `removeCartItem` cho đúng các SKU vừa đặt (tuần tự), **kể cả đơn online đang chờ thanh toán** (kho đã giữ cho đơn). Đơn online thất bại/hết hạn → nút "Thêm lại vào giỏ" (từ `order.lines`; `PRICE_CHANGED` đi qua thông báo giỏ đã có).
- **Thanh toán online**: lưu `order.id` vào `sessionStorage` **trước** khi chuyển trang, rồi `window.location.assign(paymentRedirectUrl)`. Trang kết quả lấy id theo thứ tự `?order=` → `sessionStorage` → `viewer.orders(first: 1)` (đúng hợp đồng trong mô tả `viewer.order`). Hỏi `viewer.order(id)` mỗi 2.5 s, tối đa 2 phút: `CONFIRMED` → thành công; `CANCELLED` (`PAYMENT_FAILED`/`PAYMENT_EXPIRED`) → thất bại + "Thêm lại vào giỏ"; vẫn `PENDING_PAYMENT` → "Chưa nhận được kết quả, đơn tự huỷ sau 15 phút nếu chưa trả" + link đơn. Dừng hỏi khi tab ẩn, tiếp khi hiện lại.
- **Sandbox dev**: `paymentRedirectUrl` của sandbox là đường dẫn tương đối `/sandbox/pay/{paymentId}`; kết quả là `POST …/success|fail` trên `payment` (:8086). Thêm trang dev `app/sandbox/pay/[id]/page.tsx` (ngoài `[locale]`; 404 khi `NODE_ENV=production` hoặc thiếu `PAYMENT_SANDBOX_URL`), hai nút gọi `POST /sandbox-api/pay/{id}/{result}` — rewrite **chỉ có khi đặt `PAYMENT_SANDBOX_URL`** — rồi chuyển tới `/checkout/result`. VNPay thật (B7.2 PR3) dùng `vnp_ReturnUrl` = `/<locale>/checkout/result`: trang kết quả không đổi gì.
- **Ánh xạ `userErrors`** (messages vi/en, mỗi mã một câu kèm hành động):

  | Mã | UI |
  | --- | --- |
  | `PRICE_CHANGED` | đánh dấu dòng `skuId`, hiện `currentPrice`, nút "Đồng ý giá mới" (đổi `expectedUnitPrice` → nội dung đổi → key mới) |
  | `PURCHASE_LIMIT_EXCEEDED` | dòng flash sale: "Đã mua tối đa giá sale, mua tiếp với giá {currentPrice}?" |
  | `SKU_UNAVAILABLE`, `OUT_OF_STOCK` | đánh dấu dòng, nút về giỏ để sửa |
  | `ADDRESS_NOT_FOUND` | tải lại sổ địa chỉ, chọn lại |
  | `VOUCHER_*` | lỗi ngay dưới ô voucher (5 mã) |
  | `POINTS_INSUFFICIENT`, `POINTS_NOT_APPLICABLE` | lỗi dưới ô điểm, gợi ý số điểm hiện có |
  | `BAD_USER_INPUT` (GraphQL error) | lỗi chung; validate trước ở client để không xảy ra: ≤ 100 dòng, ghi chú ≤ 500, voucher `^[A-Z0-9-]{4,32}$` sau khi viết hoa, điểm 0…số dư |
  | `RATE_LIMITED` (có `Retry-After`) | "Thao tác quá nhanh, thử lại sau {n} giây" |

- **Không có địa chỉ** → form thêm ngay trong checkout (tách form của `AddressTab` thành `AddressForm` dùng chung).
- **Dòng không mua được** (`buyable=false`, `qty > availableQty`) → chặn nút đặt, chỉ rõ dòng nào (logic ở trang giỏ chuyển thành hàm thuần dùng chung).
- **Riêng tư/bảo mật**: không ghi địa chỉ/SĐT vào `sessionStorage` hay console, chỉ id đơn và key; `customerNote` hiển thị như text; nút đặt `disabled` khi đang gửi (key là lớp chống bấm đôi thứ hai).
- **a11y**: lỗi `role="alert"` + focus tới lỗi đầu tiên; phương thức thanh toán là `<fieldset>`/`<legend>`; trạng thái chờ ở trang kết quả `aria-live="polite"`.

### P2.1 PR — nền: logic thuần + test (làm được ngay, không cần stack)

`lib/checkout.ts` (không import `@nhabe/api-client`, để `node --test` chạy):
- `fingerprint(input)`, `idempotencyKeyFor(input, storage)`, `forgetKey(storage)`.
- `blockingLines(lines)`, `validateCheckout(input, balance)`.
- `nextPoll(state, order, elapsedMs)` — máy trạng thái trang kết quả (`waiting` / `succeeded` / `failed` / `timedOut`).
- `safeNext(path)`.

`lib/checkout.test.ts`: cùng nội dung → cùng key qua "reload" (storage giả); đổi một trường → key mới; xoá key sau đơn; voucher viết thường được chuẩn hoá; điểm âm/vượt số dư bị chặn; máy trạng thái đủ 4 nhánh và dừng đúng 2 phút; `safeNext` từ chối `//evil.com`, `https://…`, `/\evil`.

`lib/gql.ts`: tham số `headers` tuỳ chọn.

### P2.2 PR — trang checkout + đặt hàng

- `AddressForm` dùng chung.
- `/[locale]/checkout`: tóm tắt giỏ, chọn địa chỉ (mặc định = `isDefault`), phương thức (COD; online = `VNPAY`/`MOMO`/`ZALOPAY`, dev đều qua sandbox), ghi chú, voucher, điểm (hiện số dư), nút đặt; mọi nhánh ở P2.0.
- `CreateOrder`: thêm field cần cho trang đơn (document đã có, loadtest gọi theo tên nên giữ tên).
- COD/`ZERO_TOTAL` → bỏ dòng đã đặt khỏi giỏ → `/order/{id}?placed=1`. Online → bỏ dòng → lưu id → `paymentRedirectUrl`.
- Trang giỏ bỏ khối mock; "Đặt hàng" → `/checkout` (khách → `/login?next=/checkout`); `LoginForm` đọc `next` qua `safeNext`, mặc định `/account`.

### P2.3 PR — kết quả thanh toán, trang đơn, sandbox

- `/[locale]/checkout/result` theo P2.0.
- `/[locale]/order/[id]`: `viewer.order(id)` (null → "không tìm thấy đơn"), số đơn, trạng thái (nhãn cho mọi giá trị trong mô tả `Order.status`; giá trị lạ hiện nguyên văn), dòng + giảm giá + điểm + tổng, địa chỉ, vận đơn (hãng + mã + trạng thái), lý do huỷ; `?placed=1` thêm lời cảm ơn. Tab "Đơn hàng" của tài khoản link tới đây.
- Trang sandbox dev + rewrite có điều kiện.
- Messages vi/en; thêm test kiểm hai file messages đủ khoá như nhau (chép từ admin).

### P2.4 Kiểm ("Xong khi")

1. COD: giỏ 2 dòng → đặt → trang đơn `CONFIRMED`, giỏ rỗng, log `notification` có tin `order.confirmed`, kho giảm (admin → tồn kho).
2. Online sandbox `success` → thành công trong ≤ 5 s; `fail` → thất bại, "Thêm lại vào giỏ" khôi phục giỏ; bỏ mặc 15 phút → `CANCELLED / PAYMENT_EXPIRED`, kho trả lại.
3. Bấm "Đặt hàng" 2 lần thật nhanh; offline ngay sau khi bấm rồi online + "Thử lại"; reload giữa chừng rồi đặt lại → **luôn đúng một đơn** (kiểm `viewer.orders` và DB `order`).
4. Đổi giá SKU (admin) khi đang ở checkout → `PRICE_CHANGED` đúng dòng → "Đồng ý giá mới" → đặt với giá mới (= tiêu chí 6.4).
5. Voucher hợp lệ/hết hạn/chưa đủ tối thiểu; điểm vượt số dư; flash sale vượt hạn mức → đúng thông báo, không đơn nào bị tạo.
6. Chỉ bàn phím: chọn địa chỉ, phương thức, đặt được.
7. `pnpm test`, `tsc`, `lint`, `build`; gateway image rebuild với `documents.json` mới.

---

## P3 — Quản lý đơn trong admin

API (đọc `backend/services/gateway/internal/staffapi/stafforder.go` và proto admin của `order` cho hình dạng JSON chính xác — không đoán): `GET /admin/api/v1/orders?status=&pageToken=` (status bắt buộc, 50/trang), `GET /admin/api/v1/orders/{id}`, `POST /orders/{id}/cancel`, `POST /orders/{id}/shipments`, `POST /shipment-events`, `POST /cod-statements`. Tất cả cần ADMIN.

### P3.1 PR — danh sách + chi tiết

- `/[locale]/orders`: tab theo trạng thái (`CONFIRMED` mặc định = việc cần giao, `PENDING_PAYMENT`, `SHIPPED`, `DELIVERY_FAILED`, `RETURNING_TO_SENDER`, `DELIVERED`, `RETURNED`, `CANCELLED`), phân trang `pageToken`; cột số đơn / giờ đặt / tổng / phương thức (danh sách không có SĐT/địa chỉ — đúng thiết kế backend).
- `/[locale]/orders/[id]`: người nhận, SĐT, địa chỉ, dòng hàng, lịch sử trạng thái, vận đơn sống, tiền COD. Nút hành động chỉ hiện khi trạng thái cho phép (theo `model.CanMove` của `order`; server vẫn là bên quyết định).
- Nav "Đơn hàng" cho ADMIN.

### P3.2 PR — hành động

- **Huỷ**: hộp xác nhận nói rõ kho được trả và tiền online được hoàn tự động; lỗi `ORDER_NOT_CANCELLABLE` (còn chờ thanh toán), `ORDER_HAS_SHIPMENT` (còn vận đơn sống).
- **Ghi vận đơn**: hãng (GHN/GHTK/VIETTEL_POST), mã (`^[A-Z0-9.-]{1,40}$` sau khi viết hoa), cân nặng, phí; gửi lại cùng mã = cùng vận đơn.
- **Ghi trạng thái vận đơn**: chỉ các trạng thái kế tiếp hợp lệ, thời điểm (mặc định bây giờ, giờ VN, không cho tương lai); `DELIVERED` → khách được tích điểm; `RETURNED` → nhập kho + hoàn/đóng tiền (hộp xác nhận nói rõ không đảo được).
- **Bảng kê COD** `/[locale]/cod-statements/new`: hãng, mã bảng kê, kỳ (≤ 92 ngày, không quá hôm nay), tổng; dòng nhập bằng bảng hoặc dán CSV 2 cột (mã vận đơn, tiền); kiểm tổng dòng = tổng khai trước khi gửi; hiện `rejectedLines` theo dòng; `alreadyImported` và `STATEMENT_CONFLICT` (409) có thông báo riêng; nhắc nhập nhầm không đảo được.
- Mọi lệnh ghi có khoá tự nhiên để gửi lại an toàn (vận đơn theo mã, bảng kê theo hãng + mã); nút khoá khi đang gửi.

### P3.3 Kiểm

Đơn COD từ P2 → admin thấy ở `CONFIRMED` → ghi vận đơn → `PICKED_UP`/`IN_TRANSIT` (đơn → `SHIPPED`) → `DELIVERED` → storefront: trang đơn `DELIVERED`, điểm tăng → nhập bảng kê COD cho vận đơn đó → payment `COD_COLLECTED`. Nhánh: huỷ đơn chưa vận đơn → kho trả, khách thấy `CANCELLED / STAFF_CANCELLED`; huỷ khi có vận đơn → `ORDER_HAS_SHIPMENT`; giao thất bại → hoàn → `RETURNED` → kho trả. Mỗi lệnh ghi có dòng `admin_audit_log`. `lint`/`tsc`/`build`/`test` của admin.

---

## Thứ tự và khối lượng

```
P1.1 (bạn) → P1.2 → P2.1 → P2.2 → P2.3 → P2.4 → P3.1 → P3.2 → P3.3
```

P2.1 làm được ngay, không cần stack. Ước lượng: P1.2 ~nửa ngày (+ sửa lỗi phát sinh), P2 3 PR, P3 2 PR.

## Ngoài phạm vi, để quyết sau

- Khách tự huỷ đơn `CONFIRMED` chưa giao (cần API backend).
- Báo trong trang khi trạng thái đơn đổi (hiện chỉ thấy khi mở lại trang đơn; tin nhắn đi qua `notification`).
- Đánh giá sau `DELIVERED` (`createReview` đã có) và duyệt đánh giá trong admin (API đã có) — làm ngay sau P3 nếu muốn vòng đời trọn vẹn.
- Kill switch `checkout_disabled` qua Unleash (gateway đã đọc Unleash) cho sự cố production.
- Cookie `NEXT_LOCALE` và header cache trên trang lỗi (xem `frontend-remaining-plan.md`).
