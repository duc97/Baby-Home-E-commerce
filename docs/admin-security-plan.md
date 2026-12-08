# Kế hoạch tăng bảo mật cho khu quản trị (admin) — chuẩn production

Ngày: 2026-12-08. Trạng thái: **bản chốt** — quyết định ở §5, đã qua review bảo mật (`/security-audit`) và phản biện
(§7). Ràng buộc cố định: admin **chung origin** với storefront (`/admin` sau cùng Envoy, `backend-steps.md` ghi chú
2026-12-07) — không tách host.

## 0. Tóm tắt

Chung origin nghĩa là: **một lỗ XSS ở bất kỳ trang storefront nào = mã độc chạy cùng origin với admin**. Nó gửi được
request tới `/admin/api/*` kèm cookie quản trị của người đang đăng nhập (đọc lẫn ghi), mở được `/admin` trong tab mới
và điều khiển tab đó, bật được hộp thoại passkey. `SameSite`, `Sec-Fetch-Site`, CSRF token đều không chặn được, vì
request hợp lệ về mặt trình duyệt. Kế hoạch đánh theo ba hướng:

1. **Giảm xác suất có XSS** — CSP, header, cấm HTML thô, chặn service worker (P1).
2. **Cô lập và giới hạn thiệt hại khi XSS đã xảy ra** — cắt quan hệ opener giữa storefront và tab admin (P1), xác
   nhận passkey theo từng thao tác ghi nguy hiểm (P2), bảo vệ dữ liệu cá nhân khi đọc (P2b), duyệt hai người cho
   thao tác cực nhạy (P3), công tắc đóng băng ghi (P6).
3. **Thu hẹp ai tới được admin và phát hiện nhanh** — quản lý passkey (P4), phiên (P5), cảnh báo (P6), Cloudflare
   Access kiểm tại origin (P7).

**Trần bảo mật, nói thẳng**: chung origin thì không cô lập hoàn toàn được. Sau kế hoạch này, một XSS ở storefront
trong lúc admin đang đăng nhập có thể: đọc dữ liệu đã che (không đọc hàng loạt được, P2b), và lừa admin chạm khoá cho
**một** thao tác mỗi lần chạm (P2). Rào duy nhất đứng vững trước cả kịch bản đó là **duyệt hai người (P3)**.

## 1. Hiện trạng (đã kiểm trong code)

| Đã có | Ở đâu |
|---|---|
| Passkey bắt buộc khi đăng ký: UV required, resident key; không password cho admin | `user/internal/service/adminauth.go:76` |
| Token admin riêng (`aud=admin`, khoá `admin_jwt_keys`), service đích tự kiểm role | `go-common/authn`, catalog/order/content |
| Phiên admin trong Redis: idle 30 phút, tối đa 8 giờ; `AuthorizeStaff` kiểm phiên sống + role trong Postgres ở **mọi** lời gọi (cả đọc) | `model/passkey.go:14-15`, `gateway/internal/auth/staffcatalog.go:158` |
| Thay đổi nhân sự cần đăng nhập passkey ≤ 15 phút | `service/staff.go:58` |
| Tối đa 5 ADMIN, không thu hồi ADMIN cuối cùng | `repository/roles.go` |
| `admin_audit_log` trong cùng transaction, runtime role bị `REVOKE UPDATE, DELETE` | `go-common/audit`, `database-design.md` §1.1 |
| staff-api: strict same-origin **cho POST/PATCH** (GET dựa vào `SameSite=Strict`), JSON bắt buộc, cookie `__Host-admin-*` `Strict`, giới hạn theo IP cho begin | `gateway/internal/auth` |
| Edge: X-Edge-Secret + IP thật trên `/admin/api`, `/admin` không nhận secret | `infra/envoy/envoy.yaml`, `edge-test.sh` |
| FE: chỉ 1 `dangerouslySetInnerHTML` (JSON-LD, đã escape `<`); không có service worker; không có tham số `returnTo` | `components/seo/JsonLd.tsx` |

**Chưa chắc**: UV lúc *đăng nhập* — `BeginDiscoverableLogin()` không truyền option (`adminauth.go:290`), dựa vào mặc
định của config → thêm test chứng minh UV=false bị từ chối (P2).

**Chưa có**: CSP/COOP/HSTS; trang admin đang **prerender tĩnh** (`generateStaticParams` ở `admin/app/[locale]/layout.tsx`)
và không có `Cache-Control`; step-up theo thao tác; bảo vệ đọc; duyệt hai người; tự quản lý passkey; cảnh báo sự kiện
admin; công tắc đóng băng; Cloudflare Access.

## 2. Mô hình đe doạ

| # | Đe doạ | Hướng chặn |
|---|---|---|
| T1 | XSS ở storefront gọi `/admin/api` bằng phiên admin (ghi) | P2, P3, P6 (kill switch) |
| T1b | XSS ở storefront **đọc** đơn hàng/SĐT/địa chỉ/danh sách nhân sự hàng loạt | P2b |
| T1c | XSS ở storefront mở tab `/admin` và điều khiển nó (sửa `fetch`/`credentials.get`, giả màn xác nhận) | P1 (COOP `noopener-allow-popups`) |
| T1d | XSS tự lưu trú (service worker, localStorage dùng chung) | P1 (chặn SW), P1 (validate localStorage) |
| T2 | XSS trong chính app admin | P1 (CSP nonce), P2 |
| T3 | Clickjacking trang admin | P1 (`frame-ancestors 'none'`) |
| T4 | Passkey đồng bộ bị chiếm (tài khoản iCloud/Google) — **rủi ro chấp nhận** (§5) | P4, P6 |
| T5 | Một ADMIN bị chiếm/làm bậy: tự cấp, thu hồi đồng nghiệp để độc chiếm | P3, P6 |
| T6 | Dò/tấn công trang đăng nhập admin từ Internet | P7 |
| T7 | Phiên bị bỏ quên trên máy chung | P5 |
| T8 | Chuỗi cung ứng JS | P8 |

## 3. Các giai đoạn

Mỗi giai đoạn là một hoặc vài commit độc lập, có tiêu chí kiểm chứng. Ước lượng theo ngày công.

### P1 — Header, CSP, cô lập tab admin (≈ 3 ngày)

**Admin phải render động trước.** Bỏ `generateStaticParams` ở layout admin (hoặc gọi `connection()`), đặt
`Cache-Control: private, no-store` cho mọi `/admin/*` (Next `headers()`), và quy tắc CDN bypass cho `/admin*` khi có
Cloudflare. Thiếu bước này, CSP nonce làm hỏng app (trang tĩnh không có nonce).

**Header ở Envoy**, đặt ở cấp virtual host (một chỗ, không lặp trên từng route), **không ghi đè** header upstream đã
đặt (`append_action: ADD_IF_ABSENT`): `X-Content-Type-Options: nosniff`,
`Referrer-Policy: strict-origin-when-cross-origin`, `Permissions-Policy: camera=(), microphone=(), geolocation=()`,
`Cross-Origin-Opener-Policy: same-origin` (mặc định cho storefront). HSTS: chỉ production, sau khi HTTPS ổn và đã liệt
kê mọi subdomain trước khi bật `includeSubDomains`.

**Cắt opener giữa storefront và admin (T1c).** Mọi document dưới `/admin` gửi
`Cross-Origin-Opener-Policy: noopener-allow-popups` (do app admin đặt, Envoy không ghi đè): khi storefront dùng
`window.open('/admin/…')`, nó không giữ được handle tới tab admin dù cùng origin. Giá trị này hiện chỉ Chromium hỗ trợ
→ **chính sách nhân sự: dùng Chrome/Edge bản mới cho admin**; app admin hiện cảnh báo chặn nếu trình duyệt không hỗ
trợ (kiểm `window.opener` + UA).

**Chặn service worker (T1d)**: Envoy trả 403 cho request có header `Service-Worker: script` (repo không dùng SW).

**CSP admin — nonce, enforce.** `apps/admin/proxy.ts` sinh nonce mỗi request (đúng hướng dẫn
`node_modules/next/dist/docs/01-app/02-guides/content-security-policy.md`):

```
default-src 'self'; script-src 'self' 'nonce-…' 'strict-dynamic'; style-src 'self' 'nonce-…';
style-src-attr 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self';
object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; upgrade-insecure-requests
```

`style-src-attr 'unsafe-inline'` vì React render thuộc tính `style="…"` phía server (vd. màu icon). Trusted Types
(`require-trusted-types-for 'script'`) chỉ ở **Report-Only** — app không render HTML thô nên chi phí enforce không
đáng.

**CSP storefront — Report-Only trước, enforce sau 7 ngày không vi phạm hợp lệ.** Trang `private, no-store`: nonce
thật. Trang công khai cache CDN 60 s: nonce đi kèm HTML được cache (dùng lại trong 60 s — rủi ro còn lại, ghi nhận).
Bổ sung `signup`, `forgot-password` vào quy tắc `private, no-store` hiện có (`storefront/next.config.ts:27` đang thiếu).

**Nơi nhận báo cáo CSP**: handler riêng `POST /api/v1/csp-report` ở gateway — nhận
`application/csp-report` và `application/reports+json` (bộ decode chung chỉ nhận `application/json`), body ≤ 8 KiB,
giới hạn theo IP, **không log nội dung**, chỉ tăng counter `csp_violation_total{directive}`.

**Quy tắc code**:
- ESLint `react/no-danger` = error ở cả hai app; ngoại lệ duy nhất `JsonLd.tsx`. Nội dung bài viết/đánh giá/sản phẩm
  chỉ render dạng block có kiểu.
- Dữ liệu admin đọc từ `localStorage` (vd. `nhabe_admin_recent_products`, `admin/lib/catalog.ts`) phải validate định
  dạng id trước khi dùng (storefront XSS ghi được vào đó).
- Storefront không bao giờ chuyển tiếp hay log header `Cookie` thô (cookie `__Host-admin-*` `Path=/` đi kèm mọi
  request storefront).
- Mọi tham số chuyển hướng sau này (`returnTo`…) chỉ nhận đường dẫn nội bộ từ allowlist.

**Kiểm chứng**: `edge-test.sh` kiểm header trên `/`, `/vi/account`, `/admin/vi` (COOP admin = `noopener-allow-popups`,
không bị Envoy ghi đè), và `Service-Worker: script` → 403; HTML admin có `nonce=` trên mọi `<script>`, `Cache-Control`
no-store; trình duyệt không lỗi CSP ở các luồng chính; kiểm tay `window.open('/admin/vi')` từ console storefront trả
handle không truy cập được document.

### P2 — Xác nhận passkey theo từng thao tác ghi nguy hiểm (≈ 5 ngày) · lõi

Mỗi thao tác nguy hiểm cần một chữ ký passkey mới, ràng buộc với **đúng request** sẽ gửi. Thay quy tắc
`AdminGrantFreshness` (15 phút) cho các thao tác nhân sự.

**Luồng**
1. App admin bấm "Lưu" → hiện màn xác nhận ghi rõ thao tác → `POST /admin/api/v1/auth/step-up/begin
   {method, path, bodyHash}` với `bodyHash = base64url(sha256(raw body bytes))` — chính các byte app sẽ gửi.
2. Gateway → `user.BeginStepUp` (danh tính từ `X-Staff-Token`): `user` tạo challenge 32 byte, lưu Redis
   `admin:stepup:<id>` = `{userId, sid, binding = sha256(method ‖ path ‖ bodyHash), challenge}` TTL 2 phút, trả
   `{id, options}` (`allowCredentials` = khoá của chính người đó, `userVerification: required`).
3. `navigator.credentials.get()` → `POST …/step-up/finish {id, assertion}` → `user.FinishStepUp`: kiểm chữ ký, UV,
   sign counter, phiên còn sống, `userId/sid` khớp → trạng thái `verified` (vẫn TTL 2 phút).
4. App gửi request thật, **đúng các byte đã băm**, kèm header `X-Step-Up: <id>`.
5. Middleware `requireStepUp` ở gateway (gắn theo bảng route, xem dưới) đọc body (đã giới hạn kích thước), tính
   `binding` từ `r.Method`, `r.URL.Path` (sau chuẩn hoá của Envoy) và sha256 của **byte thô**, gọi
   `user.ConsumeStepUp{id, binding}`; `user` kiểm `userId/sid` từ `X-Staff-Token` khớp bản ghi, khớp `binding`, rồi
   xoá khoá **nguyên tử** (Lua `GET`+so khớp+`DEL`). Không khớp → `403 STEP_UP_REQUIRED`. Body được trả lại cho
   handler phía sau nguyên vẹn.
6. Audit ghi thêm `step_up_id`. **Step-up đã tiêu kể cả khi lời gọi phía sau thất bại** (vd. xung đột `version`) — app
   phải xin step-up mới khi thử lại.

Không còn "canonical JSON": băm byte thô nên Go và TS không cần cùng một cách sắp xếp khoá.

**Route cần step-up** (một bảng trong gateway; test liệt kê mọi route ghi đã đăng ký và fail nếu route nằm trong danh
sách mà thiếu middleware, hoặc route ghi mới chưa được phân loại):
- Nhân sự: cấp/thu hồi role, cấp mã enroll.
- Giá: đổi giá, tạo/kết thúc lịch giá, tạo combo.
- Khuyến mãi: tạo voucher, đổi giới hạn dùng, gán/bỏ gán voucher theo SĐT, tạo flash sale, tạo gift rule.
- Đơn/tiền: huỷ đơn, nhập sao kê COD.
- Kho: điều chỉnh tồn (`inventory/adjustments`). Nhập hàng, sửa bài viết: không (đã chốt).
- Passkey: thu hồi khoá (P4).

**Bảo vệ endpoint step-up**: begin giới hạn 10/phút mỗi phiên; chỉ **chữ ký sai** (không tính huỷ hộp thoại hay hết
hạn) mới đếm, 5 lần liên tiếp → huỷ phiên + cảnh báo P6.

**Rủi ro còn lại (ghi trung thực)**: XSS ở storefront vẫn tự gọi begin/finish và bật hộp thoại passkey ngay trên tab
storefront; hộp thoại chỉ ghi tên miền. Mỗi lần admin chạm khoá nhầm = **một** thao tác cho kẻ tấn công. Giảm thiểu:
hướng dẫn "chỉ chạm khoá khi chính mình vừa bấm Lưu trong tab /admin"; P3 cho thao tác cực nhạy; P6 báo mọi step-up
ngoài giờ và mọi chữ ký sai.

**Kiểm chứng (test Go, dùng authenticator phần mềm sẵn có `authenticator_test.go`)**: step-up của route/body A dùng cho
B bị từ chối; body đổi 1 byte bị từ chối; dùng lại id bị từ chối; quá 2 phút bị từ chối; phiên khác / người khác dùng
id bị từ chối; phiên đã thu hồi bị từ chối; hai consume song song chỉ một thắng; UV=false lúc đăng nhập và lúc step-up
bị từ chối; bảng route phủ đủ.

### P2b — Bảo vệ dữ liệu cá nhân khi đọc (≈ 2–3 ngày)

Đọc không có step-up, nên XSS đọc được mọi thứ qua GET trong phiên admin (đơn hàng gồm SĐT + địa chỉ người nhận,
danh sách nhân sự gồm SĐT đầy đủ). Theo Nghị định 13/2023, rò hàng loạt là sự cố phải xử lý.

- **Che mặc định trong danh sách**: danh sách đơn, danh sách nhân sự trả SĐT/địa chỉ đã che (`091****678`, chỉ
  tỉnh/thành). Bản đầy đủ chỉ qua endpoint `…/{id}/contact` cho **từng bản ghi**, ghi audit `pii.reveal`.
  (Điều này thay đổi tính năng vừa làm "admin xem SĐT đầy đủ của admin khác": vẫn xem được, nhưng từng người một, có
  audit.)
- **Giới hạn đọc theo phiên** ở gateway: ví dụ 300 GET/10 phút và 50 lần reveal/giờ mỗi phiên admin; vượt → 429 +
  cảnh báo P6.
- **Bỏ oracle SĐT**: `vouchers/{id}/assignments/remove` (và `assignments`) trả **số lượng** khớp/không khớp, không trả
  danh sách SĐT (`staffpromotion.go`); cả hai đã nằm trong danh sách step-up.
- `GET /api/v1/me/staff` (gợi ý hiện mục "Trang quản trị"): giữ, chấp nhận rằng nó cho XSS biết nạn nhân là nhân sự.

**Kiểm chứng**: test gateway — danh sách không chứa SĐT đầy đủ; reveal ghi audit; vượt ngưỡng → 429.

### P3 — Duyệt hai người (≈ 5–6 ngày, chia hai bước)

**P3a (trong `user`)**: cấp role ADMIN, **thu hồi role ADMIN** (chặn một ADMIN bị chiếm loại đồng nghiệp để độc chiếm),
cấp mã enroll passkey.
**P3b (`catalog`, `order`)**: đổi giá giảm > 50 % (ngưỡng đã có ở B4.7b), voucher vượt ngưỡng §5.

**Thiết kế**: bảng `pending_admin_actions` trong database của service sở hữu thao tác — `id, action, target,
payload jsonb, payload_hash, requested_by, requested_at, approved_by, approved_at, status
(PENDING|REJECTED|EXPIRED|EXECUTED), expires_at (24h)`; ràng buộc `CHECK (approved_by <> requested_by)`. Tạo bằng
step-up của người A; người B (ADMIN khác) duyệt bằng step-up của chính B. **Thực thi trong cùng transaction với việc
duyệt**: `SELECT … FOR UPDATE` dòng pending, kiểm còn `PENDING` + chưa hết hạn + payload_hash, áp dụng thay đổi theo
khoá optimistic (`version`) ghi trong payload — đối tượng đã đổi từ lúc tạo yêu cầu thì từ chối (không TOCTOU), ghi
audit cả hai người, đặt `EXECUTED`. DDL vào `database-design.md` trước, rồi migration (quy trình repo).

**Không tự khoá mình**: khi chỉ có **một** ADMIN đang hoạt động, không ai duyệt được việc cấp ADMIN thứ hai, và
`-bootstrap-admin` từ chối khi đã có ADMIN. Thêm lệnh CLI người vận hành `-grant-admin` (SĐT qua stdin, audit actor 0,
chỉ chạy trên máy chủ) làm lối thoát; cảnh báo P6 mức critical mỗi lần dùng.

**Kiểm chứng**: A không tự duyệt được; B duyệt thì chạy đúng một lần (hai lần duyệt song song chỉ một thắng); hết hạn
không chạy; đối tượng đã đổi `version` thì từ chối; thu hồi ADMIN cần người thứ hai.

**Đã làm (P3a)**: bảng `pending_admin_actions` (`action, target_user, role, requested_by, status, decided_by, expires_at`;
`CHECK` người duyệt ≠ người yêu cầu; không có `payload`/`payload_hash`: yêu cầu chỉ gồm hành động + đối tượng + vai trò,
mọi điều kiện kiểm lại lúc duyệt trong transaction giữ khoá roles + `FOR UPDATE` dòng pending, nên đối tượng đổi
trạng thái thì `NotFound`, yêu cầu vẫn mở). Cấp/thu **ADMIN** và mã đăng ký passkey chỉ gửi yêu cầu (`pendingId`); cấp/thu
vai trò khác vẫn chạy ngay (có step-up). Người yêu cầu không tự duyệt hay từ chối được (`Forbidden`); mã đăng ký trả cho
người duyệt. RPC `ListApprovals/ApproveAction/RejectAction`, route `GET staff/approvals` và `POST staff/approvals/{id}/{approve,reject}`
(step-up), trang `/staff` có mục "Chờ duyệt". CLI `-grant-admin`. Đã bỏ quy tắc 15 phút (`AdminGrantFreshness`, `STALE_SESSION`).
Chưa làm: cảnh báo P6 mỗi lần dùng `-grant-admin`; yêu cầu không có nút huỷ bởi người tạo (chờ hết hạn 24 giờ).

**Đã làm (P3b, phần `catalog`)**: bảng `pending_price_changes` (cùng mẫu P3a: `CHECK` người duyệt ≠ người yêu cầu, hết hạn 24 giờ,
`version` sản phẩm lúc yêu cầu thay cho `payload_hash`). Giảm giá thường **hơn 50 %** không còn chạy ngay dù có `confirmLargeChange`: `SetSkuPrice`
chỉ ghi yêu cầu (`AdminProduct.pendingId`, audit `price.request`); tăng hơn 50 % vẫn chỉ cần xác nhận như cũ. RPC `ListPriceApprovals/ApprovePriceChange/
RejectPriceChange`, route `GET catalog/price-approvals` và `POST catalog/price-approvals/{id}/{approve,reject}` (step-up); duyệt chạy đúng logic
`SetSkuPrice` trong cùng transaction khoá dòng yêu cầu, sản phẩm đã đổi từ lúc yêu cầu → `VERSION_CONFLICT` (yêu cầu vẫn mở), người yêu cầu duyệt/từ chối →
`OWN_REQUEST`. Trang giá của sản phẩm có mục "Giá giảm chờ duyệt". 
**Đã làm (P3b, phần `order`)**: bảng `pending_voucher_actions` (cùng mẫu; `payload jsonb` là voucher đã kiểm hợp lệ, hoặc `{usage_limit}`).
`CreateVoucher` vượt ngưỡng — giảm cố định ≥ `ORDER_APPROVAL_FIXED_VND` (500.000), giảm % ≥ `ORDER_APPROVAL_PERCENT_BP` (5000 = 50 %), giới hạn dùng ≥
`ORDER_APPROVAL_USES` (1.000) hoặc không giới hạn — và `SetVoucherUsageLimit` nâng lên ≥ ngưỡng lượt chỉ ghi yêu cầu (`Voucher.pendingId`, audit `voucher.request`);
mã đã bị dùng thì từ chối ngay lúc yêu cầu. RPC `ListVoucherApprovals/ApproveVoucherAction/RejectVoucherAction`, route `GET promotions/voucher-approvals` và
`POST promotions/voucher-approvals/{id}/{approve,reject}` (step-up); duyệt tạo voucher / nâng giới hạn trong cùng transaction khoá dòng yêu cầu, audit
`voucher.create` / `voucher.usage_limit` mang tên người duyệt; mã bị lấy mất lúc duyệt → `CODE_TAKEN`, yêu cầu vẫn mở. Danh sách chờ duyệt nằm trên trang voucher.
Chưa làm: cảnh báo P6 riêng cho yêu cầu mới; người yêu cầu không huỷ được (chờ hết hạn 24 giờ).

### P4 — Quản lý passkey (≈ 1 ngày)

Không bắt khoá vật lý (§5), passkey đồng bộ được chấp nhận. Bù lại:
- Trang "Khoá của tôi": liệt kê (tên, ngày đăng ký, lần dùng cuối, có phải passkey đồng bộ — cờ `backup_eligible` đã
  lưu), thu hồi khoá (step-up P2; không thu hồi được khoá cuối).
- Mỗi lần đăng ký khoá mới → cảnh báo P6.
- Khuyến nghị (không bắt buộc) ≥ 2 passkey mỗi admin.

**Kiểm chứng**: khoá đã thu hồi không đăng nhập/step-up được; không thu hồi được khoá cuối.

**Đã làm (P4)**: RPC `ListMyPasskeys/RevokeMyPasskey` (mọi vai trò staff, chỉ khoá của chính mình; khoá của người khác → `NotFound`),
route `GET /admin/api/v1/passkeys` và `POST /admin/api/v1/passkeys/{id}/revoke` (step-up), trang `/passkeys` (ngày đăng ký, lần dùng
cuối, đồng bộ được/gắn thiết bị, nhắc đăng ký thêm khi chỉ có 1 khoá). Khoá cuối → `LAST_PASSKEY` (409) — đếm và xoá trong một transaction
giữ khoá dòng `users`; audit `passkey.revoke`. Cảnh báo đăng ký khoá mới đã có từ P6 (`PasskeyEnrolled`). Chưa làm: tên (`label`) cho khoá
— cột có sẵn nhưng chưa có chỗ đặt khi đăng ký; xoá phiên Redis khi thu hồi khoá là P5.

### P5 — Phiên admin (≈ 1 ngày)

Đã có idle 30 phút / tối đa 8 giờ, và kiểm phiên sống ở mọi lời gọi. Bổ sung:
- Trang "Phiên đang mở" + "Đăng xuất mọi nơi".
- Xoá **mọi** phiên Redis của một người khi: bị thu hồi role, thu hồi khoá, 5 chữ ký step-up sai.
- Không giới hạn số phiên đồng thời (giá trị thấp vì phiên đã bị kiểm ở mọi lời gọi).

**Đã làm (P5)**: một mốc `admin:epoch:<userId>` trong cache (ghi một lần, sống 8 giờ): phiên bắt đầu trước hoặc đúng mốc là chết, ở cả
ba chỗ đọc phiên (refresh, step-up, `actor`). Mốc được ghi khi: "Đăng xuất mọi nơi" (RPC `LogoutAllSessions`, `POST /admin/api/v1/sessions/end`,
nút ở trang `/passkeys`), thu một vai trò (kể cả ADMIN sau khi duyệt) — phiên của người bị thu, thu hồi khoá — phiên của chính người đó,
và 5 chữ ký step-up sai. Chưa làm: **danh sách "Phiên đang mở"** — cần chỉ mục phiên theo người trong Redis (cache hiện chỉ có Get/Set/Del);
đăng xuất mọi nơi đã bao phủ T7. CLI `-revoke-role` không ghi mốc (không có cache): phiên cũ chết khi refresh kế tiếp (≤ 5 phút).

### P6 — Phát hiện, cảnh báo, công tắc đóng băng (≈ 2–3 ngày)

**Metric** (không nhãn user id/SĐT; nhãn `route` là **pattern** route, không phải đường dẫn thật):
`user`: `admin_signin_total{result}`, `admin_stepup_total{result}`, `staff_change_total{action}`,
`passkey_enrolled_total`, `admin_cli_total{command}`; gateway: `staff_write_total{route,status}`,
`staff_read_limited_total`, `pii_reveal_total`, `csp_violation_total{directive}`.

**Rule** trong `infra/observability/rules.yml` (+ `rules_test.yml`), nhãn `category="security"`, gửi chung kênh
Telegram vận hành (§5):
- critical: `StaffRoleChanged`, `AdminCLIUsed`, `PasskeyEnrolled`, `StepUpBadSignatures`, `AdminReadLimited`
  (chạm ngưỡng đọc/reveal), `AdminWriteFrozen` (công tắc đang bật).
- warning: `AdminSignInFailures` (> 5/10 phút), `AdminWriteOffHours` (ngoài 07:00–22:00 giờ VN — PromQL `hour()` là
  UTC: 22:00–07:00 giờ VN = 15:00–24:00 UTC, nên điều kiện là `hour() >= 15`), `CSPViolationsSpike`
  (khi enforce).
- **Không** báo mỗi lần đăng nhập thành công (kênh chung sẽ bị tắt tiếng vì nhiễu).

**Công tắc đóng băng ghi**: flag `admin_writes_frozen` trong Unleash (`go-common/flags`, đã có): gateway trả
`503 ADMIN_FROZEN` cho mọi POST/PATCH trên staff-api trừ sign-in/sign-out. Dùng khi nghi admin bị chiếm; đọc vẫn chạy
để điều tra. Ghi vào runbook.

### P7 — Cloudflare Access, kiểm tại origin (≈ 2 ngày, cần tài khoản Cloudflare)

- Ứng dụng Cloudflare Access cho `nhabe.vn/admin*` (cùng host): SSO/OTP email công ty, có thể thêm quốc gia/thiết bị.
- **Kiểm `Cf-Access-Jwt-Assertion` tại Envoy** bằng filter `jwt_authn` (issuer, `aud`, `exp`, JWKS của team) trên **cả
  hai** route `/admin/api` và `/admin`, chạy sau chuẩn hoá đường dẫn của Envoy — không dựa vào việc Cloudflare khớp
  path (biến thể như `//admin` có thể lọt luật path của Cloudflare). Thiếu/sai → 403. Chỉ bật ở cấu hình production.
- `edge-test.sh` thêm: không có JWT → 403 trên `/admin`, `//admin`, `/admin/api/…`; JWT sai `aud` → 403.
- Runbook break-glass khi Access hỏng: CLI trên máy chủ, không mở `/admin` công khai.

### P8 — Chuỗi cung ứng và runbook (≈ 1 ngày, song song)

- App admin không nạp script/font bên thứ ba.
- `pnpm audit --prod` + `govulncheck` trước mỗi release (đến khi có CI, B9.4).
- Giới hạn tần suất ghi theo tài khoản (ví dụ 60 ghi/phút).
- Runbook sự cố trong `infra/README.md`: bật `admin_writes_frozen` → `-revoke-role` → xoá phiên Redis → thu hồi khoá →
  xoay `admin_jwt_keys` (Vault) và restart `user` → tra `admin_audit_log` theo `actor_user_id`.

**Đã làm (P8)**: giới hạn ghi theo phiên admin (`ratelimit.AllowStaffWrite`, 60 ghi/phút, 429 `RATE_LIMITED` + `Retry-After`, đếm vào
`staff_read_limited_total{kind="write"}`) trong guard `write` của gateway, cùng bộ giới hạn với đọc/xem SĐT (fail-open khi cache chết); tính theo **phiên**, không
theo tài khoản (nhiều phiên = nhiều xô, nhưng mỗi phiên đã cần passkey). Runbook sự cố + lệnh audit trước release trong `infra/README.md`.
Đã kiểm: `apps/admin` không có URL ngoài và không dùng `next/font/google`. Chưa chạy `pnpm audit`/`govulncheck` (cần mạng, do người chạy).

**Sửa sau review độc lập (P8)**: (1) `ApproveBy` của `user` kiểm lại người yêu cầu **còn là ADMIN**, nếu không coi như yêu cầu đã chết (`NOT_FOUND`);
`catalog`/`order` không thấy vai trò nên nghe sự kiện: `revoke` của `user` ghi outbox `user.role_revoked` (cùng transaction, mọi role), `catalog` và `order` có consumer
`<svc>-role-revoked` (`consume.RoleRevoked`, chỉ role ADMIN) chờ đến `occurred_at + 1 phút` — một yêu cầu nộp sát lúc thu quyền vẫn kịp vào DB — rồi đặt `VOIDED` mọi yêu cầu
`PENDING` của người đó nộp đến mốc ấy (`pending_price_changes`, `pending_voucher_actions`; migration `void_pending_requests`) và ghi audit `price.void`/`voucher.void`.
Còn hở: trong ~1 phút đó B vẫn duyệt được; tài khoản bị LOCKED (không thu role) không phát sự kiện. (2) `GetOrder` trả tên người nhận
đã che (`N*** V*** A***`); tên đầy đủ chỉ qua `GetOrderContact` (reveal + audit). (3) Công tắc đóng băng miễn cho các lệnh chỉ thu hẹp quyền: `sessions/end`,
`passkeys/{id}/revoke` và mọi `/reject`. Ghi nhận, chưa làm: nếu gateway khởi động lúc Unleash chết thì cờ đóng băng trả mặc định `false` (SDK giữ giá trị cuối cùng khi đã từng kết nối).
Giá: "giảm quá nửa" tính từ **giá cao nhất của 7 ngày** (`sku_price_history.old_price`), nên giảm 100k → 50k → 40k vẫn phải có người duyệt; lịch giá CAMPAIGN
sâu hơn 50% so với giá thường bị từ chối (hạ giá thường trước, qua duyệt). Voucher: thêm ngưỡng **tổng phơi nhiễm** (giảm tối đa mỗi lượt × số lượt ≥ 50.000.000 ₫,
`ORDER_APPROVAL_BUDGET_VND`), cả khi tạo lẫn khi nâng giới hạn lượt; % không có trần thì không tính. Còn mở: combo và flash sale chưa có ngưỡng giá; nhiều mã nhỏ
cộng lại (chưa có tổng toàn hệ thống).

**Sửa tiếp (P8)**: `-revoke-role` ghi epoch phiên ngay (`service.EndSessions`, cần `USER_CACHE_URL_FILE`; thiếu hoặc lỗi chỉ cảnh báo, phiên vẫn chết sau ≤5 phút).
Cảnh báo `StaffRoleChanged` (`staff_change_total`) giờ cũng nổ cho yêu cầu giá/voucher chờ duyệt (`price_request`, `voucher_request`) và cho lệnh vận hành
(`cli_grant_admin`, `cli_revoke`, `cli_bootstrap`, `cli_enroll_code`): lệnh dòng lệnh đẩy một metric rồi thoát, cần `USER_OTLP_ENDPOINT` trong môi trường `exec`.

**Sửa tiếp (P8), khoảng trễ duyệt**: ở gateway, route duyệt giá/voucher (`requesterHoldsAdmin`) tra người yêu cầu (từ danh sách chờ) trong `ListStaff` và từ chối `NOT_FOUND`
nếu họ không còn ADMIN — không cần RPC mới hay khoá mới giữa `catalog`/`order` và `user`; khoảng ~1 phút trước khi consumer huỷ được đóng. Chưa phủ tài khoản LOCKED (vẫn còn dòng vai trò).
Cờ đóng băng: không lưu bản sao cờ ra volume (container gateway `read_only`, volume tên không ghi được bởi uid không phải root — chưa kiểm được); thay vào đó
`flags_error_total` đếm mỗi lần poll Unleash lỗi và cảnh báo `FlagsUnreachable` nổ khi >20 lỗi/5 phút, để biết lúc công tắc không bật được.

**Sửa tiếp (P2)**: `step-up/begin` giờ tính giới hạn theo **phiên** (`AllowStaffStepUp`, 10/phút) thay vì theo IP dùng chung với đăng nhập, nên nhiều admin cùng một IP văn phòng không tranh một xô.
Chưa làm (giá trị thấp, server đã chặn): ẩn nút Duyệt trên yêu cầu của chính mình (cần `userId` trong phiên admin: thêm trường proto + 3 chỗ trả phiên), người yêu cầu tự huỷ,
tên passkey (cần đi qua luồng đăng ký), danh sách "Phiên đang mở" (cần chỉ mục phiên theo người trong Redis), màn hình xác nhận trước step-up (cần câu mô tả cho từng loại thao tác).

### P9 — Kiểm chứng tổng trước production

- Test tự động mọi giai đoạn xanh; `edge-test.sh`, `rules-test.sh` xanh.
- Kiểm tay: script chèn vào trang storefront (dev) khi admin đang đăng nhập **không** đổi được giá, **không** đọc được
  hàng loạt SĐT, **không** điều khiển được tab `/admin` mở bằng `window.open`; clickjacking `/admin` bị chặn; A không
  tự duyệt được; công tắc đóng băng chặn mọi ghi.
- Review bảo mật độc lập / pentest `/admin` trước khi mở bán.

## 4. Thứ tự và thời gian

| Bước | Phụ thuộc | Ước lượng |
|---|---|---|
| P1 Header + CSP + COOP admin (storefront Report-Only) | — | 3 ngày |
| P2 Step-up theo thao tác | — | 5 ngày |
| P2b Bảo vệ đọc | — | 2–3 ngày |
| P6 Cảnh báo + công tắc đóng băng | P2, P2b (metric) | 2–3 ngày |
| P3a Duyệt hai người (nhân sự) + `-grant-admin` | P2 | 3 ngày |
| P4 Quản lý passkey | P2 | 1 ngày |
| P5 Phiên | — | 1 ngày |
| P3b Duyệt hai người (giá, voucher) | P3a | 2–3 ngày |
| P1b Enforce CSP storefront | P1 + 7 ngày số liệu | 0.5 ngày |
| P7 Cloudflare Access | tài khoản Cloudflare, B9.3 PR2 | 2 ngày |
| P8 | song song | 1 ngày |

Tổng ≈ 22–26 ngày công. Thứ tự giá trị: P1 → P2 → P2b → P6 (~2,5 tuần).

## 5. Quyết định đã chốt (2026-12-08)

1. **Thao tác step-up**: danh sách P2 (không gồm nhập hàng, sửa bài viết).
2. **Duyệt hai người**: P3a + P3b. Ngưỡng voucher mặc định (cấu hình được, `ORDER_APPROVAL_*`): giảm cố định
   ≥ 500.000 ₫/lượt, hoặc giảm % ≥ 50 %, hoặc giới hạn dùng ≥ 1.000 lượt, hoặc không giới hạn lượt.
3. **Khoá vật lý: không bắt buộc** — chấp nhận passkey đồng bộ (T4 là rủi ro chấp nhận, bù bằng P4 + P6).
4. **Giờ làm việc**: 07:00–22:00 giờ Việt Nam.
5. **Kênh cảnh báo**: chung bot/nhóm Telegram vận hành, nhãn `category=security`.
6. (Từ review) **Trình duyệt nhân sự**: Chrome/Edge bản mới (cần cho COOP `noopener-allow-popups`).
7. (Từ review) **SĐT/địa chỉ trong danh sách admin bị che**, xem đầy đủ từng bản ghi có audit (P2b).

## 6. Không làm (và lý do)

- Tách host admin — bị loại theo yêu cầu; vẫn là phương án mạnh nhất nếu sau này đổi ý.
- Cookie admin `Path=/admin/api` — không chặn được XSS cùng origin, lại phải bỏ tiền tố `__Host-`.
- Kiểm `Referer`/`Origin` để phân biệt trang admin với storefront — JS cùng origin đặt được `referrer` tuỳ ý.
- Mật khẩu admin thêm vào passkey — không tăng gì so với passkey có UV.
- Canonical JSON dùng chung Go/TS — thay bằng băm byte thô (đơn giản hơn, không lệch).
- Giới hạn số phiên đồng thời — phiên đã bị kiểm ở mọi lời gọi.
- Enforce Trusted Types ở admin — app không render HTML thô; để Report-Only.
- Cảnh báo mỗi lần đăng nhập thành công — gây nhiễu kênh chung.

## 7. Nhật ký review và phản biện

Review bằng subagent dùng skill `/security-audit` (2026-12-08), đối chiếu code; sau đó phản biện từng điểm.

| Phát hiện của review | Kết luận | Đã sửa ở |
|---|---|---|
| HIGH: XSS storefront `window.open('/admin')` điều khiển tab admin, giả màn xác nhận | **Đồng ý.** Thêm COOP `noopener-allow-popups` cho admin + yêu cầu Chromium; viết lại rủi ro còn lại | P1, P2, §0, §5.6 |
| HIGH: đọc không được bảo vệ (đơn hàng, SĐT nhân sự) | **Đồng ý** (đã kiểm `staffcatalog.go:97`). Che mặc định + reveal có audit + giới hạn đọc | P2b, §5.7 |
| HIGH: P3 tự khoá khi chỉ 1 ADMIN; thu hồi ADMIN không cần duyệt | **Đồng ý** (đã kiểm `-bootstrap-admin` từ chối khi có ADMIN). Thêm `-grant-admin` CLI + đưa thu hồi ADMIN vào P3a | P3 |
| MEDIUM: ràng buộc step-up quá hẹp, canonical JSON dễ lệch, thiếu kiểm userId/sid lúc consume | **Đồng ý**, đơn giản hơn: băm `method ‖ path ‖ byte thô` | P2 |
| MEDIUM: admin đang prerender tĩnh, nonce sẽ hỏng | **Đồng ý** (đã kiểm `generateStaticParams`). Ép render động + `no-store` | P1 |
| MEDIUM: endpoint báo cáo CSP sẽ từ chối content-type của trình duyệt | **Đồng ý** — handler riêng, chỉ đếm | P1 |
| MEDIUM: `style-src` nonce chặn thuộc tính `style=` | **Đồng ý** — `style-src-attr 'unsafe-inline'` | P1 |
| MEDIUM: kiểm JWT Access tại origin, không chỉ staff-api | **Đồng ý** — `jwt_authn` ở Envoy cho cả `/admin` | P7 |
| MEDIUM: `assignments/remove` là oracle SĐT không cần step-up | **Đồng ý** (đã kiểm) — trả số lượng + đưa vào step-up | P2, P2b |
| MEDIUM: cookie admin đi kèm mọi request storefront | **Đồng ý một phần** — không rò hiện tại; ghi thành quy tắc code | P1 |
| LOW: header ở cấp vhost, không ghi đè upstream; HSTS subdomain | Đồng ý | P1 |
| LOW: localStorage dùng chung, service worker, `returnTo`, `/api/v1/me/staff` | Đồng ý (validate, chặn SW, allowlist, chấp nhận rủi ro) | P1, P2b |
| LOW: chỉ đếm chữ ký sai; bỏ alert mỗi lần đăng nhập; `hour()` UTC; nhãn route | Đồng ý | P2, P6 |
| Thiếu công tắc đóng băng ghi | **Đồng ý**, giá trị cao cho ứng cứu sự cố | P6, P8 |
| Mâu thuẫn: P9 "passkey đồng bộ bị từ chối"; storefront thiếu `signup`/`forgot-password` trong no-store | Đồng ý | P9, P1 |
| §1 "strict same-origin" quá rộng; UV lúc đăng nhập chưa chứng minh | Đồng ý — sửa bảng, thêm test | §1, P2 |
| Rút gọn P3 chỉ còn nhân sự, giá/voucher chỉ step-up + cảnh báo | **Không đồng ý toàn bộ**: phạm vi giá/voucher do chủ dự án chốt (§5.2) và cảnh báo chỉ phát hiện, không ngăn. Thoả hiệp: chia P3a (nhân sự, làm trước) / P3b (giá, voucher) | P3 |
| Bỏ giới hạn phiên đồng thời; Trusted Types chỉ Report-Only | Đồng ý | P5, P1, §6 |

Phản biện bổ sung (ngoài review):
- COOP `noopener-allow-popups` không chặn XSS tự bật hộp thoại passkey trên tab storefront; vì vậy rào cuối vẫn là P3,
  đã ghi ở §0 và P2.
- Che SĐT trong danh sách nhân sự đảo một phần tính năng vừa làm (admin xem SĐT đầy đủ của admin khác): vẫn đạt mục
  đích (xem được), thêm một thao tác + audit. Đã ghi ở P2b và §5.7.
- Các hành vi trình duyệt (COOP, CSP style, khớp path của Cloudflare) là suy luận, chưa thử thật — mỗi mục có bước
  kiểm chứng riêng trong giai đoạn của nó.
