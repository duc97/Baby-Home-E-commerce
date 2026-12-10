# Frontend Plan — `apps/storefront` (+ `apps/admin`)

**Trạng thái**: đã chốt về mặt kế hoạch, **chưa implement**. `apps/storefront` hiện vẫn là prototype HTML/CSS/vanilla-JS tĩnh (6 trang, không build step, data hardcode, cart chỉ nằm trong `localStorage`).

**Mục tiêu ràng buộc**: e-commerce mẹ & bé, SEO là kênh acquisition chính, định hướng scale tới hàng triệu người dùng, hỗ trợ đa ngôn ngữ, backend là Go microservices truy cập qua `backend/services/gateway`.

---

## 1. Quyết định công nghệ

| Hạng mục          | Chọn                                                                                                                                    | Lý do chính                                                                                                                                                                                                                                                                  | Đã cân nhắc và loại                                                                                                                                                                                                                                                                                        |
| ----------------- | --------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Meta-framework    | **Next.js App Router**                                                                                                                  | SSR + streaming cho SEO sản phẩm; React Server Components ship gần như 0 JS cho phần tĩnh; cùng framework với `apps/admin` → dùng chung `packages/ui` + `packages/api-client`; hệ sinh thái và nguồn nhân lực lớn nhất                                                       | **Astro + React islands** (perf lý thuyết tốt hơn nhưng site này tương tác dày đặc nên lợi thế giảm nhiều, lại tách 2 mental model với admin); **Vite + React SPA** (yếu SEO — bot mạng xã hội/Zalo không chạy JS, LCP chậm); **giữ vanilla** (không giải quyết được duplicate header/footer và thiếu SSR) |
| Ngôn ngữ          | **TypeScript**                                                                                                                          | Ranh giới FE-BE là chỗ dễ vỡ nhất: type generate từ GraphQL schema của `gateway` (xem `backend-plan.md` §1, §3) bắt lỗi đổi contract ngay lúc build thay vì lúc chạy; backend Go đã type mạnh; hệ sinh thái Tailwind/shadcn đều TS-first                                     | JS thuần — chỉ tiết kiệm thời gian học, đánh đổi bằng mất type-safety đúng ở lớp contract API                                                                                                                                                                                                              |
| Styling           | **Tailwind CSS, map vào token CSS variable hiện có**                                                                                    | Zero-runtime → tương thích RSC/Streaming SSR (CSS-in-JS runtime sẽ ép biến nhiều thứ thành Client Component); tốc độ dựng UI khi surface phình to vì i18n + admin; hệ sinh thái (shadcn/ui, Headless UI) cho component **đã đúng chuẩn a11y**; ép nhất quán khi team lớn dần | **CSS thuần global** (rủi ro trùng class khi scale, chậm khi dựng UI mới); **CSS Modules** (giải quyết namespace nhưng không giải quyết velocity); **vanilla-extract** (type-safe token tốt nhưng hệ sinh thái nhỏ, thêm build plugin phải maintain)                                                       |
| State phía client | **Zustand**                                                                                                                             | Đủ cho state UI cục bộ (cart badge, filter), nhẹ hơn Redux rất nhiều                                                                                                                                                                                                         | Redux Toolkit — overkill ở quy mô state này                                                                                                                                                                                                                                                                |
| Data fetching     | **Server Components fetch** cho catalog; **TanStack Query** cho client-side call                                                        | Fetch trong Server Component tránh waterfall và có data sẵn trong HTML (tốt cho SEO); TanStack Query lo cache/retry/revalidate thay vì tự viết `useEffect + fetch + useState`                                                                                                | Tự viết fetch layer                                                                                                                                                                                                                                                                                        |
| i18n              | **next-intl**                                                                                                                           | Chuẩn hiện tại cho App Router, hoạt động đúng với Server Components                                                                                                                                                                                                          | `next-i18next` — thiết kế cho Pages Router, không tối ưu với App Router                                                                                                                                                                                                                                    |
| Hosting           | **Self-host** cùng hạ tầng với Go services (`output: 'standalone'`) — Docker Compose trên một máy trước, k8s sau (`backend-plan.md` §9) | Cùng hạ tầng, cùng pipeline deploy với backend; không phụ thuộc nền tảng bên ngoài                                                                                                                                                                                           | Vercel/Cloudflare — DX tốt hơn cho ISR/edge nhưng tách hạ tầng khỏi cụm backend. Đánh đổi: phải tự lo CDN, cache và image optimizer (mục 2.1–2.5)                                                                                                                                                          |
| Build tooling     | **Bazel** cho toàn repo (xem mục 8)                                                                                                     | Một dependency graph duy nhất cho Go + TS + proto + container image; affected-target detection chính xác thay vì CI path-filter                                                                                                                                              | Turborepo/Nx — chỉ phủ phần JS/TS, vẫn phải ghép thêm `go build` + `protoc` + `docker build` riêng                                                                                                                                                                                                         |

**Lưu ý quan trọng**: bộ token trong `apps/storefront/assets/css/styles.css` (`--coral`, `--radius-lg`, `--shadow-md`...) **giữ nguyên làm nguồn sự thật duy nhất**, Tailwind chỉ trỏ vào đó qua `theme.extend`. Migrate được từng trang, không cần rewrite một lần.

---

## 2. Chiến lược render & cache

**Quyết định**: **SSR thuần + `Cache-Control` tường minh**, KHÔNG dùng ISR. Cache chỉ nằm ở đúng hai tầng, cả hai đều dùng chung và nằm ngoài pod.

| Loại trang                                         | Chiến lược                                                                | Lý do                                                                                                                                                              |
| -------------------------------------------------- | ------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Trang chủ, danh mục, chi tiết sản phẩm (công khai) | **SSR + micro-caching ở CDN** (`s-maxage=60, stale-while-revalidate=600`) | CDN hấp thụ phần lớn traffic; giá hiển thị có thể cũ tới vài phút nhưng **giá thật luôn được kiểm lại ở server** lúc thêm giỏ và checkout (`backend-plan.md` §5.5) |
| Bài cẩm nang, trang chính sách                     | **SSR + CDN TTL dài** (`s-maxage=3600`)                                   | Nội dung gần như tĩnh                                                                                                                                              |
| Cart, tài khoản, checkout                          | **SSR, `no-store`** + Streaming SSR với `Suspense`                        | Dữ liệu riêng từng người, không bao giờ cache                                                                                                                      |
| Chọn locale, redirect, A/B bucketing               | **Next.js Middleware** (chạy trong pod, không phải edge PoP)              | Vẫn nằm trước render nên đủ nhanh, nhưng phải tính thêm 1 round-trip về cluster                                                                                    |

### 2.1. Cache nằm ở đâu

```
Browser
   │  ① HTTP cache trình duyệt — chỉ asset đã content-hash
   ▼
CDN  ←── NGOÀI cluster, tầng cache HTML duy nhất
   │  ② HTML trang công khai + toàn bộ static asset
   ▼
─────────── biên k8s cluster ───────────
Ingress (chỉ routing/TLS, không cache)
   ▼
Pod Next.js × N replica  ←── KHÔNG giữ cache HTML nào
   ▼
backend/services/gateway (pass-through, không cache nội dung domain)
   ▼
backend/services/catalog
   │  ③ Redis ←── TRONG cluster, tầng cache DỮ LIỆU duy nhất
   ▼
Postgres (nguồn sự thật)
```

**Vì sao bỏ ISR**: ISR lưu HTML trên filesystem của _từng pod_. Chạy nhiều replica thì mỗi pod một bản cache độc lập, và webhook revalidate cũng bị load-balance nên chỉ tới được một pod — các pod còn lại tiếp tục trả nội dung cũ. Chuyển sang SSR + `Cache-Control` thì CDN là tầng cache HTML duy nhất, mà CDN chỉ có một → toàn bộ lớp vấn đề này biến mất, không cần `cacheHandler` Redis để "chữa".

Cái giá phải trả: mỗi lần CDN miss là một lần render đầy đủ. Đó là lý do tầng ③ tồn tại — render vẫn nhanh vì dữ liệu lấy từ Redis, không phải Postgres. Với TTL 15s thì tỉ lệ miss rất thấp nên chi phí không đáng kể.

> Cập nhật từ `backend-plan.md` (sau review): TTL HTML của trang sản phẩm/danh mục tăng từ `s-maxage=15`/SWR 60s lên `s-maxage=60`/SWR 600s và bật Cloudflare Tiered Cache — với danh mục đuôi dài, TTL 15 giây không đạt được tỉ lệ trúng cache mà bảng dung lượng giả định, và mỗi lần trượt cache là một lần SSR tốn CPU (`backend-plan.md` §0). Con số cuối cùng chốt theo số đo ở backend B11.1.
>
> Cập nhật từ `backend-plan.md`: "Redis" ở tài liệu này nghĩa là một server nói giao thức Redis — **Redis** mặc định, đổi được sang **Dragonfly** mà không sửa code (`backend-plan.md` §4.4), và giai đoạn đầu chạy bằng Docker Compose trên một máy thay vì k8s — sơ đồ tầng cache ở trên giữ nguyên.

**Quyền sở hữu cache dữ liệu**: Redis là hạ tầng dùng chung, nhưng **key thuộc quyền service sở hữu dữ liệu**. `backend/services/catalog` cache dữ liệu catalog và tự xoá key ngay trong luồng ghi — nó là bên duy nhất biết chính xác khi nào dữ liệu cũ. Đặt cache ở `gateway` sẽ buộc gateway phải _đoán_, và ta lại quay về bài toán invalidation phức tạp.

### 2.2. Chính sách cache — cái gì được cache, cache bao lâu

| Nội dung                               | Ở đâu         | TTL                            |
| -------------------------------------- | ------------- | ------------------------------ |
| `_next/static/*`, ảnh đã hash          | CDN + browser | 1 năm, `immutable`             |
| HTML trang sản phẩm, danh mục          | CDN           | `s-maxage=60`, SWR 600s        |
| HTML trang chủ                         | CDN           | `s-maxage=60`, SWR 300s        |
| HTML bài cẩm nang, chính sách          | CDN           | `s-maxage=3600`, SWR 1 ngày    |
| HTML giỏ hàng, tài khoản, checkout     | không cache   | `no-store`                     |
| Mô tả/thành phần/ảnh/thông số sản phẩm | Redis         | vài phút – vài giờ             |
| Cây danh mục                           | Redis         | vài phút                       |
| **Giá, tồn kho**                       | Redis         | **vài giây, hoặc không cache** |

⚠️ Dòng cuối là điểm dễ sai nhất: nếu cache giá lâu ở Redis thì micro-caching 15s ở CDN thành vô nghĩa — chỉ là đẩy dữ liệu cũ xuống một tầng thấp hơn.

**Không phải cache, đừng để lẫn**: giỏ hàng, session, đơn hàng là **state** — nguồn sự thật ở Postgres của `backend/services/cart` / `backend/services/order`, và luôn `no-store` ở CDN.

### 2.3. Bảo vệ giá — thứ thực sự quan trọng

**Giá hiển thị ≠ giá tính tiền.** Backend phải tính lại giá từ DB tại hai thời điểm: **khi thêm vào giỏ** (`backend/services/cart`) và **khi đặt hàng** (`backend/services/order`) — chi tiết ở `backend-plan.md` §5.5. Nếu lệch so với giá client gửi lên thì không âm thầm chấp nhận, mà trả lỗi có cấu trúc để frontend hiện thông báo rõ ràng (kiểu "Giá sản phẩm vừa cập nhật từ 629.000₫ còn 599.000₫, mẹ kiểm tra lại giúp nhé").

Đây mới là cơ chế bảo đảm không bán sai giá — không phải cache invalidation. Lý do: người dùng có thể mở tab từ sáng và bấm mua buổi chiều; không cơ chế cache nào cứu được tình huống đó, chỉ có kiểm tra lại ở server. Có bước này thì cache lệch vài chục giây hoàn toàn vô hại; không có bước này thì cache hoàn hảo tới đâu vẫn bán sai giá.

### 2.4. Chưa cần làm, và khi nào thì cần

| Chưa cần                                 | Khi nào thì thêm                                                           |
| ---------------------------------------- | -------------------------------------------------------------------------- |
| Redis `cacheHandler` cho ISR             | Chỉ khi quay lại dùng ISR TTL dài + cần on-demand revalidation chính xác   |
| Purge CDN theo surrogate key / cache tag | Khi TTL 15s trở nên quá tốn, hoặc cần cập nhật _tức thì_ thay vì trong 15s |
| Invalidation service tiêu thụ NATS       | Cùng lý do trên                                                            |
| Tầng Varnish/ATS có request coalescing   | Khi CDN miss đủ nhiều để origin thành điểm nghẽn                           |

### 2.5. Hai hệ quả khác của self-host

- **Không có Edge Runtime phân tán.** Middleware chạy trong pod, không ở PoP gần user → dữ liệu geo phải lấy từ header do CDN đặt vào (ví dụ `CF-IPCountry`), không dùng được API geo của Vercel.
- **Không dùng image optimizer mặc định của `next/image`** (chạy sharp bằng CPU pod, tải cao sẽ ăn hết tài nguyên). Chạy **imgproxy trong cluster** và trỏ `next/image` vào đó qua custom loader.

---

## 3. Đa ngôn ngữ (i18n)

**Quyết định**: launch với **`vi` + `en`** ngay từ đầu. `vi` là locale mặc định (thị trường chính).

- **Routing bắt buộc có prefix locale**: `/vi/san-pham/...`, `/en/products/...`. **Không dùng cookie-only** — mỗi ngôn ngữ cần được index riêng với `hreflang` đúng, và link chia sẻ phải mở đúng ngôn ngữ cho người nhận.
- **Prefix cho locale mặc định**: dùng `localePrefix: 'always'` của `next-intl` (kể cả `vi` cũng có prefix `/vi/`). Lý do: chỉ một dạng URL duy nhất cho mỗi trang, không có cặp `/san-pham/x` và `/vi/san-pham/x` cùng tồn tại gây duplicate content; đổi lại URL tiếng Việt dài hơn một chút. Nếu ưu tiên URL gọn cho thị trường chính thì chuyển sang `'as-needed'`, nhưng khi đó phải set canonical cẩn thận.
- ⚠️ **Slug phải dịch theo locale và cần bản đồ ánh xạ giữa các locale**: `/vi/san-pham/sua-cong-thuc-huu-co` ↔ `/en/products/organic-formula-milk`. Nút chuyển ngôn ngữ **phải đưa người dùng tới đúng sản phẩm đó ở locale kia**, không phải về trang chủ — đây là lỗi UX rất phổ biến ở site đa ngôn ngữ. Yêu cầu này bắt `backend/services/catalog` phải trả về slug của mọi locale cho cùng một product id.
- **Tiền tệ vẫn chỉ là VND cho cả 2 locale** (chỉ khác cách format: `629.000₫` vs `629,000 ₫`). Ngôn ngữ ≠ tiền tệ — người dùng tiếng Anh ở Việt Nam vẫn thanh toán bằng VND. Chỉ mở đa tiền tệ khi thực sự bán xuyên biên giới, vì nó kéo theo tỉ giá, quy tắc làm tròn và cấu hình cổng thanh toán.
- **Khối lượng nội dung tăng gấp đôi**: mọi tên/mô tả sản phẩm và mọi bài cẩm nang đều cần bản tiếng Anh. Đây là chi phí vận hành thật, cần có người phụ trách nội dung EN trước khi tới bước 4 của lộ trình.
- **Tách 2 loại nội dung dịch vì chúng sống ở 2 nơi khác nhau**:
  - Chuỗi giao diện (nút, nhãn form, thông báo lỗi) → JSON theo locale, quản lý bằng `next-intl`.
  - Nội dung động (tên/mô tả sản phẩm, bài viết) → **bảng/cột đa ngôn ngữ trong DB của `backend/services/catalog` và `backend/services/content`**.
- ⚠️ **Quyết định schema đa ngôn ngữ phải làm TRƯỚC khi catalog có dữ liệu thật.** Thêm sau khi đã có hàng chục nghìn sản phẩm đồng nghĩa phải backfill bản dịch cho toàn bộ dữ liệu cũ.
- **Tên route bằng tiếng Anh, URL công khai dịch theo locale.** Thư mục route trong code luôn là tiếng Anh (`app/[locale]/product/[slug]`), còn URL người dùng thấy được dịch qua cấu hình `pathnames` của `next-intl`: `/vi/san-pham/...` và `/en/products/...`. Đây là cách giữ code sạch tiếng Anh mà vẫn có URL thân thiện SEO cho từng thị trường.
- **Số/tiền tệ/ngày tháng**: dùng `Intl` API qua `next-intl` theo locale. Hiện tại `assets/js/cart-store.js` hardcode `toLocaleString('vi-VN')` trong hàm `vnd()` — phải bỏ khi migrate, nếu không mỗi lần thêm locale/tiền tệ sẽ phải sửa rải rác từng chỗ gọi.
- **Không cần `generateStaticParams`** cho trang sản phẩm: route là SSR nên không prerender tổ hợp locale × slug lúc build. Chỉ dùng nó để sinh `sitemap.xml` cho cả hai locale.

---

## 4. Performance checklist

| Hạng mục | Hiện trạng                                                           | Việc cần làm                                                                                                                                                                                    |
| -------- | -------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Ảnh      | Toàn bộ là placeholder `.ph` (striped div)                           | `next/image` (responsive srcset, AVIF/WebP, lazy-load) với **custom loader trỏ vào imgproxy trong cluster** (mục 2.1 điểm 4), không dùng optimizer mặc định. Không serve ảnh gốc chưa qua xử lý |
| Font     | Google Fonts qua `<link>` — render-blocking, có nguy cơ layout shift | font tự host trong `app/fonts` + `@font-face` (từ 2026-12-09: `next/font/google` tải font lúc build nên build Docker hỏng khi Google Fonts không với tới được; bỏ request bên thứ ba ở runtime)                                                                                                           |
| LCP      | Chưa đo được (chưa có ảnh thật)                                      | Mục tiêu < 2.5s; ảnh hero cần `priority`/preload                                                                                                                                                |
| CLS      | Đang ổn vì placeholder có kích thước cố định                         | Giữ kỷ luật: mọi ảnh thật phải có `width`/`height` hoặc `aspect-ratio` tường minh                                                                                                               |
| INP      | JS hiện nhẹ, handler đơn giản                                        | Mục tiêu < 200ms; tránh logic nặng trong event handler, tránh re-render thừa khi lên React                                                                                                      |
| Đo lường | Chưa có                                                              | Gắn `web-vitals` bắn RUM data từ user thật — không đo thì không biết tối ưu có đúng hướng                                                                                                       |

---

## 5. UX ở quy mô lớn (resilience)

Vấn đề UX lớn nhất ở scale không phải "trang hơi chậm" mà là **hành vi khi hệ thống quá tải** (flash sale, giờ cao điểm):

- **Optimistic UI** cho thao tác giỏ hàng — cập nhật UI ngay, đồng bộ ngầm với `backend/services/cart`.
- **Checkout qua hàng đợi**: `backend/services/order` nhận đơn → phát event qua NATS → trả về "đơn đang được xử lý", thay vì bắt người dùng chờ cả chuỗi trừ kho/tính phí/gọi payment chạy xong. Đây là cách chống sập giờ cao điểm.
- **Graceful degradation**: mỗi phần không thiết yếu (gợi ý sản phẩm, bài viết liên quan) nằm trong `Suspense` boundary riêng — một service phụ chậm/down không được làm hỏng luồng mua hàng chính.
- **Prefetch điều hướng**: `<Link>` của Next.js prefetch sẵn trang trong viewport — giảm cảm giác chờ khi chuyển trang.
- **Cart của khách vãng lai**: giữ pattern `localStorage` hiện tại làm guest cart, khi đăng nhập thì **merge** với cart phía server. Đây là UX chuẩn của mọi sàn lớn, tránh mất giỏ hàng khi đổi thiết bị.

---

## 6. Nợ kỹ thuật & UX cần xử lý khi migrate

Phát hiện từ chính bản prototype hiện tại:

- **Header/footer duplicate ở cả 6 file HTML** — component hóa ngay ở bước migrate đầu tiên.
- **Contrast**: các màu chữ mờ (`#A89086`, `#B4A196`) trên nền kem có khả năng không đạt WCAG AA cho text nhỏ — cần audit bằng Lighthouse/axe.
- **Focus state**: toggle/checkbox custom (ẩn input bằng `opacity:0`) chưa có `:focus-visible` rõ ràng cho người dùng bàn phím.
- **Mobile nav**: thiết kế gốc không có hamburger, chỉ `flex-wrap` — dưới ~380px logo + search + cart bị bóp chật.
- **Checkout form**: chưa có validate (required/format) và trạng thái lỗi — bắt buộc phải có ở cả client lẫn server khi nối `backend/services/order`.
- **Product routing**: mọi link "xem chi tiết" đang trỏ về một trang tĩnh duy nhất (`product.html`, cứng cho sản phẩm `p1`) — cần route động `app/[locale]/product/[slug]` (URL công khai `/vi/san-pham/...`) + structured data schema.org `Product`/`Offer` để có rich snippet.
- **Loading/empty state**: data hiện là local nên hiển thị tức thời; khi gọi API thật cần skeleton để tránh giật layout.
- **Product data hardcode lặp ở từng file JS** (`home.js`, `catalog.js`, `product.js`) — thay bằng fetch từ `gateway`.

---

## 7. Lộ trình

Thứ tự này không tuỳ tiện: **i18n đặt sớm** vì retrofit locale prefix vào route tree đã lớn, và rút lại các chuỗi đã hardcode rải rác, đắt hơn nhiều so với làm đúng từ đầu.

| Giai đoạn | Nội dung                                                             |
| --------- | -------------------------------------------------------------------- |
| 0         | Dựng nền: Next.js + TypeScript + Tailwind + lint/format              |
| 1         | Dựng lại UI theo component, dùng mock data (chưa có backend)         |
| 2         | Nền i18n: `next-intl`, routing `/[locale]/...`, rút hết chuỗi cứng   |
| 3         | Nối API thật qua `gateway`, loading/error state, cart guest → server |
| 4         | Cache & performance: `Cache-Control`, CDN, `next/font`, `next/image` |
| 5         | SEO: metadata động, structured data, sitemap theo locale             |
| 6         | Chất lượng: a11y audit, e2e test, đo web-vitals thật                 |
| 7         | Đóng gói & deploy: standalone image, k8s manifest, health check      |

👉 **Từng bước chi tiết — việc cần làm, cách tự kiểm tra đã xong, và vì sao bước đó quan trọng — nằm ở [`frontend-steps.md`](./frontend-steps.md).**

---

## 8. Build tooling — Bazel

Bazel là build system cho **toàn bộ repo** (Go services, TS frontend, proto codegen, container image), thay cho phương án Turborepo + `go build` + `protoc` + `docker build` rời rạc.

| Thành phần          | Chọn                                            | Ghi chú                                                     |
| ------------------- | ----------------------------------------------- | ----------------------------------------------------------- |
| Khai báo dependency | **bzlmod** (`MODULE.bazel`)                     | WORKSPACE đã deprecated, không dùng                         |
| Pin version         | `.bazelversion` + **bazelisk**                  | Mọi máy dev và CI dùng đúng một version                     |
| Go                  | `rules_go` + **Gazelle**                        | Gazelle tự sinh/cập nhật BUILD file — **không viết tay**    |
| Proto/gRPC          | `rules_proto` + proto support của `rules_go`    | `backend/libs/proto` không cần script `protoc` thủ công             |
| TS/JS               | `aspect_rules_js` + `rules_ts`                  | Đọc pnpm lockfile                                           |
| Container image     | `rules_oci`                                     | Thay `rules_docker` (đã archive); bỏ Dockerfile per-service |
| Remote cache        | BuildBuddy / EngFlow / self-host `bazel-remote` | Bắt buộc có để CI không build lại từ đầu                    |

**Hai hệ quả cấu trúc cần lưu ý:**

1. **Một `go.mod` duy nhất trong `backend/`** (không phải ở gốc repo, vì phần còn lại của repo không phải code Go), không phải mỗi service một module như mô tả ban đầu trong `backend/services/README.md`. Gazelle + `go_deps` hoạt động trơn nhất với một module; và ranh giới giữa các service khi đó do **`visibility` trong BUILD file** cưỡng chế — chặt hơn tách go.mod, vì Bazel sẽ fail build nếu `order` import vào `internal/` của `catalog`.
2. **Next.js là điểm yếu của Bazel.** Next mang theo bundler/cache/dev server riêng. Hướng đi: bọc `next build` thành **một action thô** do Bazel quản lý input/output (chấp nhận mất incrementality chi tiết bên trong Next), còn **dev loop vẫn chạy `next dev` native ngoài Bazel** vì HMR dưới Bazel rất khó chịu. Nếu ma sát quá lớn, escape hatch là để `apps/*` hoàn toàn ngoài Bazel và chỉ dùng Bazel cho phần Go + proto + image.

CI thay đổi theo: bỏ path-filter, dùng `bazel query` để tính affected targets và chỉ build/test đúng phần đó.

---

## 9. Chưa quyết

Đã chốt: **hosting = self-host cùng hạ tầng Go services** — Docker Compose một máy trước, k8s sau (mục 2.1, `backend-plan.md` §9), **locale launch = `vi` + `en`** (mục 3).

Còn lại — không chặn bước 1, có thể quyết muộn hơn mà không phải làm lại:

- **Storage cho ảnh + CDN đứng trước cluster**: object storage nào (MinIO self-host trong cụm, hay S3/R2 bên ngoài), và CDN nào đặt trước ingress. Hướng xử lý resize đã rõ (imgproxy trong cluster, mục 2.1 điểm 4), chỉ còn chọn nơi lưu trữ.
- **Nguồn ảnh sản phẩm thật** — hiện toàn bộ là placeholder `.ph`, chưa có asset nào. Không có ảnh thật thì không đo được LCP thật.
- **Ai phụ trách nội dung tiếng Anh** — tên/mô tả sản phẩm và bài cẩm nang bản EN (mục 3), cần trước bước 4 của lộ trình.
