# Frontend — từng bước phát triển

Đây là bản hướng dẫn thực thi cho lộ trình ở [`frontend-plan.md`](./frontend-plan.md) §7, viết cho người mới với frontend. Mỗi bước có 3 phần:

- **Làm gì** — việc cụ thể
- **Xong khi** — cách tự kiểm tra, đừng qua bước sau nếu chưa đạt
- **Vì sao** — chỉ ghi khi lý do không hiển nhiên

---

## Năm nguyên tắc xuyên suốt

1. **Không qua bước mới khi chưa verify được bước cũ.** Nếu không biết cách kiểm tra một bước đã xong hay chưa, nghĩa là chưa hiểu bước đó — hỏi lại trước khi code.
2. **PR nhỏ**: mỗi trang, mỗi nhóm component là một PR riêng. PR gộp 6 trang sẽ không ai review được, kể cả chính bạn 2 tuần sau.
3. **Đừng tối ưu sớm.** Giai đoạn 0–3 chỉ cần _chạy đúng_. Tối ưu là việc của giai đoạn 4. Viết code "cho nhanh" từ đầu thường tạo ra kiến trúc sai.
4. **Giữ prototype cũ làm bản tham chiếu** cho tới khi port xong hết 6 trang, rồi mới xoá. Khi bí về giao diện, mở prototype ra so — đừng tự sáng tạo design mới giữa đường.
5. **Mỗi bước là một trạng thái chạy được.** Không để repo ở trạng thái "đang dở, chưa chạy được" qua đêm.

---

## Từ vựng cần hiểu trước khi bắt đầu

| Khái niệm                          | Nghĩa                                                                                                                                                                                                                       |
| ---------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Server Component**               | Mặc định trong Next.js App Router. Chạy **trên server**, không gửi JS nào về browser, được gọi API/DB trực tiếp. **Không** dùng được `useState`, `onClick`, `window`, `localStorage`.                                       |
| **Client Component**               | File có `'use client'` ở dòng đầu tiên. Chạy ở browser nên dùng được state/event/`window`. JS của nó **bị gửi về browser** → giữ càng nhỏ càng tốt.                                                                         |
| **Hydration**                      | Bước React ở browser gắn event listener vào HTML mà server đã trả về. Lỗi _hydration mismatch_ = HTML server render khác với client render — hay gặp khi đọc `localStorage`, `Date.now()`, `Math.random()` ngay lúc render. |
| **SSR**                            | Server render HTML cho mỗi request.                                                                                                                                                                                         |
| **Streaming + `Suspense`**         | Trả HTML theo từng phần: phần nhanh hiện trước, phần chậm gửi sau.                                                                                                                                                          |
| **LCP / CLS / INP**                | Ba chỉ số Core Web Vitals: tốc độ hiện nội dung chính / độ nhảy layout / độ trễ phản hồi khi bấm.                                                                                                                           |
| **TTL / `stale-while-revalidate`** | Thời gian cache còn "tươi" / cho phép trả bản cũ trong lúc âm thầm lấy bản mới.                                                                                                                                             |

---

## Giai đoạn 0 — Dựng nền

### ✅ Bước 0.1 — Khởi tạo Next.js + TypeScript

**Làm gì**: Chuyển 6 file HTML + `assets/` hiện tại vào `apps/storefront/_prototype/` (bản tham chiếu). Khởi tạo Next.js với TypeScript + App Router tại `apps/storefront/`.
**Xong khi**: `npm run dev` chạy, mở `localhost:3000` thấy trang mặc định của Next; `_prototype/index.html` vẫn mở được bằng browser để đối chiếu.

**Đã làm** (2026-09-22): Next.js 16.3.5 + React 19.2.8, App Router, TypeScript, ESLint, pnpm 9.15.9 (pin qua corepack), không dùng `src/`, không Tailwind (để bước 0.3). `pnpm install`, `pnpm build`, `pnpm dev` (log thấy "✓ Ready"), `npx tsc --noEmit`, `pnpm lint` đều chạy sạch. Đã thêm `.gitignore` ở root (node_modules/.next/Bazel output) và loại `_prototype/**` khỏi ESLint. Chưa mở được bằng browser thật trong sandbox này (không có quyền mạng/tab trình duyệt) — verify bằng build + tsc + lint sạch thay cho việc "nhìn thấy trang".

⚠️ **Đọc `apps/storefront/AGENTS.md` trước khi viết code Next.js.** File này tự sinh lại mỗi lần `next dev`/`next build` chạy, và nói rõ bản Next.js 16 này có breaking change so với dữ liệu huấn luyện của phần lớn model — phải tra `node_modules/next/dist/docs/` thay vì tin vào kiến thức cũ.

### Bước 0.2 — Bật TypeScript strict

**Làm gì**: Đảm bảo `"strict": true` trong `tsconfig.json`.
**Xong khi**: `npx tsc --noEmit` không báo lỗi.
**Vì sao**: Bật strict từ đầu thì mỗi lỗi chỉ phải sửa một chỗ. Bật sau khi đã có 5.000 dòng code sẽ ra hàng trăm lỗi cùng lúc và bạn sẽ tắt nó đi.

✅ **Đã xong sẵn** — `create-next-app` bản hiện tại sinh `tsconfig.json` với `"strict": true` mặc định, không cần sửa gì.

### ✅ Bước 0.3 — Tailwind + token màu hiện có

**Làm gì**: Cài Tailwind. Copy khối `:root { --coral: ...; --radius-lg: ...; }` từ `_prototype/assets/css/styles.css` vào `app/globals.css`. Map chúng vào `tailwind.config.ts` qua `theme.extend`.
**Xong khi**: Tạo một trang test có nút `className="bg-coral rounded-pill px-7 py-3.5 text-white"` → hiện đúng màu `#E8836F`, đúng font Quicksand, bo góc đúng như prototype.
**Vì sao**: Token là nguồn sự thật duy nhất về màu/spacing. Nếu gõ thẳng `#E8836F` vào component, sau này đổi màu thương hiệu sẽ phải sửa rải rác hàng trăm chỗ.

**Đã làm** (2026-09-22), nhưng cơ chế khác mô tả gốc ở trên vì cài được **Tailwind v4** (4.3.3), không phải v3: v4 không có `tailwind.config.ts` nữa — token khai báo thẳng trong `@theme { }` ở `app/globals.css`, Tailwind tự sinh class (`bg-coral`, `rounded-pill`, `shadow-md`...) từ đúng tên biến đó. Không có bước "map" riêng vì khai báo token _chính là_ cấu hình Tailwind.

Font (Quicksand/Baloo 2/Dancing Script) dùng `next/font/google` trong `app/layout.tsx` thay vì `<link>` Google Fonts như prototype — tự self-host + zero layout shift, nghĩa là **bước 4.2 (tối ưu font) coi như đã xong luôn**, không phải làm lại ở giai đoạn 4.

Verify: không mở được browser trong sandbox, nên xác nhận bằng cách build rồi `grep` thẳng vào CSS đã compile — tìm thấy đúng `#e8836f`, `--radius-pill:999px`, `--font-heading:"Baloo 2", "Baloo 2 Fallback"`, `--font-script:"Dancing Script", "Dancing Script Fallback"`, shadow `rgba(196,150,120,.1)` (Lightning CSS đổi thành `#c496781a`, cùng giá trị, khác định dạng). `tsc --noEmit` và `pnpm lint` đều sạch. `app/page.tsx` hiện là trang test tạm, sẽ bị thay bằng trang chủ thật ở Giai đoạn 1.

### ✅ Bước 0.4 — Lint, format, pre-commit hook

**Làm gì**: ESLint + Prettier + husky/lint-staged.
**Xong khi**: Cố tình commit một file sai format → bị hook chặn lại.

> **Cập nhật ở backend B0.3**: husky đã được bỏ. Hook của cả repo giờ là `.githooks/pre-commit` (shell thuần, `git config core.hooksPath .githooks`), vẫn gọi đúng `cd apps/storefront && pnpm exec lint-staged` cho phần frontend rồi chạy thêm lint Go. Phần dưới giữ lại làm lịch sử — cách nối hook mô tả ở đó không còn dùng; xem `CLAUDE.md` mục "Pre-commit hook".

**Đã làm** (2026-09-22): mọi thứ (`package.json`, `.prettierrc.json`, `.prettierignore`, `lint-staged.config.mjs`, `.husky/`) nằm gọn trong **`apps/storefront/`**, không có gì ở repo root. ESLint đã có sẵn từ `create-next-app`, thêm `eslint-config-prettier` để tắt các rule format trùng với Prettier.

**Lần đầu tôi làm sai**: đặt toàn bộ tooling này ở repo root, với lý do "git hook vốn dĩ là repo-wide". Bị nhắc lại là làm vậy không clean vì hiện tại toàn repo chỉ có `apps/storefront` là code thật — mọi thư mục khác chỉ là `README.md` placeholder. Cái giá phải trả đã hiện ra ngay: 2 `pnpm-lock.yaml` (root + `apps/storefront`) làm Turbopack suy luận sai project root, phải vá bằng `turbopack: { root: __dirname }`. Đó là dấu hiệu cấu trúc không tự nhiên — đã dọn lại toàn bộ vào `apps/storefront`, bỏ được luôn dòng vá đó (`next.config.ts` giờ trống trơn).

**Giới hạn thật phát hiện được khi dọn lại** (đọc thẳng `node_modules/husky/index.js`, không đoán): husky v9 kiểm tra `.git` tồn tại **ngay trong cwd của chính nó**, không dò lên thư mục cha. Vì vậy `"prepare": "husky"` chạy từ trong `apps/storefront` (không có `.git` riêng) luôn no-op — in ra `.git can't be found` nhưng không làm `pnpm install` fail (script luôn exit 0). Cách sửa: hàm lõi của husky nhận tham số là thư mục hook tuỳ chọn, nên gọi trực tiếp **từ repo root**, trỏ vào thư mục con:

```bash
node apps/storefront/node_modules/husky/bin.js apps/storefront/.husky
```

Lệnh này set `git config core.hooksPath apps/storefront/.husky/_` và tạo đúng file shim trong đó — chỉ cần chạy **một lần**. Đánh đổi: clone máy mới sẽ không tự động có hook (khác với husky dùng kiểu thông thường), phải chạy lại lệnh trên một lần. Đã ghi chi tiết + lý do vào `CLAUDE.md` mục "Pre-commit hook".

Route file → cấu hình (tất cả trong `apps/storefront/`):

- `package.json` — `"prepare": "husky"` (no-op vô hại, xem trên), devDependencies: `husky`, `lint-staged`, `prettier`, `eslint-config-prettier`
- `.prettierrc.json`, `.prettierignore` — loại `_prototype` (code cũ, không sửa nữa)
- `lint-staged.config.mjs` — file `.ts/.tsx/.js/.jsx` (trừ `_prototype`) chạy `prettier --write` rồi `eslint --fix`; file `.json/.css` chỉ chạy `prettier --write`
- `.husky/pre-commit` — `cd apps/storefront && pnpm exec lint-staged` (bắt buộc phải `cd` vì git luôn chạy hook với cwd = repo root, bất kể `core.hooksPath` trỏ vào đâu)

**Verify — cả 2 chiều, chạy từ repo root (đúng cách người dùng thật commit), không tạo commit thật nào**:

1. File cú pháp sai (`const x = ;`) → `git commit` từ root → hook chạy, prettier báo `SyntaxError`, toàn bộ bị revert, **exit code 1**, `git log` không có commit mới. ✅ Bị chặn đúng như kỳ vọng.
2. File hợp lệ nhưng sai style (`const   greeting='hello'`, thiếu semicolon) → stage rồi chạy `cd apps/storefront && pnpm exec lint-staged` trực tiếp (tránh tạo commit ngoài ý muốn) → tự sửa thành `const greeting = "hello";`, exit code 0. ✅ Tự sửa đúng như kỳ vọng.

Sau khi xác nhận hook hoạt động, đã chạy `prettier --write` một lần cho toàn bộ file thật đã có (docs, `package.json`) để repo ở trạng thái sạch trước commit đầu tiên — không có thay đổi nội dung, chỉ đổi cách trình bày bảng markdown và thụt lề JSON.

### ✅ Bước 0.5 — Quy ước thư mục

**Làm gì**: Tạo sẵn `app/`, `components/` (chia `layout/`, `ui/`, `product/`), `lib/`, `types/`, `messages/`.
**Xong khi**: Cấu trúc tồn tại và bạn giải thích được mỗi thư mục chứa gì.

**Đã làm** (2026-09-22): `components/{layout,ui,product}/`, `lib/`, `types/`, `messages/` đã tạo trong `apps/storefront/`. Mỗi thư mục có `README.md` ngắn giải thích ranh giới (ví dụ: `components/ui/` không được biết khái niệm "product", còn `components/product/` thì có) — viết ra thay vì chỉ nói miệng, để session/người sau không phải đoán lại. `components/layout/`, `components/ui/`, `components/product/` hiện trống (chưa có file, nên git chưa track) — sẽ có nội dung thật ngay ở Giai đoạn 1, không cần file giữ chỗ. `build`/`tsc`/`lint` vẫn sạch sau khi thêm.

Giai đoạn 0 hoàn tất — nền tảng (Next.js + TS strict + Tailwind + hook + cấu trúc thư mục) đã sẵn sàng để bắt đầu dựng UI thật.

---

## Giai đoạn 1 — Dựng lại UI bằng component (chưa có backend)

### ✅ Bước 1.1 — Định nghĩa type TRƯỚC khi viết component

**Làm gì**: `types/product.ts` với `Product`, `Category`, `Article`, `CartItem` — dựa trên các field đang có trong `_prototype/assets/js/catalog.js`.
**Xong khi**: Type tồn tại và `tsc` sạch.

**Đã làm** (2026-09-22): `Product`/`Category`/`CartItem` lấy field từ `_prototype/assets/js/catalog.js` (nguồn đầy đủ nhất — có cả `organic`/`bpafree` mà `home.js` không có) và `cart-store.js`; `Article` lấy từ nội dung tĩnh trong `_prototype/article.html` vì trang đó không có file JS data riêng (chỉ có xử lý nút đăng ký newsletter). Vài chỗ cố ý khác giá trị runtime của prototype thay vì copy y nguyên:

- `rating` là `number`, không phải string `'4.9'` như trong `catalog.js` — format hiển thị là việc của component, không phải của type.
- `ageRanges: AgeRange[]` (union type cho lọc) tách riêng khỏi `ageLabel` (chuỗi hiển thị "0–6 tháng") — hai việc khác nhau đang bị gộp chung vào field `age`/`ages` ở prototype.
- Icon/màu của category (`tint`, `stroke`, `path` trong `home.js`) **không** đưa vào type `Category` — đó là chi tiết trình bày, thuộc về component, không thuộc về hợp đồng dữ liệu.

`tsc --noEmit` và `pnpm lint` sạch.
**Vì sao**: Type là hợp đồng nội bộ. Component chỉ phụ thuộc vào _hình dạng dữ liệu_, không phụ thuộc vào _nguồn dữ liệu_ — nên ở giai đoạn 3 khi thay mock bằng API thật, bạn chỉ đổi nguồn, không phải sửa một dòng nào trong component.

### ✅ Bước 1.2 — Mock data theo đúng type

**Làm gì**: `lib/mock/products.ts` — chuyển 12 sản phẩm từ prototype sang, khai báo `const PRODUCTS: Product[]`.
**Xong khi**: `tsc` sạch (chứng tỏ mock khớp type).

**Đã làm** (2026-09-22): 12 sản phẩm từ `ALL` trong `_prototype/assets/js/catalog.js`, import type qua alias `@/types/product` (xác nhận alias hoạt động luôn, không phải đợi tới lúc viết component). Không có `reviewCount` cho bất kỳ sản phẩm nào — đúng như ghi chú ở bước 1.1, vì `catalog.js` chưa từng có field đó. `tsc --noEmit`, `pnpm lint`, `pnpm build` đều sạch; đếm tay xác nhận đủ 12 id, không trùng.

### ✅ Bước 1.3 — Layout dùng chung

**Làm gì**: `app/layout.tsx` + `components/layout/{TopBar,Header,Footer}.tsx`.
**Xong khi**: Hai trang bất kỳ đều có header/footer giống nhau mà **không copy-paste dòng nào**.

**Đã làm** (2026-09-22): `TopBar`/`Header`/`Footer` lấy đúng markup từ header/footer đầy đủ nhất trong prototype (`_prototype/index.html`) — cũng thêm `Logo.tsx` (không nằm trong 3 file doc yêu cầu, nhưng cần thiết vì logo xuất hiện cả ở Header lẫn Footer, đúng nguyên tắc "chỉ tách khi dùng ≥2 nơi" trong `components/README.md`). Cả 3 gắn thẳng vào `app/layout.tsx` (`<TopBar /><Header /><main>{children}</main><Footer />`) — đây là cách chứng minh "không copy-paste" **theo cấu trúc**, không phải theo lời hứa: mọi route trong tương lai tự động thừa hưởng, không có cách nào vô tình bị trùng lặp.

**Phát hiện thêm khi build**: prototype có 4 màu (`#6B5548`, `#E7D5C3`, `#C0A79A`, `#FFFDFA`) từng bị hardcode trực tiếp trong HTML/CSS thay vì đưa vào token — sai sót thật từ lúc build `_prototype/assets/css/styles.css` ban đầu. Đã thêm 4 token mới (`--color-label`, `--color-track`, `--color-icon`, `--color-input-bg`) vào `@theme` trong `app/globals.css` trước khi dùng, tránh lặp lại lỗi cũ trong component thật. `--color-track`/`--color-input-bg` chưa xuất hiện trong CSS đã build — bình thường, vì Tailwind v4 chỉ emit token thực sự được một utility class nào đó dùng tới; sẽ xuất hiện khi bước 1.4 (Button/Input) dùng đến.

**Bug tự gây ra và tự sửa**: `app/page.tsx` (trang test tạm từ bước 0.3) có sẵn `<main>` riêng — sau khi `layout.tsx` cũng bọc `children` trong `<main>`, HTML sinh ra bị lồng 2 thẻ `<main>` (vi phạm semantic HTML, chỉ được có 1 `<main>` mỗi trang). Sửa `page.tsx` đổi `<main>` thành `<div>`. Verify bằng `grep -c '<main'` trên HTML đã build ra đúng 1.

Thêm utility `container-page` vào `globals.css` (qua `@utility` của Tailwind v4) cho khối `max-width:1240px` — dùng lặp lại ở mọi section trong prototype, không chỉ header/footer, nên đáng để có utility chung ngay từ bước này thay vì lặp lại `max-w-[1240px] mx-auto px-6` thủ công mỗi nơi.

Verify: build ra HTML tĩnh cho `/`, `grep` xác nhận đủ nội dung header/footer mong đợi (kèm 1 test âm để chắc không phải false positive). `tsc`, `pnpm lint`, `pnpm build` đều sạch.
**Vì sao**: Đây là bước trả nợ lớn nhất của prototype — header/footer hiện đang bị nhân bản ở cả 6 file HTML, sửa logo là phải sửa 6 chỗ.

### ✅ Bước 1.4 — Component nguyên tử

**Làm gì**: `Button`, `Badge`, `Card`, `Price`, `PlaceholderImage` trong `components/ui/`.
**Xong khi**: Mở cạnh prototype, nhìn không ra khác biệt.
**Vì sao**: `Price` nên là component riêng ngay từ đầu — giai đoạn 2 sẽ cần format theo locale, và bạn sẽ chỉ phải sửa đúng một file.

**Đã làm** (2026-09-22): cả 5 component, mỗi cái nhận đúng biến thể có trong prototype qua prop `variant`/`size`/`layout` thay vì tên class CSS:

- `Button`: `primary`/`outline`/`soft`/`dashed`/`plain` × `md`/`sm`, cờ `block`
- `Badge`: `safe`/`vn`/`age` × `sm`/`lg`
- `Card`: `padded` (clamp padding giống prototype `.card-pad`)
- `Price`: xuất `formatVnd()` — đúng hàm `vnd()` cũ trong `cart-store.js`, chỉ khác là giờ nằm ở **một chỗ duy nhất**; hỗ trợ `layout="stacked"` (product card) và `layout="inline"` (product detail, dùng ở bước sau)
- `PlaceholderImage`: gộp `.ph-box` + `.ph` thành một component, `shape="rect"|"circle"`

**Phát hiện thêm 2 màu bị hardcode** (`#F5E4D2` sọc placeholder, `#E8A392` viền nút dashed) — thêm token `--color-ph-stripe`, `--color-add-accent`, `--shadow-coral` (shadow riêng cho CTA, khác họ `--shadow-*` nâu ấm dùng cho card/panel).

⚠️ **Suýt tạo bug thật**: định đặt tên token màu viền nút dashed là `--color-dashed` — Tailwind sẽ sinh ra class `border-dashed`, trùng thẳng với utility có sẵn của Tailwind (border-style: dashed). Phát hiện trước khi dùng, đổi tên thành `--color-add-accent`. Đây là lớp lỗi mới, khác lớp "quên tokenize" ở bước 1.3 — cần nhớ khi đặt tên token: tránh trùng với danh sách từ khoá border-style của Tailwind (`solid`/`dashed`/`dotted`/`double`/`hidden`/`none`).

**Verify**: không mở được browser, nên thay `app/page.tsx` (trang test tạm) thành trang render đủ cả 5 component với mọi biến thể, build ra HTML tĩnh rồi `grep` xác nhận đúng nội dung (label nút, badge, giá đã format đúng `629.000...₫`) + xác nhận từng token mới đã xuất hiện thật trong CSS đã build (`--color-add-accent`, `--color-ph-stripe`, `shadow-coral` — riêng `--color-track`/`--color-input-bg` chưa xuất hiện vì chưa component nào dùng, sẽ có ở bước sau khi làm form). `tsc`, `pnpm lint`, `pnpm build` đều sạch.

### ✅ Bước 1.5 — `ProductCard` + `ProductGrid`

**Làm gì**: Nhận `Product` qua props, render badge/giá/ảnh placeholder.
**Xong khi**: Trang test render 12 sản phẩm từ mock, layout khớp prototype ở cả 1440px và 360px.

**Đã làm** (2026-09-22): `components/product/{ProductCard,ProductGrid}.tsx`, dùng lại đủ cả 5 component từ bước 1.4 (`Badge`, `Price`, `PlaceholderImage`). `ProductGrid` chỉ là `grid-template-columns: repeat(auto-fill, minmax(250px, 1fr))` y hệt `.grid-products` của prototype — thuần CSS Grid, không media query/JS, nên hành vi reflow ở 1440px/360px giống hệt nhau không cần kiểm tra riêng từng breakpoint (toán CSS Grid tự đảm bảo).

**Sửa một lỗi semantic/a11y thật của prototype, không chỉ port nguyên xi**: `_prototype`'s card là một `<a>` bọc toàn bộ, bên trong lại có `<span class="add-btn">` giả làm nút bấm (không dùng bàn phím focus được, không phải `<button>` thật) — nested interactive element, sai chuẩn HTML. `ProductCard` mới dùng pattern "stretched link": `<Link>` phủ toàn thẻ qua `absolute inset-0`, nút thêm giỏ là `<button>` thật nằm `relative z-10` đè lên trên — vừa giữ được "bấm đâu trong card cũng mở sản phẩm", vừa có nút bấm giữ đúng chuẩn accessibility.

**Verify — phát hiện một điều cần hiểu về Next.js, không phải bug**: đếm text bằng `grep`/`.count()` trên HTML đã build ra **gấp đôi** kỳ vọng (18 thay vì 9 badge "Hàng Việt Nam CLC", 24 thay vì 12 product-card div...) trong khi `href="/product"` và nút thêm giỏ vẫn đúng 12. Soi kỹ mới thấy: Next.js nhúng thêm **RSC flight payload** (dữ liệu phục vụ hydrate, dạng JSON escape `\"...\"`) vào cuối cùng file HTML tĩnh — làm nội dung xuất hiện 2 lần trong file dù DOM thật chỉ render đúng 1 lần. Verify đúng bằng cách cắt HTML tại điểm `self.__next_f.push` bắt đầu (script payload), chỉ đếm phần trước đó — ra đúng 12 card, 9 badge VN, 12 badge an toàn, 1 "Vinamilk Organic". `tsc`, `pnpm lint`, `pnpm build` đều sạch.

### Bước 1.6 — Port 6 trang, mỗi trang một PR

**Làm gì**: Theo thứ tự: trang chủ → danh mục → chi tiết sản phẩm → giỏ hàng → bài viết → tài khoản.
**Xong khi** (mỗi trang): mở prototype và bản mới cạnh nhau ở 1440px và 360px, không khác biệt đáng kể.

#### ✅ Trang chủ (2026-09-22)

`app/page.tsx` giờ là trang thật, không còn trang test. Ghép từ component có sẵn (bước 1.3–1.5) + 7 section mới trong `app/_sections/` (thư mục `_` = private folder của Next.js, không tạo route, chỉ dùng riêng cho trang chủ — khác `components/` là nơi cho thứ **dùng lại được ở nhiều trang**): `Hero`, `CategoryGrid`, `FeaturedProducts` (client — component tương tác đầu tiên của Giai đoạn 1, có state lọc theo tuổi), `TrustGrid`, `Testimonials`, `GuidesPreview`, `NewsletterPanel` (client — state nút submit).

Thêm 2 component `ui/` dùng chung ngoài kế hoạch gốc, vì biết chắc sẽ cần lại ở trang danh mục (bước tiếp theo), không phải đoán:

- `PillButton` — nút lọc/sort dạng viên thuốc, prototype dùng lại y hệt ở trang danh mục
- `SectionHeading` — cặp "eyebrow + title" lặp lại 4 lần chỉ riêng trang chủ

**Sửa 1 chỗ lỗi thiết kế component tự gây ra**: dùng `<Button asChild>` cho nút CTA điều hướng ("Mua sắm cho bé") — nhưng `Button` chỉ render `<button>`, không hỗ trợ `asChild`. Sửa bằng cách tách `Button` (button thật, dùng cho submit/action) và `LinkButton` (render `<Link>`, dùng cho điều hướng) share chung 1 hàm `buttonClasses()` — đúng nguyên tắc đã áp dụng ở `ProductCard`: không lồng element tương tác vào nhau, và không dùng sai loại thẻ cho hành vi khác nhau (submit vs điều hướng).

**Dữ liệu**: hiển thị đủ 12 sản phẩm mock (không giới hạn 8 như `home.js` gốc) — `home.js` từng có một danh sách sản phẩm riêng, hơi lệch dữ liệu so với `catalog.js` (khác field `reviews` vs `sold`, khác `ageRanges` của p6). Giờ chỉ còn một nguồn `PRODUCTS` duy nhất — đúng mục đích bước 1.1/1.2, không tái tạo lại 2 bản dữ liệu lệch nhau.

**Verify**: build ra HTML tĩnh, cắt tại `self.__next_f.push` (bài học bước 1.5) rồi mới `grep` từng phần nội dung. Có 1 false-negative đáng ghi nhớ: `{cat.count} sản phẩm` không tìm thấy dạng chuỗi liền `"148 sản phẩm"` — vì React chèn `<!-- -->` giữa 2 text node JSX liền kề (`{expression}` và literal string) để tránh nhầm lẫn lúc hydrate. Không phải bug, chỉ là cách grep phải tách riêng từng phần khi kiểm tra nội dung ghép từ biến + chữ tĩnh. `tsc`, `pnpm lint`, `pnpm build` đều sạch.

Còn 5 trang: danh mục → chi tiết sản phẩm → giỏ hàng → bài viết → tài khoản.

#### ✅ Danh mục (2026-09-22)

`app/catalog/page.tsx` — breadcrumb + hero panel (server) + `CatalogBrowser` (client, `app/catalog/_components/`). Đây là component client phức tạp nhất tới giờ: 4 nhóm filter (tuổi/nhóm sản phẩm/khoảng giá/chứng nhận) + sort, cùng thuật toán lọc y hệt `_prototype/assets/js/catalog.js` (kể cả hàm `priceBand()`), chỉ đổi từ thao tác DOM trực tiếp sang state React.

2 thứ tách riêng vì biết chắc dùng lại (không phải đoán):

- `Breadcrumb` (`ui/`) — 4 trang còn lại đều có
- `FilterCheckbox` (`app/catalog/_components/`, chưa đưa lên `ui/` vì hiện chỉ trang này dùng) — checkbox tuỳ biến bằng Tailwind `peer`/`peer-checked:`, thay cho cách cũ của prototype (`::before` + data-URI SVG). **Cải thiện thật, không chỉ viết lại**: input ẩn của prototype (`opacity:0;width:0;height:0`) không có style focus nào — bàn phím tab tới mà không thấy gì. Bản mới dùng `sr-only` + `peer-focus-visible:ring-2`, giữ được accessibility mà prototype thiếu.

**Một phát hiện về Next.js khác, không phải bug**: route 1 segment như `/catalog` build ra `.next/server/app/catalog.html` (phẳng), không phải `catalog/index.html` như tôi mặc định theo thói quen từ trang chủ (`/` → `index.html`). Lần đầu verify bị `FileNotFoundError`, phải `find .next -iname "*.html"` để tìm đúng chỗ. Đã ghi vào `CLAUDE.md`.

Verify: build ra `/catalog`, cắt tại `self.__next_f.push`, `grep` xác nhận đủ nội dung (breadcrumb, hero, cả 4 nhóm filter, ô tư vấn) + đếm đúng 17 checkbox (5+5+4+3) + đúng 12 sản phẩm hiển thị mặc định (chưa lọc gì). `tsc`/`lint`/`build` đều sạch.

Còn 4 trang: chi tiết sản phẩm → giỏ hàng → bài viết → tài khoản.

#### ✅ Chi tiết sản phẩm (2026-09-22)

`app/product/page.tsx` — breadcrumb + gallery + badge/title/rating (server) + `PurchaseBox` (client: biến thể/số lượng/giá/thêm giỏ) + `ProductTabs` (client: mô tả/thành phần/hướng dẫn/đánh giá) + related products (server, dùng `ProductMiniCard` mới). Y hệt logic gốc trong `_prototype/assets/js/product.js`: đổi biến thể đổi giá hiển thị, "Thêm vào giỏ" hiện "Đã thêm vào giỏ ♥" 2 giây rồi quay lại.

**Tách `ProductMiniCard` (`components/product/`) vì biết chắc dùng lại** — không dùng `ProductCard` đầy đủ (không có brand/rating/badge VN/nút thêm giỏ) vì 4 sản phẩm liên quan ở đây (và tương tự ở bài viết/wishlist tài khoản sắp tới) chưa từng có bản ghi catalog đầy đủ trong prototype — chỉ là tham chiếu hiển thị (tên/tuổi/giá), không phải tồn kho thật. Nhận props phẳng thay vì `Product` type, không nhét dữ liệu giả vào `PRODUCTS` mock chỉ để khớp type.

**Cập nhật (khi làm bước giỏ hàng ngay sau đây)**: đoạn ghi chú gốc ở đây nói cart "chưa nối thật, đợi bước 3.4" — sau khi đọc lại kỹ, đó là hiểu chưa chính xác. Giỏ hàng khách vãng lai (`localStorage`) **không cần backend gì cả**, nên porting đúng nghĩa trang giỏ hàng bắt buộc phải có cart thật ngay từ bây giờ. Bước 3.4 chỉ nói về việc **merge với server khi đăng nhập** — một lớp phủ thêm sau này, không phải điều kiện để có giỏ hàng cục bộ. Đã nối thật `PurchaseBox` với store thật ở phần dưới.

Verify: build `/product`, cắt tại flight payload, `grep` xác nhận đủ nội dung (giá/giá cũ/tiết kiệm, biến thể, 4 perk, cả 4 tab mặc định + tab đánh giá, 4 sản phẩm liên quan). Đếm `href="/product"` ra đúng 4 (khớp 4 `ProductMiniCard`) sau khi sửa một phép tính sai trong chính script verify (không phải lỗi component). `tsc`/`lint`/`build` đều sạch.

Còn 3 trang: giỏ hàng → bài viết → tài khoản.

#### ✅ Giỏ hàng (2026-09-23)

Đây là bước cart chuyển từ "chưa nối" sang **thật sự hoạt động**, dùng đúng **Zustand** đã chọn từ đầu trong `frontend-plan.md` §1 (chưa dịp dùng tới cho đến giờ):

- `lib/cart-store.ts` — port nguyên `_prototype/assets/js/cart-store.js`: cùng key `localStorage` (`nhabe_cart_v1`), cùng data mặc định, cùng logic merge-theo-id khi `add()`. Dùng `zustand/middleware persist` thay vì tự viết `read`/`save`/`JSON.parse` tay — Zustand lo phần đó.
- `components/layout/CartBadge.tsx` — client leaf duy nhất trong `Header` (vốn là server component), đọc store hiển thị số lượng thật thay vì `"Giỏ · 0"` cứng.
- `components/product/AddToCartButton.tsx` — client leaf tách khỏi `ProductCard`, gọi `store.add()` thật. `CatalogBrowser`/trang chủ dùng chung `ProductCard` nên tự động được nối theo.
- `PurchaseBox` (trang chi tiết sản phẩm) — nối `store.add()` thật thay vì chỉ đổi label tạm.
- `app/cart/page.tsx` (bước chỉ số 1-2-3, tĩnh) + `app/cart/_components/CartView.tsx` (client: danh sách sản phẩm, thanh miễn phí ship, form giao hàng tĩnh, chọn thanh toán, mã giảm giá, tổng kết, đặt hàng).

**Quyết định giữ nguyên (nhắc lại, không phải bỏ sót)**: `cart.html` gốc có header đơn giản hơn (không topbar, không search/nav) — kiểu "checkout distraction-free" khá phổ biến. Vẫn giữ đúng quyết định ở bước 1.3 (một `Header`/`Footer` nhất quán cho mọi trang) thay vì đặc cách riêng cho trang này, để không phá vỡ kiến trúc layout đã chọn.

**Bắt lại đúng lớp lỗi cũ ngay trong lúc code, trước khi build**: nút "Tiếp tục mua sắm" ở trạng thái giỏ trống viết `<Link><Button>...</Button></Link>` — lồng `<button>` trong `<a>`, đúng bug đã sửa ở `ProductCard` từ bước 1.5. Đổi sang `LinkButton`, quét lại toàn file bằng `grep` để chắc không còn chỗ nào lồng tương tự.

**Verify**: build `/cart`, cắt tại flight payload, `grep` xác nhận đủ nội dung. Hai "thất bại" ban đầu hoá ra đều là lỗi trong chính script verify, không phải bug: (1) tìm `"Giỏ · 4"` không thấy — vì React chèn `<!-- -->` giữa `"Giỏ · "` và `{count}` (đúng bẫy đã ghi ở bước 1.6 trang chủ), sửa cách tìm thì thấy đúng `Giỏ · <!-- -->4`; (2) tìm text "để được miễn phí giao hàng" không thấy — vì giỏ mặc định (3 sản phẩm, tổng 1.701.000₫) đã **vượt** ngưỡng miễn phí ship 399.000₫ nên component đúng đắn hiện nhánh khác ("đã được miễn phí"), không phải bug. `tsc`/`lint`/`build` đều sạch.

Còn 2 trang: bài viết → tài khoản.

#### ✅ Bài viết (2026-09-23)

`app/article/page.tsx` — gần như hoàn toàn server component (không có state/tab nào cần chuyển, khác hẳn trang chi tiết sản phẩm), chỉ trừ `NewsletterForm` (client, đã có sẵn) làm leaf. Nội dung tĩnh port thẳng từ `_prototype/article.html`: breadcrumb, tiêu đề/tác giả/ngày, ảnh hero, thân bài (đoạn văn, heading, quote, danh sách 7 bước đánh số), khung lưu ý, card tác giả, sản phẩm dùng trong bài, bài viết liên quan, newsletter.

**Tách thêm 2 component dùng chung trước khi build trang này** (phát hiện khi so `article.html` với `GuidesPreview`/`NewsletterPanel` của trang chủ đã build ở bước 1.6 — không phải đoán trước, mà thấy trùng thật khi đọc code cũ):

- `NewsletterForm` (`ui/`) — tách phần form+nút+state ra khỏi `NewsletterPanel` (trang chủ), vì bài viết cần y hệt form đó nhưng phần chữ xung quanh khác (không có dòng "Tặng ngay mã giảm..."). Đã refactor lại `NewsletterPanel` để dùng chung, verify trang chủ không vỡ sau khi sửa.
- `BlogCard` (`ui/`, không phải `product/` — không đụng tới `Product`/domain sản phẩm nào) — tách khỏi `GuidesPreview`, `excerpt` để `?` vì bài viết liên quan ở trang này **không có** excerpt (khác trang chủ), có class margin-top khác nhau tuỳ có/không excerpt, port đúng behavior đó bằng conditional class thay vì 2 component riêng.

**Lại dùng nhầm class `section`/`section-title` chưa định nghĩa** — cùng lỗi y hệt ở `CategoryGrid` (bước 1.6 trang chủ), bắt được ngay khi lint/tsc chạy, sửa tạm thành `pt-[72px] pb-2` + heading Tailwind thật trước khi build. Lặp lần 2 nên xử lý dứt điểm ngay thay vì ghi chú chờ lần 3: thêm `@utility section-pad` thật vào `app/globals.css` (`padding-top: 72px; padding-bottom: 0.5rem`), rồi thay cả 4 chỗ đang gõ tay `pt-[72px] pb-2` (`FeaturedProducts`, `CategoryGrid`, `GuidesPreview`, `app/article/page.tsx`) sang dùng `section-pad`. Verify: build lại, grep CSS compiled ra đúng `section-pad{padding-top:72px;padding-bottom:.5rem}`, không còn chỗ nào gõ tay pattern cũ, `tsc`/`lint`/`build` vẫn sạch, cả 4 trang liên quan (`/`, `/article`) render lại đúng như trước.

**Verify**: build `/article`, cắt tại flight payload, `grep` xác nhận đủ nội dung + đúng 7 bước + đúng 4 `ProductMiniCard`. Đếm `href="/article"` ra 5 (không phải 3) lúc đầu tưởng sai — thật ra đúng: 3 `BlogCard` liên quan + 1 breadcrumb + 1 link nav "Cẩm nang mẹ bỉm" trong `Header` toàn cục (trang nào cũng có). Rebuild lại `/` để xác nhận refactor `NewsletterForm`/`BlogCard` không làm vỡ trang chủ — vẫn render đúng. `tsc`/`lint`/`build` đều sạch.

Còn 1 trang: tài khoản.

#### ✅ Tài khoản (2026-09-23)

`app/account/page.tsx` (server, hero gradient panel: avatar, tên, 2 badge hạng thành viên, 3 số liệu) + `app/account/_components/AccountDashboard.tsx` (1 client component duy nhất cho toàn bộ khu vực 2 cột: menu 5 tab + panel nội dung). Gộp thành 1 client leaf thay vì tách nhỏ hơn vì cùng lý do như `CatalogBrowser` (bước 1.6 danh mục): tab đang chọn của menu và panel đang hiển thị là **cùng một state**, mà 2 phần đó lại là 2 nhánh JSX anh em (`<aside>` menu vs cột nội dung) chứ không phải cha/con — không thể tách qua ranh giới server/client mà không cần Context.

**Khác `_prototype` một chỗ, có chủ đích**: 5 panel gốc đều nằm trong DOM cùng lúc, ẩn bằng `display:none` khi không active. Ở đây dùng `{tab === "profile" && (...)}` — chỉ panel đang chọn được render/mount. Nhẹ DOM hơn và đúng cách React thường làm; đánh đổi duy nhất là state nội bộ của một panel không được giữ khi chuyển sang tab khác rồi quay lại (ví dụ không có state nào đáng giữ ở đây — orders/address/wishlist/voucher đều là nội dung tĩnh, không có input).

**"Đăng xuất" cố ý không port y hệt hành vi gốc**: `account.js` gán `onclick` gọi `window.location.href = 'index.html'` — giả lập đăng xuất dù không có phiên đăng nhập thật nào để xoá. Vì app chưa có auth thật (chưa tới Giai đoạn 3), port thành `LinkButton href="/"` — một điều hướng thật, không phải logic đăng xuất giả. Tương tự, nút "Sửa"/"Xoá" ở sổ địa chỉ vốn cũng là link trỏ về chính `account.html` (không có xử lý gì) trong bản gốc — giữ nguyên là `<Link href="/account">`, đúng bản chất "chưa nối logic thật" của chính prototype, không tự chế thêm hành vi.

**Toggle nhận thông báo lên real `<button role="switch" aria-checked>`** — bản gốc chỉ là `<button>` không có `aria-*`, cùng dạng cải thiện a11y như `FilterCheckbox` (bước 1.6 danh mục).

**Wishlist dùng mảng tĩnh riêng, không lookup từ `PRODUCTS`**: 3/4 tên+giá trùng khớp mock catalog hiện có, 1 món ("Máy tiệt trùng...") thì không — giữ cả 4 làm mảng phẳng cho nhất quán, giống cách `RELATED_PRODUCTS` của trang bài viết đã làm (bước trước), thay vì trộn lẫn lookup theo id với 1 item viết tay.

**Nhân tiện dọn nợ kỹ thuật đang ghi chú chờ**: utility `pt-[72px] pb-2` gõ tay lặp lại 4 lần (đã ghi nhận ở bước bài viết) được promote thành `@utility section-pad` thật trong `globals.css`, áp dụng lại cho cả 4 chỗ cũ — xử lý ngay khi tiện tay thay vì để dồn tới lần thứ 3.

**Verify**: `tsc`/`lint`/`build` sạch, route `/account` xuất hiện trong danh sách build. `grep` HTML đã build (cắt tại flight payload) xác nhận: breadcrumb, tên, 2 badge hạng, 5 tiêu đề panel (chỉ panel "Thông tin cá nhân" — tab mặc định — thực sự render, đúng như thiết kế), Bé Sóc/Bé Bơ, 2 dòng tuỳ chọn thông báo, khối "Điểm Mẹ Bỉm", nút "Đăng xuất" — đều đúng số lần xuất hiện kỳ vọng.

Đã port đủ 6 trang. Còn lại bước 1.7 (xác minh vị trí `'use client'`) và Giai đoạn 2 (i18n).

### Bước 1.7 — Đặt `'use client'` đúng chỗ

**Làm gì**: Chỉ những thứ thực sự cần tương tác mới là Client Component: filter danh mục, tab sản phẩm, bộ chọn số lượng, badge giỏ hàng, toggle thông báo. Phần còn lại giữ Server Component.
**Xong khi**: Mở DevTools → Network → chặn JavaScript → **vẫn thấy đầy đủ nội dung trang** (chữ, giá, ảnh). Nếu trang trắng thì bạn đang render bằng client, sai hướng.
**Vì sao**: Đặt `'use client'` ở `layout.tsx` hay `page.tsx` gốc sẽ khiến **toàn bộ cây con** thành Client Component, mất hết lợi ích của Server Component (SEO và tốc độ). Nguyên tắc: `'use client'` chỉ nằm ở **lá** của cây.

⚠️ **Bẫy cụ thể**: badge giỏ hàng đọc `localStorage`. Không được đọc lúc render — phải đọc trong `useEffect`, nếu không sẽ lỗi hydration mismatch (server không có `localStorage` nên render số khác với browser).

#### ✅ Bước 1.7 (2026-09-23)

**Rà soát `'use client'`**: `grep -rl '"use client"' app/ components/ lib/` ra đúng 9 file, tất cả đều là lá thật sự (không có `page.tsx`/`layout.tsx` nào), mỗi file đều dùng `useState`/`useEffect`/event handler thật: `FeaturedProducts`, `CatalogBrowser`, `PurchaseBox`, `ProductTabs`, `AccountDashboard`, `CartView` (bộ lọc/tab/số lượng/panel — đều là state cần chia sẻ giữa các phần tử anh em, không thể tách nhỏ hơn), `AddToCartButton`, `CartBadge`, `NewsletterForm` (leaf thật sự, mỗi cái chỉ bọc đúng phần cần tương tác).

**Phát hiện bug thật khi soi kỹ đúng bẫy đã cảnh báo ở trên** — không phải giả định, đã verify bằng script Node chạy trực tiếp `zustand@5.0.15`'s `persist` middleware với `localStorage` giả lập: `create()` rehydrate **đồng bộ**, ngay trong lúc gọi `create()`, nếu `localStorage` thật tồn tại (`persist.hasHydrated()` đã `true` ngay sau khi `create()` return, state đã là dữ liệu đã lưu chứ không phải default). Nghĩa là: trên client, **trước khi React kịp render lần đầu**, store đã mang dữ liệu thật từ `localStorage` — trong khi HTML server render (không có `localStorage`) lại dùng `DEFAULT_ITEMS`. `CartBadge.tsx` đọc `items` lúc render (đúng như code từ trước) nhưng dòng comment ở đó (và ở `cart-store.ts`) lại khẳng định sai là "server và lần render đầu trên client giống nhau, không mismatch" — thực ra chỉ đúng khi giỏ hàng thật sự trùng với `DEFAULT_ITEMS` (ví dụ lần đầu mở web, chưa từng thêm/xoá gì).

**Sửa**: thêm `skipHydration: true` vào `persist(...)` trong `cart-store.ts` — điều này tắt rehydrate tự động, để lần render đầu trên client dùng đúng `DEFAULT_ITEMS` giống server. Sau đó `CartBadge` gọi `useCartStore.persist.rehydrate()` trong `useEffect` (chạy sau mount) để áp dụng dữ liệu thật — đúng tinh thần "đọc trong `useEffect`" mà bảng bẫy phổ biến ở cuối tài liệu này đã ghi, chỉ cần gọi ở một nơi (`CartBadge` nằm trong `Header`, có mặt ở mọi trang qua root layout) vì toàn app dùng chung một store instance.

**Verify lại bằng repro script** (`zustand` thật, `localStorage` giả có state khác default): trước khi gọi `rehydrate()` thủ công, state client vẫn là default (khớp SSR); sau khi gọi, state đổi đúng thành dữ liệu đã lưu. Rebuild lại toàn bộ 6 route, `grep` HTML đã build xác nhận mỗi trang vẫn hiện đúng 1 lần "Giỏ · 4" (từ `DEFAULT_ITEMS`, không đổi) — không có regression ở phần SSR. `tsc`/`lint`/`build` sạch.

---

## Giai đoạn 2 — i18n (làm sớm, đừng để sau)

### Bước 2.1 — Chuyển route sang `[locale]`

**Làm gì**: Cài `next-intl`. Di chuyển `app/*` → `app/[locale]/*`. Thêm `middleware.ts` để detect/redirect locale. Cấu hình `localePrefix: 'always'`, locale `vi` + `en`, mặc định `vi`.
**Xong khi**: `/vi` và `/en` đều mở được; vào `/` thì tự redirect sang `/vi`.

#### ✅ Bước 2.1 (2026-09-23)

Cài `next-intl@4.14.6` (đã hỏi và được xác nhận trước khi cài, theo đúng quy định "hỏi trước khi thêm dependency mới"). Đọc trực tiếp file `.d.ts` đã compile trong `node_modules/next-intl` (thay vì dựa vào kiến thức cũ) để xác nhận đúng API bản hiện tại: `defineRouting`, `createMiddleware`, `createNavigation`, `getRequestConfig`, `setRequestLocale`, `NextIntlClientProvider`.

**Hạ tầng mới**: `i18n/routing.ts` (`defineRouting({locales:['vi','en'], defaultLocale:'vi', localePrefix:'always'})`), `i18n/navigation.ts` (`createNavigation` xuất `Link`/`redirect`/`usePathname`/`useRouter`/`getPathname`), `i18n/request.ts` (`getRequestConfig`, dùng `hasLocale` validate), `messages/vi.json` + `messages/en.json` (rỗng `{}` — nội dung thật để bước 2.2), `next.config.ts` bọc `createNextIntlPlugin()`.

⚠️ **`middleware.ts` đã bị Next.js 16 đổi tên thành `proxy.ts`** (hành vi giữ nguyên, chỉ đổi tên file + tên export — xem `node_modules/next/dist/docs/.../proxy.md`, `middleware.md` chỉ còn ghi chú deprecation). Đã tạo `proxy.ts` ở root (không phải `middleware.ts`), `export default createMiddleware(routing)`, matcher loại trừ `api|_next|_vercel|file có đuôi mở rộng`. Xác nhận đã đăng ký đúng qua `.next/server/functions-config-manifest.json` (key `/_middleware`, matcher regex khớp chính xác) — không tin vào `.next/server/middleware-manifest.json` (rỗng, có vẻ là format cũ Next 16 không dùng nữa cho Proxy).

**Di chuyển route**: toàn bộ `app/*` (6 trang + `_sections/`) → `app/[locale]/*` bằng `mv` thường (chưa từng commit git nên không cần `git mv`). Xoá `app/layout.tsx` cũ, tạo `app/[locale]/layout.tsx` làm root layout mới — xác nhận qua chính tài liệu Next.js đã cài (`layout.md`): "root layout có thể nằm dưới một dynamic segment, ví dụ `app/[locale]/layout.tsx`" nên **không cần** giữ `app/layout.tsx` riêng. `app/favicon.ico` **giữ nguyên ở `app/` gốc** — tài liệu Next xác nhận favicon chỉ nhận diện được ở đúng root segment, đưa vào `[locale]` sẽ mất icon.

**Đổi toàn bộ `Link` từ `next/link` sang `@/i18n/navigation`** ở 12 file (kể cả `Button.tsx`'s `LinkButton` và `Breadcrumb`/`BlogCard`/`ProductMiniCard`/`ProductCard`/`Logo`/`Header`/`CartView`/`CatalogBrowser`/`AccountDashboard`/`CategoryGrid`/`GuidesPreview`) — bắt buộc, không phải tuỳ chọn: `next/link` thường sẽ điều hướng tới URL không có locale, bị `proxy.ts` redirect về locale mặc định, mất locale hiện tại của người dùng mỗi lần bấm link. Nhân tiện phát hiện và sửa 2 chỗ dùng `<a href="/...">` thô (không qua `Link` nào cả) sót lại từ trước: `Footer.tsx` (danh sách link chân trang) và `app/[locale]/product/page.tsx` (link tên thương hiệu) — bắt được nhờ `pnpm lint`'s rule `no-html-link-for-pages`, không phải tự soát ra.

**Kiểm tra `href="#why-us"` (anchor nội trang trong `Header`) không bị next-intl's `Link` prefix nhầm thành `/vi#why-us`**: đọc thẳng source đã compile của `next-intl` (`isLocalizableHref`/`isRelativeHref` trong `dist/esm/development/shared/utils.js`) — href không bắt đầu bằng `/` bị coi là "không thể localize" và giữ nguyên, xác nhận an toàn trước khi tin tưởng đổi hàng loạt.

**Bug thật gặp phải, không phải giả định — Tailwind v4 quét sai thư mục có tên chứa `[` `]`**: sau khi restructure, `pnpm build` báo `CssSyntaxError: Missed semicolon` ngay trong CSS do chính Tailwind sinh ra (không phải trong code mình viết). Xác minh nguyên nhân bằng cách đổi tạm tên `app/[locale]` sang tên không có ngoặc vuông rồi build lại — lỗi biến mất hoàn toàn, không đổi gì khác. Kết luận: bộ quét content tự động của Tailwind v4 hiểu nhầm `[locale]` là một glob character-class thay vì tên thư mục thật, làm hỏng CSS sinh ra. Sửa bằng cách thêm dòng `@source "../app/\[locale\]";` (escape ngoặc vuông) vào đầu `app/globals.css`, đọc trực tiếp `node_modules/.pnpm/tailwindcss@.../dist/lib.js` để xác nhận đúng cú pháp `@source`/`not`/`inline(...)` hỗ trợ trong đúng bản đã cài (4.3.3) thay vì đoán. Verify lại: `rounded-\[18px\]{border-radius:18px}` (class chỉ dùng trong `AccountDashboard.tsx`) có mặt trong CSS đã compile — xác nhận scanner quét đúng nội dung bên trong `app/[locale]/**`, không chỉ né lỗi.

**Một quan sát chưa truy đến cùng, không chặn tiến độ**: sau khi restructure, chỉ `/cart` được prerender tĩnh (`● /vi/cart`, `● /en/cart` qua `generateStaticParams`), 5 route còn lại (kể cả trang chủ) chuyển thành `ƒ Dynamic` (render theo từng request) dù code không có gì khác biệt rõ ràng (không đọc `cookies()`/`headers()`, cùng dùng `metadata` tĩnh). Không tìm ra nguyên nhân cụ thể sau khi so sánh từng file. Không coi đây là lỗi cần chặn: kiến trúc đã chọn ở `docs/frontend-plan.md` §2 là "SSR + `Cache-Control` tường minh, không ISR", nên `ƒ Dynamic` thực ra khớp hướng đã chọn hơn là all-static trước đây — chỉ ghi lại để nếu có ai gặp lại thì đỡ mất công điều tra từ đầu.

**Verify cuối**: `tsc`/`lint`/`build` sạch. `<html lang="vi">` / `<html lang="en">` đúng theo từng locale trong HTML đã build. Grep HTML của `/vi/cart` và `/en/cart` (cắt tại flight payload): mọi link nội bộ đều có prefix đúng locale (`/vi/account`, `/vi/article`, `/vi/cart`, `/vi/catalog`, `/vi/product` — và tương ứng `/en/*`), không link nào thiếu prefix.

### Bước 2.2 — Rút toàn bộ chuỗi cứng ra file message

**Làm gì**: `messages/vi.json` + `messages/en.json`. Mọi chuỗi hiển thị đi qua `useTranslations()` / `getTranslations()`.
**Xong khi**: `grep -rn "[àáâãèéêìíòóôõùúýăđĩũơưạảấầẩẫậắằẳẵặẹẻẽếềểễệỉịọỏốồổỗộớờởỡợụủứừửữựỳỵỷỹ]" components/ app/` **không còn kết quả nào**. Chuỗi tiếng Việt chỉ được tồn tại trong `messages/vi.json`.
**Vì sao**: Đây là lý do i18n phải làm ở giai đoạn 2 chứ không phải giai đoạn 5. Rút chuỗi khi có 6 trang thì mất một buổi; để tới khi có 40 trang thì mất một tuần và chắc chắn sót.

#### ✅ Bước 2.2 (2026-09-23)

**Quyết định phạm vi trước khi làm, khác literal "Xong khi" gốc**: chỉ rút **UI chrome** (nút, nhãn, tiêu đề cố định, breadcrumb, placeholder form, aria-label) vào `messages/*.json`. Dữ liệu (`lib/mock/products.ts`, nội dung bài viết, mock đơn hàng/địa chỉ/wishlist/voucher, testimonials, tên danh mục) **giữ nguyên tiếng Việt** — đây là dữ liệu thật sẽ đến từ API đa ngôn ngữ ở Giai đoạn 3 (`backend/services/catalog`, `backend/services/content`...), không phải chuỗi giao diện, đúng như `messages/README.md` đã ghi từ trước ("This is for interface strings only"). Hệ quả: tiêu chí `grep` gốc (0 kết quả tuyệt đối) **không** đạt được và không nên đạt được — verify thực tế là "0 chuỗi UI chrome còn hardcode", không phải "0 ký tự tiếng Việt trong toàn bộ code".

**Cấu trúc**: namespace theo tên component/trang (`useTranslations("ComponentName")`/`getTranslations("ComponentName")`), khớp quy ước next-intl. Namespace dùng chung cho chuỗi lặp lại ở 2+ nơi: `Badges` (nhãn "An toàn cho bé"/"Hàng Việt Nam CLC"/"Còn hàng" — xuất hiện ở `ProductCard`, trang sản phẩm, `CartView`), `Brand` (tên + tagline, dùng ở `Logo`).

**Bug thật bắt được khi soi kỹ boundary server/client** — không phải giả định: `ProductCard.tsx` ban đầu được sửa thành `async function` + `getTranslations` (cách làm cho Server Component), nhưng nó CHỈ được render từ 2 nơi (`FeaturedProducts`, `CatalogBrowser`) và cả hai đều là Client Component (`"use client"`). Trong Next.js App Router, một component được import trực tiếp (không phải qua `children`/props) từ một file `"use client"` **luôn thực thi ở client**, bất kể bản thân file đó có đánh dấu `"use client"` hay không — nó đã luôn chạy ở client từ trước, chỉ là trước đây vô hại vì không có gì phân biệt server/client. `getTranslations` (server-only, async) sẽ hỏng khi chạy ở client. Sửa bằng cách đánh dấu `ProductCard` `"use client"` thật + đổi sang `useTranslations` (hook, hoạt động đúng bất kể phía nào miễn thực sự render ở client) — thay vì prop-drill chuỗi đã dịch qua 3 tầng, đơn giản hơn và đúng với việc component này vốn dĩ luôn là client.

**Vài chuỗi ban đầu viết sai — trộn dữ liệu vào chuỗi chrome** (bắt được khi soi lại, không phải do người dùng báo): `ProductPage.skuLabel` ban đầu là `"Mã SP: VNM-ORG-01"` (bake cứng SKU thật vào message), `AccountPage.memberSince` ban đầu là `"Thành viên từ 03/2024"` (bake cứng ngày thật). Sửa lại thành chỉ phần nhãn (`"Mã SP:"`, `"Thành viên từ"`), giá trị thật (`VNM-ORG-01`, `03/2024`) giữ là literal trong JSX — đúng nguyên tắc "chrome và data tách riêng" đã áp dụng nhất quán ở chỗ khác.

**Mỗi `page.tsx` có `metadata` tĩnh đổi thành `generateMetadata()` async** dùng `getTranslations` — tiêu đề tab trình duyệt cũng là chuỗi hiển thị, phải qua i18n như mọi chuỗi khác.

**Verify**: `tsc`/`lint`/`build` sạch (build giờ cả 6 route đều `ƒ Dynamic`, kể cả `/cart` — nhất quán hơn bước 2.1: trước đó chỉ `/cart` static do tình cờ, giờ mọi route đều phụ thuộc locale nên đều dynamic, khớp đúng kiến trúc "SSR + Cache-Control" đã chọn, không còn bí ẩn cần điều tra). Vì tất cả route giờ dynamic (không còn HTML tĩnh để `grep` trực tiếp như các bước trước), verify bằng cách chạy `pnpm build && pnpm start`, gọi `fetch()` từ một script Node thật (không phải trình duyệt) tới cả `/vi/...` và `/en/...` của cả 6 trang, xác nhận: chuỗi chrome đúng ngôn ngữ, dữ liệu (tên sản phẩm/bài viết/tên user) giữ nguyên tiếng Việt ở cả hai locale, không lẫn chuỗi giữa 2 bản. Một lần bắt nhầm "lỗi": `&` và `'` trong HTML thật là `&amp;`/`&#x27;` (React tự escape) — so sánh chuỗi kiểm tra bằng ký tự thô sẽ luôn ra `false` dù nội dung đúng; phải escape lại chuỗi kiểm tra cho khớp.

### Bước 2.3 — Format số/tiền theo locale

**Làm gì**: Bỏ hàm `vnd()` của prototype (đang hardcode `'vi-VN'`). Dùng formatter của `next-intl` trong component `Price`.
**Xong khi**: `/vi` hiện `629.000₫`, `/en` hiện `629,000 ₫` — cùng một giá trị số, khác cách format.
**Lưu ý**: Tiền tệ **vẫn là VND cho cả hai locale**. Ngôn ngữ khác tiền tệ — xem plan §3.

#### ✅ Bước 2.3 (2026-09-23)

**`components/ui/Price.tsx`**: `formatVnd()` (hàm thường) → `useFormatVnd()` (hook), dùng `useFormatter()`/`useLocale()` của `next-intl`. Không dùng `Intl.NumberFormat`'s `style: 'currency'` — thử qua thì vị trí ký hiệu tiền tệ theo kiểu currency thay đổi không kiểm soát được giữa các locale (đôi khi đứng trước, đôi khi có định dạng "VND 629.000" khác hẳn yêu cầu). Thay vào đó: `format.number(amount)` (chỉ format số, đúng dấu phân cách hàng nghìn theo locale — dấu chấm cho `vi`, dấu phẩy cho `en`) rồi tự nối thêm `₫` theo đúng quy ước khoảng trắng của bản gốc (`vi`: dính liền `"629.000₫"`; `en`: có khoảng trắng `"629,000 ₫"`).

`Price` đổi thành `"use client"` — same lý do như `ProductCard` ở bước 2.2: nó được render từ cả Server Component (`ProductMiniCard`, dùng trong trang bài viết/sản phẩm) lẫn Client Component (`ProductCard`, `AccountDashboard`), và hook `useFormatter`/`useLocale` chỉ gọi được từ phía client. Server render `Price` như một Client Component con thì vẫn ổn (chiều đó luôn được phép).

**Chỗ gọi `formatVnd()` trực tiếp** (không qua `<Price>`) ở `CartView.tsx` và `PurchaseBox.tsx` (đều đã `"use client"` từ trước): đổi `import { formatVnd }` → `import { useFormatVnd }`, gọi `const formatVnd = useFormatVnd();` ở đầu component — giữ nguyên mọi chỗ gọi `formatVnd(x)` phía dưới, không phải sửa từng dòng.

**Phát hiện một chỗ không nhất quán khi verify** — không phải giả định: vài số tiền viết tay trong `messages/en.json` từ bước 2.2 (banner TopBar, mô tả mã giảm giá, khoảng giá trong bộ lọc, mô tả ví MoMo) thiếu khoảng trắng trước `₫` — vì lúc dịch tay không nhớ đúng quy ước. Sửa lại cho khớp quy ước `en` có khoảng trắng, không đổi `messages/vi.json` (vốn đã nhất quán không khoảng trắng từ đầu).

**Verify**: `tsc`/`lint`/`build` sạch. Chạy `pnpm start` thật + `fetch()` từ Node script, `grep` toàn bộ số tiền xuất hiện trên `/vi/cart`, `/en/cart`, `/vi/catalog`, `/en/catalog` — xác nhận **mọi** số tiền trên cả 4 trang (kể cả trong `messages/*.json`, không chỉ qua `<Price>`) đều nhất quán đúng quy ước theo locale, không còn chỗ lệch.

### Bước 2.4 — Language switcher + `hreflang`

**Làm gì**: Nút đổi ngôn ngữ; khai báo `alternates` trong `generateMetadata`.
**Xong khi**: Đang ở trang chi tiết sản phẩm bên `/vi`, bấm đổi ngôn ngữ → sang **đúng sản phẩm đó** ở `/en`, không phải về trang chủ.
**Vì sao**: Đây là lỗi UX kinh điển của site đa ngôn ngữ. Nó đòi `backend/services/catalog` trả slug của mọi locale cho cùng một product id — cần xác nhận với backend từ bước này, đừng để tới lúc code mới phát hiện API không có dữ liệu đó.

#### ✅ Bước 2.4 (2026-09-23)

**Vì sao "confirm với backend" không áp dụng ngay bây giờ**: routing hiện tại **không** dùng `pathnames` map của next-intl (`defineRouting` gọi không kèm `pathnames`) — nghĩa là mọi route dùng đúng cùng một đường dẫn cho cả 2 locale (`/vi/product` ↔ `/en/product`, không phải slug khác nhau theo ngôn ngữ). Vì vậy `usePathname()` (đã tự bỏ tiền tố locale) chính là href đúng cho switcher ở **mọi** locale — không cần gọi API nào cả ở bước này. Ghi chú lại rõ trong code (`i18n/navigation.ts`, `LanguageSwitcher.tsx`): nếu sau này đổi sang slug riêng theo locale (ví dụ SEO-friendly URL từ `backend/services/catalog`), đây chính là chỗ cần sửa — thay `pathname` bằng slug thật của locale đích, và đó mới là lúc thật sự cần xác nhận với backend như ghi chú gốc.

**`components/layout/LanguageSwitcher.tsx`** (client, mới): 2 nút VI/EN, dùng `usePathname()` (từ `@/i18n/navigation`) lấy đường dẫn hiện tại (không tiền tố), render `<Link href={pathname} locale={targetLocale}>` cho mỗi locale — `next-intl`'s `Link` tự nhận diện prop `locale` khác locale hiện tại và điều hướng sang đúng path đó ở locale mới (đã đọc thẳng source đã compile `BaseLink.js`/`createSharedNavigationFns.js` để xác nhận cơ chế này trước khi dùng, không đoán). Gắn vào `Header.tsx`, cạnh icon tài khoản.

**`alternates.languages`**: thêm helper `getLocaleAlternates(pathname)` trong `i18n/navigation.ts` (dùng `getPathname` sẵn có), gọi trong `generateMetadata` của cả 6 trang (bao gồm thêm mới `generateMetadata` cho trang chủ — trước đó trang chủ chưa có, chỉ kế thừa `metadata` tĩnh từ layout).

**Verify**: `tsc`/`lint`/`build` sạch. Chạy `pnpm start` thật + `fetch()`: xác nhận thẻ `<link rel="alternate" hrefLang="vi/en">` xuất hiện đúng trên cả `/vi/product`, `/en/product`, `/vi` (trang chủ). Xác nhận đúng tiêu chí "Xong khi": ở `/vi/product`, nút EN trỏ tới `/en/product` (không phải `/`); test thêm ở `/en/cart` và `/vi/account` — cả hai đều giữ đúng trang khi đổi locale.

Hết Giai đoạn 2 (i18n). Tiếp theo: Giai đoạn 3 — nối API thật.

---

## Giai đoạn 3 — Nối API thật

### Bước 3.1 — Sinh API client từ contract

**Làm gì**: Generate type TS từ **GraphQL schema** của `gateway` vào `packages/api-client` bằng GraphQL Code Generator (typed documents — mỗi query viết trong code frontend có type riêng, và cũng chính là danh sách _trusted documents_ backend đăng ký ở bước B3.4). Server Component gọi bằng `fetch` thường; call phía client dùng TanStack Query như `frontend-plan.md` §1 đã chọn. **Không cần** client GraphQL chuyên dụng (Apollo Client, urql): cache chuẩn hoá (normalized cache) của chúng là thứ app này chưa cần, mà lại tăng đáng kể lượng JS gửi về trình duyệt. Riêng xác thực, upload, tải file vẫn là REST (`backend-plan.md` §3.1).
**Xong khi**: Import được type từ package đó và `tsc` sạch.
**Nếu `gateway` chưa xong**: viết tạm một `lib/api.ts` wrapper với type tự khai báo — nhưng **đặt đúng chỗ** để sau này thay bằng client generate mà không phải sửa component.

**Đã làm (2026-10-15)**: client sinh bằng **`@graphql-codegen/client-preset`** (`documentMode: 'string'`, `persistedDocuments` kiểu `replaceDocumentWithHash`): mỗi query viết trong `apps/storefront/lib/api/queries.ts` (3 document: `Home`, `Product`, `Catalog`; mỗi document đúng một operation) có type kết quả/biến suy ra từ schema (kiểm: ngôn ngữ không có, field ngoài selection đều không compile), và `pnpm generate` ghi **manifest** thẳng vào `backend/services/gateway/cmd/server/documents.json` — danh sách trusted documents của gateway, trước đó rỗng nên ngoài `dev` gateway từ chối mọi query. **Hash là hex trần** (preset mặc định thêm `sha256:` theo GraphQL-over-HTTP, còn gateway đọc định dạng Apollo): `codegen.ts` (thay `codegen.yml` vì cần truyền một hàm hash) hash bằng hàm riêng, nên chỉ có **một** dạng hash ở manifest, client và gateway. `request()` (`packages/api-client/src/request.ts`, ~50 dòng, không phụ thuộc Next) gửi **chỉ hash + biến, không bao giờ gửi text query**, kể cả ở dev; lỗi có kiểu `GatewayError{code, status, retryAfter}` với mã của gateway (`RATE_LIMITED`, `SERVICE_UNAVAILABLE`…) hoặc `UNREACHABLE`/`TIMEOUT`/`BAD_RESPONSE`; có lỗi GraphQL (kể cả có `data` một phần) thì throw — `product: null` là "không tìm thấy", không phải lỗi. `lib/api/gateway.ts` (`server-only`): `GATEWAY_URL`, `cache: 'no-store'` (không bao giờ đóng băng giá vào bản build), timeout 1,5 s (ước lượng, đo lại ở B11), và chuyển **IP của khách** (`cf-connecting-ip`, chỉ khi là địa chỉ IP hợp lệ) kèm `X-Edge-Secret` đọc một lần từ `STOREFRONT_EDGE_SECRET_FILE` — nhờ đó rate limit của gateway tách từng khách thay vì tính cả trang là IP của container storefront (B3.6). `instrumentation.ts` + `instrumentation-node.ts`: ở production, thiếu `GATEWAY_URL`, thiếu/không đọc được/ngắn hơn 32 byte file bí mật → **storefront không khởi động** (kiểm bằng `next start` thật; `next build` vẫn chạy không cần các biến này). Hook pre-commit nay chạy `check:generated` khi `queries.ts`/`codegen.ts` được stage: sửa query mà quên `pnpm generate` → commit bị chặn (đã thử); `check:generated` cũng bắt file sinh ra mà chưa được thêm vào git. **Phía gateway**: `TestEveryRegisteredDocumentRuns` chạy **từng** document của manifest thật qua `serve` ở chế độ production với catalog giả — test đỏ trước khi stub có RPC danh mục (đúng ý nghĩa: query hợp lệ về schema nhưng lỗi lúc chạy), xanh sau đó. **Kiểm chứng**: `pnpm test` 12/12, `tsc`, `pnpm lint`, `pnpm build`, `go test -race`, lint Go 0 issue, Gazelle sạch, `bazel test //backend/...` 25/25; đột biến của `request()` (bỏ kiểm lỗi, bỏ `Retry-After`, sai hash, sai mã, mất header, mất `...init`) đều làm test fail. **Subagent phản biện** (không có CRITICAL): **HIGH** — storefront chuyển nguyên `cf-connecting-ip` kèm bí mật, nên nếu storefront truy cập được trực tiếp (không qua Envoy) thì khách tự chọn bucket rate limit bằng cách đổi header. Đã giảm: chỉ chuyển giá trị là IP hợp lệ; phần còn lại thuộc **B9.3: Envoy phải ghi đè `CF-Connecting-IP` trên mọi route tới storefront và storefront không mở port ngoài Envoy** — đã ghi thành yêu cầu bắt buộc ở `backend-plan.md` §6.4 và B9.3 (hôm nay chưa có gì thực thi điều này; chỉ là dev). **MEDIUM** (đã sửa) — file bí mật rỗng/ngắn làm mất rate limit theo khách mà không báo lỗi → kiểm lúc khởi động; timeout khi đang đọc body bị phân loại là `BAD_RESPONSE` → đọc body trong cùng `try`, thêm mã `TIMEOUT`. **Giới hạn / chưa làm**: version `client-preset` 6.2.3 mới 6 ngày (plan muốn ≥ 2 tuần) nhưng đã nằm sẵn trong cây cài đặt như dependency của `@graphql-codegen/cli`; ghim trực tiếp không thêm gói nào mới. `gateway.ts` chưa có test riêng (cần Next để chạy; sẽ được chạy thật ở 3.2 khi trang gọi nó) — logic chuyển header kiểm bằng đọc code + `tsc`. File bí mật chỉ kiểm lúc khởi động: xoay giá trị cần khởi động lại storefront (như gateway). Xác nhận qua stack thật (cần `vault.sh unseal` + `setup`, rebuild image gateway để nhúng manifest mới) **chưa làm**. Việc cho 3.2: `headers()` khiến mọi trang gọi `gateway()` thành dynamic — hợp với "SSR + `Cache-Control` tường minh, không ISR", nhưng phải kiểm Next 16 phát `Cache-Control` gì cho route dynamic trước khi đặt `s-maxage=60` cho CDN; schema chưa có `brand`, `oldPrice`, `rating`, `soldCount`, nhóm tuổi, cờ hữu cơ/BPA và ảnh mà UI mock đang dùng — 3.2 phải chọn giữa thêm vào schema (catalog + gateway) hoặc ẩn trên UI. Chưa thêm TanStack Query (đến 3.4, khi có lời gọi từ client).

### ✅ Bước 3.2 — Thay mock bằng fetch trong Server Component

**Làm gì**: `page.tsx` gọi API trực tiếp (Server Component được phép `await fetch`), truyền data xuống component qua props. Xoá dần `lib/mock/`.
**Xong khi**: Tắt file mock mà trang vẫn chạy bằng dữ liệu thật.
**Vì sao**: Gọi API ở Server Component thay vì Client Component giúp tránh thêm một round-trip từ browser, không lộ endpoint nội bộ, và dữ liệu có sẵn trong HTML (tốt cho SEO).

**Đã làm (2026-10-16)** cho trang chủ, danh mục, chi tiết sản phẩm (bài viết, tài khoản vẫn mock — chờ B8/B4; `lib/mock/products.ts` đã xoá). **Backend**: catalog + gateway trả thêm `brand`, `ageMinMonths`/`ageMaxMonths` (null = không giới hạn, không lộ giá trị 32767), `isVietnamese`/`isOrganic`/`isBpaFree` — cột đã có sẵn, không migration, chỉ thêm field. **Storefront**: `lib/api/catalog.ts` (`server-only`, bọc `cache()` để `generateMetadata` và trang dùng chung một lời gọi; `BAD_USER_INPUT` → 404), một fragment `ProductCard` cho mọi danh sách; `/product` tĩnh thành `/product/[slug]`: slug khác slug hiện tại (link cũ, hoặc slug ngôn ngữ kia) → `permanentRedirect` (Next phát **308**, không phải 301), `hreflang` theo `slugs` thật; danh mục lọc bằng `?category=<slug>`, phân trang bằng `?after=<cursor>` (link "Trang sau", trang sau `noindex`); `searchParams` chỉ nhận `[\w=-]{1,200}`, còn lại 404 trước khi tới gateway. Giỏ hàng: key `nhabe_cart_v2`, dòng theo **SKU id** (v1 chứa id mock), bỏ `DEFAULT_ITEMS`; thẻ chỉ có nút thêm khi sản phẩm có đúng một SKU đang bán. `next.config.ts` thêm `turbopack.root` (gốc repo) và `transpilePackages: ['@nhabe/api-client']` — 3.1 chỉ kiểm bằng `tsc`, đây là lần đầu bundler thật import package nên mới lộ: không có hai dòng này `next build` báo không resolve được. **Ẩn có chủ đích** cho tới khi có dữ liệu thật: rating, đã bán, giá cũ/% giảm, lọc tuổi/giá/chứng nhận, sắp "bán chạy" (B2.10), tab thành phần/hướng dẫn/đánh giá (đánh giá giả trên mọi sản phẩm là lừa người mua). **Giới hạn**: API chưa có giá theo SKU nên trang chi tiết hiện giá thấp nhất ("Từ …" khi nhiều SKU) và giỏ lưu giá đó — giá thật do server kiểm lại ở B5/checkout; cần `Sku.price` qua `GetPrices` để hiện đúng giá từng biến thể. **Phát hiện khi kiểm thật (2026-10-16)**: `/en/product/<slug vi>` trả 404 (catalog chỉ nhận slug locale được hỏi + en), nên đổi ngôn ngữ ở trang sản phẩm bị 404 → sửa ở catalog (`ResolveProductSlug` nhận slug mọi ngôn ngữ, xem B2.4); Hero trang chủ có ba số mock từ prototype ("120.000+ mẹ tin dùng", "4.9/5", "100% chính hãng") → **đã gỡ**: hiện cam kết bằng chữ (đổi trả 30 ngày, tư vấn điều dưỡng nhi, hàng chính hãng có tem), và **chỉ khi có đánh giá thật** ô thứ hai mới hiện `{trung bình}/5 từ {n} đánh giá` — số lấy từ `ratingSummary` của gateway (RPC `GetRatingSummary` của catalog cộng `product_stats` của sản phẩm ACTIVE, `null` khi chưa có lượt đánh giá nào). Lời gọi này lỗi thì Hero hiện chữ, trang không hỏng. Số khách hàng không có nguồn nào cho tới khi có đơn hàng (B6) nên không quay lại. `product_stats` do job B2.10 làm mới, nên số này trễ bằng job đó; mỗi lần render trang chủ thêm 1 lời gọi gateway (chạy song song) — khi tải thật, cần cache-aside (B2.6). **Lỗi cùng loại đã sửa**: `catch` ghi log nuốt luôn lỗi điều khiển của Next (dynamic rendering, `notFound`) → dùng `unstable_rethrow` ở `getRatingSummary` và `RelatedProducts`. Đổi ngôn ngữ ở `/catalog?category=…` mất query Đổi ngôn ngữ ở `/catalog?category=…` mất query (slug danh mục khác nhau theo ngôn ngữ, `LanguageSwitcher` chỉ dùng pathname). Slug phi-ASCII chưa được kiểm (seed toàn ASCII): so sánh `slug !== product.slug` có thể lặp redirect nếu `params.slug` đến ở dạng mã hoá khác. Manifest vẫn sinh lại từ đầu mỗi lần (chưa "chỉ thêm", việc B9). Mỗi lần render: trang chủ 1 lời gọi gateway, danh mục 2 (tuần tự: slug→id), chi tiết 2. **Kiểm chứng**: `go test -race`, `bazel test`, lint Go, `buf breaking`, `pnpm test`, `tsc`, lint, `pnpm build`; `TestEveryRegisteredDocumentRuns` chạy cả 4 document. **Chưa kiểm** qua HTTP thật (script `check.sh` ở scratchpad cần người chạy).

### ✅ Bước 3.3 — Loading & error state

**Làm gì**: `loading.tsx`, `error.tsx`, `not-found.tsx` cho mỗi route; skeleton có **đúng kích thước** phần nội dung sẽ thay thế.
**Xong khi (đã sửa 2026-10-16, xem "Đã làm")**: (a) DevTools → Network → throttle "Slow 3G" → bấm thẻ/danh mục thấy phản hồi ngay trên link, khối "liên quan" có skeleton đúng kích thước, không thấy trang trắng; (b) tắt backend → thấy thông báo lỗi tử tế, không phải trang trắng hay stack trace.
**Vì sao**: Skeleton sai kích thước còn tệ hơn không có skeleton — nội dung thật nhảy vào làm layout giật (hỏng CLS).

**Đã làm (2026-10-16)** — **không đặt `loading.tsx` ở route dữ liệu, có chủ đích**: khi trang stream, HTTP status luôn là 200 (`loading.md` → Status Codes), nên 404 thành soft-404, 308 thành redirect phía client và 500 thành 200 — mà ở 4.1 CDN sẽ cache `s-maxage=60`, tức cache cả trang lỗi cho mọi người. Thay vào đó: `PendingHint` (`useLinkStatus`) làm mờ link vừa bấm (thẻ sản phẩm, danh mục, "Trang sau"; `prefers-reduced-motion` tắt hiệu ứng) và `<Suspense>` + skeleton **chỉ** cho khối "sản phẩm liên quan" (product, 404 và 308 xảy ra trước ranh giới Suspense nên status vẫn đúng; lời gọi lỗi chỉ ghi log và bỏ khối). Thêm `[locale]/not-found.tsx` + catch-all `[...rest]` (URL lạ ra 404 có header/footer), `[locale]/error.tsx` (nút `retry()`, **không bao giờ hiện `error.message`**, chỉ mã tham chiếu `digest`), `global-error.tsx` (không có provider/CSS nên chữ tĩnh song ngữ), và `onRequestError` trong `instrumentation.ts`: một dòng JSON `digest/path/route/error/code/status`, **không** query string, header, IP (dữ liệu cá nhân). **Việc cho 4.1**: phản hồi 404/5xx không được nhận `s-maxage`. **Giới hạn**: `RATE_LIMITED` từ gateway cũng ra trang lỗi 500 (App Router không cho page đặt 429; 429 thật do Envoy, B9.3); chiều cao skeleton (340px/thẻ) là ước lượng, chưa đo bằng trình duyệt; prefetch của `<Link>` trên route dynamic không có `loading.js` chỉ tới layout (theo docs, chưa đo — theo dõi số lời gọi gateway khi cuộn trang danh mục); `onRequestError` chưa có test; đường lỗi 500 chưa kiểm qua HTTP thật (script `check33.sh` ở scratchpad cần người chạy). Subagent phản biện: không CRITICAL/HIGH; **MEDIUM đã sửa**: lớp phủ pending che không đều (thẻ có phần tử `relative` vẽ đè) → đổi sang marker `data-pending` + `has-[[data-pending]]:animate-pulse` trên chính phần tử cần mờ; `onRequestError` có thể ném lỗi khi `err` là null, và `path` không giới hạn độ dài → đã chặn và cắt 200 ký tự.

**Cập nhật (2026-10-20, B2.10b)**: API danh sách đã hỗ trợ lọc khoảng giá, độ tuổi, đối tượng, sắp theo giá giảm / bán chạy và facet khoảng giá (`products(sort:, filter:)`, `priceFacets`; chi tiết ở `backend-steps.md` B2.10b) — storefront **chưa** dùng. Bước giao diện sau này phải làm các việc ở mục "Còn lại cho storefront" của B2.10b (noindex + canonical, mở rộng `param()`, sinh lại trusted documents, chuẩn hoá query string cho cache key CDN).

### Bước 3.4 — Giỏ hàng: guest cart → server cart

**Làm gì**: Giữ `localStorage` cho khách chưa đăng nhập; khi đăng nhập thì **merge** vào giỏ hàng server. Thao tác tăng/giảm/xoá cập nhật UI ngay (optimistic), đồng bộ ngầm.
**Xong khi**: Thêm sản phẩm khi chưa đăng nhập → đăng nhập → giỏ hàng vẫn còn đúng sản phẩm đó.

> **Cập nhật (2026-10-21, backend B4.5a)**: `apps/storefront/lib/api/queries.ts` đã có thêm các document cho trang tài khoản — `Profile` (`viewer { id phone children addresses notificationPreferences }`), `Provinces`, `Wards`, và 8 mutation (`AddChild`, `UpdateChild`, `RemoveChild`, `AddAddress`, `UpdateAddress`, `RemoveAddress`, `SetDefaultAddress`, `UpdateNotificationPreferences`); chưa có UI nào dùng. **Mutation phải gửi header `X-CSRF-Token`** = giá trị cookie `__Host-csrf` (không HttpOnly, đọc được từ `document.cookie`), nếu không gateway trả `403` + `FORBIDDEN` + `extensions.reason = "CSRF"` — gặp thì refresh một lần rồi thử lại. `request()` của `packages/api-client` chưa gửi header này: thêm khi làm mutation đầu tiên ở trình duyệt. Mã lỗi mới: `LIMIT_REACHED` (10 bé/20 địa chỉ), `UNAUTHENTICATED` (chưa đăng nhập; `reason: TOKEN_EXPIRED` thì refresh), `NOT_FOUND`. `birthMonth` là `YYYY-MM`; `phone` của `Viewer` đã che (`+84 9** *** 678`).

> **Cập nhật (2026-10-21, backend B4.5a)**: `apps/storefront/lib/api/queries.ts` đã có thêm các document cho trang tài khoản — `Profile` (`viewer { id phone children addresses notificationPreferences }`), `Provinces`, `Wards`, và 8 mutation (`AddChild`, `UpdateChild`, `RemoveChild`, `AddAddress`, `UpdateAddress`, `RemoveAddress`, `SetDefaultAddress`, `UpdateNotificationPreferences`); chưa có UI nào dùng. **Mutation phải gửi header `X-CSRF-Token`** = giá trị cookie `__Host-csrf` (không HttpOnly, đọc được từ `document.cookie`), nếu không gateway trả `403` + `FORBIDDEN` + `extensions.reason = "CSRF"` — gặp thì refresh một lần rồi thử lại. `request()` của `packages/api-client` chưa gửi header này: thêm khi làm mutation đầu tiên ở trình duyệt. Mã lỗi mới: `LIMIT_REACHED` (10 bé/20 địa chỉ), `UNAUTHENTICATED` (chưa đăng nhập; `reason: TOKEN_EXPIRED` thì refresh), `NOT_FOUND`. `birthMonth` là `YYYY-MM`; `phone` của `Viewer` đã che (`+84 9** *** 678`).

> **Cập nhật (2026-10-21, backend B4.5b)**: (1) `POST /api/v1/auth/otp/verify` nhận thêm `termsVersion` **bắt buộc** (thiếu/trống → `400 INVALID_REQUEST`): client gửi đúng phiên bản điều khoản nó vừa hiện cho người dùng (hiện `2026-09-01`, hằng số nằm ở frontend, hiện văn bản của đúng phiên bản đó cạnh nút xác nhận). Phiên bản khác bản hiện hành → `400 POLICY_OUTDATED`: tải lại để hiện bản mới rồi gửi lại **cùng mã OTP** (mã chưa bị tiêu). Bấm xác nhận = chấp nhận điều khoản; không có checkbox "đồng ý" tick sẵn nào cho `PERSONALIZATION`/`MARKETING`/`CHILD_DATA` (mặc định là chưa đồng ý). (2) `Viewer.consents` (trong document `Profile`) trả ba mục đích theo thứ tự `PERSONALIZATION`, `MARKETING`, `CHILD_DATA`, mỗi mục `granted`/`policyVersion`/`updatedAt` (null nếu chưa trả lời) — dựng giao diện consent từ đây. (3) Mutation `SetConsent(purpose, granted, policyVersion)` (document `SetConsent`): gửi `X-CSRF-Token` như mọi mutation khác; `policyVersion` là bản vừa hiện cho người dùng (`POLICY_OUTDATED` → tải lại văn bản). **Rút `CHILD_DATA` xoá toàn bộ hồ sơ bé** (`childrenDeleted` cho biết bao nhiêu): hiện hộp thoại xác nhận nói rõ điều đó trước khi gọi. Thêm/sửa bé khi chưa đồng ý `CHILD_DATA` → lỗi `CONSENT_REQUIRED`: dẫn người dùng tới màn consent thay vì báo lỗi chung. Chưa có UI nào dùng các document này.

> **Cập nhật (2026-10-21, backend B4.5c)**: **Xoá tài khoản** là hai mutation (document `RequestAccountDeletionOtp`, `DeleteAccount` trong `queries.ts`; cả hai cần `X-CSRF-Token` như mọi mutation). Luồng: (1) hộp thoại xác nhận nói rõ **không hoàn tác được**, và nếu có hồ sơ bé/địa chỉ thì sẽ mất; (2) `requestAccountDeletionOtp` gửi mã tới **số của chính người đang đăng nhập** (client không gửi số) → nhận `requestId`; nhập mã 6 số; (3) `deleteAccount(requestId, otp)`; (4) thành công → **gọi `POST /api/v1/auth/logout` với body `{}`** để xoá cả ba cookie (refresh token đã bị xoá phía server nên logout vẫn trả thành công) rồi đưa người dùng về trang chủ ở trạng thái khách — token truy cập cũ còn chạy tối đa 15 phút nhưng mọi lệnh sẽ trả `UNAUTHENTICATED`. Mã lỗi: `ROLE_HELD` (tài khoản quản trị: báo phải thu hồi vai trò trước, không có nút thử lại), `INVALID_OTP` (cho nhập lại; mỗi mã tối đa 5 lần), `OTP_EXPIRED` (xin mã mới), `RATE_LIMITED` (xin mã quá nhiều — hiện thời gian chờ nếu có), `UNAUTHENTICATED` + `reason: TOKEN_EXPIRED` (phiên đã kết thúc: refresh một lần, nếu bị từ chối thì đăng nhập lại rồi làm lại). Mã xoá tài khoản **không** dùng được để đăng nhập và ngược lại. **Xuất dữ liệu**: `GET /api/v1/me/export` trả một file JSON (`Content-Disposition: attachment; filename="nha-be-data-export.json"`) — làm bằng một thẻ `<a href="/api/v1/me/export" download>` hoặc `window.location` **cùng origin** (trình duyệt gửi cookie và `Sec-Fetch-Site: same-origin`; gọi bằng `fetch` từ origin khác hoặc mở thẳng URL gõ tay sẽ bị `403`), không cần CSRF token vì là GET không đổi gì. Lỗi: `401` (phiên hết/đã kết thúc → đăng nhập lại), `429` + `Retry-After` (tối đa 3 lần/giờ), `503` (thử lại sau). Chưa có UI nào dùng.

> **Cập nhật (2026-10-29, backend B5.1 PR1)**: `Sku` trong GraphQL có thêm `price` (giá thu ngay, VND) và `compareAtPrice` (giá gạch ngang; `null` nếu không có), cả hai nullable — `null` nghĩa là chưa đọc được giá, đừng hiện 0. **Guest cart phải lưu giá của đúng SKU đã chọn** (`unitPrice` = `sku.price`), không phải `Product.listingPrice` (giá thấp nhất của cả sản phẩm): `PurchaseBox.tsx:39` và `ProductCard.tsx:63` đang lưu `product.price`, và `cart` sẽ so giá này với giá thật khi thêm/gộp giỏ nên mọi SKU không rẻ nhất sẽ bị báo `PRICE_CHANGED` sai. Thêm `price compareAtPrice` vào document `Product` trong `queries.ts` (và đăng ký lại trusted documents). Giá trong HTML có thể cũ tới ~11 phút do CDN cache — chỉ để hiển thị.

**Cập nhật (2026-10-29, backend B5.1–B5.3)**: gateway đã có `Viewer.cart`, `addToCart`, `setCartItemQty`, `removeCartItem`, `mergeCart`, `Viewer.wishlist`, `addToWishlist`, `removeFromWishlist`. Frontend cần: (1) mutation giỏ trả `CartPayload { cart, userErrors }` — **`userErrors` không rỗng là kết quả bình thường, không phải lỗi**: dịch `code` (`PRICE_CHANGED` kèm `currentPrice`, `OUT_OF_STOCK` kèm `availableQty`, `SKU_UNAVAILABLE`, `LIMIT_REACHED`) sang câu thông báo qua `messages/*.json` và dùng `cart` trả về để cập nhật UI; `expectedUnitPrice` là `sku.price` của **SKU đã chọn**, không phải `product.price`; (2) merge: tạo `guestCartId` (UUID) một lần cho giỏ khách, gọi `mergeCart` sau khi đăng nhập, **chỉ xoá giỏ cục bộ khi mutation trả về** và hiển thị `notes`; gửi lại cùng id là an toàn (`alreadyMerged`); (3) mỗi mutation là một document riêng đã đăng ký (trusted documents), CSRF như các mutation khác; (4) `CartLine.product(locale)` cho tên/ảnh, tìm SKU trong `product.skus` theo `skuId`.

**Cập nhật (2026-12-09, API review)**: các ghi chú B4.5a/b/c và B5 ở trên mô tả hình dạng cũ. Nay **mọi mutation** trả `…Payload { …, userErrors }` (`backend-plan.md` §3.3): `addChild`/`updateChild` → `ChildPayload { child }`, `addAddress`/`updateAddress`/`setDefaultAddress` → `AddressPayload { address }`, `removeChild`/`removeAddress` → `{ removedChildId | removedAddressId }`, `updateNotificationPreferences` → `{ preferences }`, `setConsent`/`requestAccountDeletionOtp`/`deleteAccount` thêm `userErrors`, `addToWishlist`/`removeFromWishlist` → `WishlistPayload { productId inWishlist }`. `NOT_FOUND` (bé/địa chỉ đã bị xoá), `LIMIT_REACHED`, `CONSENT_REQUIRED`, `POLICY_OUTDATED`, `ROLE_HELD`, `INVALID_OTP`, `OTP_EXPIRED` giờ là `userErrors` (tab tài khoản đưa payload qua `refused()` trong `_components/shared.tsx` để dùng chung bảng thông báo); `BAD_USER_INPUT`, `RATE_LIMITED`, `UNAUTHENTICATED`, CSRF vẫn là `GatewayError`. Trusted documents đổi hash: **deploy gateway trước storefront**, tab mở từ trước deploy phải tải lại.

**Đã làm một phần (2026-10-29)**: chỉ phần **giá theo SKU**, vì phần còn lại cần đăng nhập mà storefront chưa có. `Product`/`ProductCard` lấy `skus.price`; giỏ khách lưu `unitPrice` = giá của **SKU đã chọn** (`PurchaseBox` hiện và lưu giá của biến thể đang chọn, bỏ nhãn "Từ"; thẻ sản phẩm dùng `Product.sku = {id, price}`); SKU `price = null` không được bán trên UI (không hiện 0). Trusted documents đã sinh lại; stub catalog của gateway có `GetPrices`. **Chưa làm** (chặn bởi 3.4b + UI đăng nhập + trang tài khoản thật): client gọi gateway từ trình duyệt (CSRF, Next rewrite `/api/*`, TanStack Query), `guestCartId` + `mergeCart` sau đăng nhập, đồng bộ giỏ/wishlist với server, thông báo `userErrors`/`notes` qua `messages/*.json`, và các document `Cart`, `AddToCart`, `SetCartItemQty`, `RemoveCartItem`, `MergeCart`, `AddToWishlist`, `RemoveFromWishlist` (chưa đăng ký: đăng ký khi có UI dùng, nếu không gateway ngoài `dev` sẽ từ chối và manifest chứa document chết). Kiểm: `tsc`, `pnpm lint`, `pnpm test`, `pnpm build`, `bazel test //backend/services/gateway/...` 7/7; chưa thử trên trình duyệt.

### Bước 3.4b — Đăng nhập: refresh token chỉ ở trình duyệt, một lần cho mọi tab

**Cần trước**: backend bước B4.3–B4.4. Lý do thiết kế: `docs/backend-plan.md` §6.1.
**Làm gì**:

- Gặp `401` (access token hết hạn) → gọi `POST /api/v1/auth/refresh` **bên trong `navigator.locks.request('auth-refresh', ...)`**: chỉ một tab refresh tại một thời điểm, các tab khác chờ khoá rồi dùng token mới (báo cho nhau qua `BroadcastChannel`), rồi thử lại request cũ đúng một lần.
- **Không bao giờ tự thử lại một lần refresh** (timeout, mất mạng, 5xx): nếu phản hồi bị mất sau khi server đã xoay token, lần thử lại dùng token cũ = bị coi là trộm → thu hồi cả họ → người dùng bị đăng xuất (đúng thiết kế, B4.3). Gặp lỗi tạm thời (`503`) thì giữ nguyên trạng và để lần thao tác sau refresh lại; chỉ `401` từ chính `/api/v1/auth/refresh` mới nghĩa là "đăng nhập lại". Body gửi đi là đúng `{}` với `Content-Type: application/json`; cookie refresh tự đi kèm.
- **SSR không refresh**: cookie refresh (`__Secure-refresh`, `Path=/api/v1/auth`, đổi từ `/api/v1/auth/refresh` ở B4.3 vì `logout` cũng cần nó) chỉ gửi tới `/api/v1/auth/*` (mà Envoy chuyển tới `gateway`), nên Server Component/`proxy.ts` không bao giờ thấy nó. Trang tài khoản/checkout gặp token hết hạn khi SSR → render phần khung, phần dữ liệu cá nhân tải ở client sau khi refresh.
- Mọi mutation gửi kèm header `X-CSRF-Token` = giá trị cookie `__Host-csrf` (không HttpOnly, đọc từ `document.cookie`; backend đặt khi đăng nhập và refresh). Nhận lỗi GraphQL `extensions.reason = "CSRF"` (HTTP 403) → refresh một lần (qua khoá ở trên, cấp lại cookie CSRF) rồi thử lại đúng một lần. Dev: storefront :3000 gọi gateway :8081 là khác origin nên cần Next rewrite proxy (`/api/*` → gateway) để cookie và `Sec-Fetch-Site: same-origin` đúng.
- Đăng xuất: `POST /api/v1/auth/logout` với body `{}`; thành công thì backend đã xoá cả hai cookie. `503` nghĩa là chưa thu hồi được — cookie còn nguyên, cho người dùng thử lại.

**Xong khi**: Mở 3 tab, chờ access token hết hạn, bấm thao tác ở cả 3 tab → Network chỉ có **một** request refresh, không tab nào bị đăng xuất. Tải lại trang tài khoản khi access token đã hết hạn → thấy khung rồi dữ liệu, không lỗi, không bị đẩy ra trang đăng nhập.
**Vì sao**: Backend coi mọi lần dùng lại refresh token cũ là bị đánh cắp (không có cửa sổ ân hạn). Không có khoá này thì mở nhiều tab là tự đăng xuất chính mình.

**Đã làm (2026-12-07, chưa thử trên trình duyệt)** — `next.config.ts` rewrite `/api/*` → origin của `GATEWAY_URL` (chỉ cho `next dev`; production Envoy đã chuyển `/api` trước). `lib/auth.ts`: `refresh(since)` trong `navigator.locks` `auth-refresh`, mốc `refreshedAt` chia qua `BroadcastChannel("nhabe-auth")` nên tab chờ khoá thấy tab khác đã xoay thì không gửi nữa; không bao giờ tự thử lại; chỉ `401` của chính `/refresh` = đăng xuất. `requestOtp`/`verifyOtp` (gửi `TERMS_VERSION`)/`signOut`, `hasSession()` = có cookie `__Host-csrf` (sống bằng refresh cookie; cookie access tự mất sau 15 phút nên `viewer` khi đó là `null`, không phải `TOKEN_EXPIRED`). `lib/gql.ts`: gửi `X-CSRF-Token`, gặp `UNAUTHENTICATED` hoặc reason `CSRF` thì refresh một lần rồi thử lại một lần (tách khỏi `auth.ts` vì `node --test` không nạp được `@nhabe/api-client`). `GatewayError` có thêm `reason`. `lib/session-store.ts` + `components/layout/AccountLink.tsx`: icon tài khoản ở header hỏi `Viewer` một lần mỗi tab (refresh nếu cookie access đã hết) → `/account` hoặc `/login`. Trang `/[locale]/login`: số điện thoại + Turnstile (`NEXT_PUBLIC_TURNSTILE_SITE_KEY`; ngoài production rơi về khoá test luôn-qua của Cloudflare) → OTP, lỗi dịch qua `messages/*.json`. Nút đăng xuất ở trang tài khoản gọi `logout` thật. Kiểm: `pnpm test` (10 test mới cho refresh/khoá/đăng xuất), `tsc`, `pnpm lint`, `pnpm build`. **Còn thiếu**: chưa chạy thử với gateway + user thật và kịch bản 3 tab; chưa có trang văn bản điều khoản phiên bản `2026-09-01` để link tới; trang tài khoản vẫn là mock (phần "khung rồi dữ liệu" của tiêu chí xong làm cùng trang tài khoản thật).

### Bước 3.5 — Tracking client: gửi hành vi người dùng cho hệ thống gợi ý

**Cần trước**: backend bước B8.5 (`POST /api/v1/events`) và B8.7 (consent). Contract event: `docs/backend-plan.md` §5.8.
**Làm gì**: Một module nhỏ `lib/tracking/` (Client Component, không thêm thư viện analytics bên ngoài):

- `anonymous_id` (UUID) **sinh bằng JavaScript** rồi lưu cookie first-party — **không** set qua `Set-Cookie` của trang HTML (làm mất cache CDN, `backend-plan.md` §9.1).
- Gom event vào hàng đợi trong bộ nhớ, gửi khi đủ 50 event hoặc sau 5 giây; khi rời trang (`visibilitychange` → `hidden`) gửi phần còn lại bằng `navigator.sendBeacon`.
- Gắn event vào các chỗ đã có: xem sản phẩm, sản phẩm hiện trong lưới (`IntersectionObserver`, kèm vị trí), click, tìm kiếm, thêm/xoá giỏ (`useCartStore`), bắt đầu checkout. **Không** gửi `order_confirmed` từ client — server tự gửi (B8.6).
- Banner consent: chưa đồng ý cá nhân hoá thì **không gửi gì**.
- Lỗi mạng hay endpoint lỗi → bỏ qua âm thầm; tracking **không bao giờ** được làm hỏng hay chậm thao tác của người dùng.

**Xong khi**:

- DevTools → Network: duyệt 5 trang → thấy vài request gom lô tới `/api/v1/events`, không phải một request mỗi event; đóng tab → request cuối là `ping`/beacon.
- Từ chối consent → không có request nào tới `/api/v1/events`.
- Chặn `/api/v1/events` (DevTools → Block request URL) → mọi trang và thêm giỏ hàng vẫn chạy bình thường, không có lỗi trong console làm hỏng UI.
- Response HTML của trang sản phẩm **không có** header `Set-Cookie`.

**Vì sao**: Mỗi event một request là nhân số request lên gấp nhiều lần; gom lô + `sendBeacon` là cách chuẩn để vừa ít request vừa không mất event cuối khi người dùng đóng tab.

---

## Giai đoạn 4 — Cache & performance

### Bước 4.1 — `Cache-Control` cho từng loại route

**Làm gì**: Set header đúng theo bảng ở plan §2.2.
**Xong khi**: `curl -I` từng loại URL thấy đúng `s-maxage`; riêng route giỏ hàng và tài khoản phải là `no-store`.

### ✅ Bước 4.2 — Font

**Làm gì**: Chuyển từ `<link>` Google Fonts sang `next/font`.
**Xong khi**: Network tab không còn request nào tới `fonts.googleapis.com`; chữ không nhảy font lúc load.

**Đã xong sẵn từ bước 0.3** — `next/font/google` được dùng ngay từ lúc dựng nền, không đi qua `<link>` như prototype, nên không có nợ kỹ thuật nào để trả ở giai đoạn này.

### Bước 4.3 — Ảnh

**Làm gì**: `next/image` với custom loader trỏ vào imgproxy. Mọi ảnh phải có `width`/`height` hoặc `aspect-ratio`.
**Xong khi**: Lighthouse không còn cảnh báo về ảnh; CLS < 0.1.

### Bước 4.4 — CDN trước ingress

**Làm gì**: Cấu hình CDN theo plan §2.2.
**Xong khi**: Gọi cùng một URL hai lần, lần thứ hai response header cho thấy cache hit (`age` > 0 hoặc `x-cache: HIT`).
**Vì sao**: Đây là thứ thực sự đỡ tải cho hệ thống. Nếu header không báo hit thì mọi tính toán về khả năng chịu tải đều vô nghĩa.

---

## Giai đoạn 5 — SEO

### Bước 5.1 — Metadata động

**Làm gì**: `generateMetadata` cho title/description/OG image theo từng trang **và từng locale**.
**Xong khi**: Xem view-source trang sản phẩm thấy đúng tên sản phẩm trong `<title>` và `og:title`.

### Bước 5.2 — Structured data

**Làm gì**: JSON-LD `Product` + `Offer` (giá, tình trạng còn hàng) + `BreadcrumbList`.
**Xong khi**: Google Rich Results Test không báo lỗi.

### Bước 5.3 — Sitemap & robots

**Làm gì**: `sitemap.ts` sinh URL cho cả hai locale, `robots.ts`, `canonical`, `hreflang`.
**Xong khi**: `/sitemap.xml` liệt kê đủ URL `/vi/...` và `/en/...`.

---

## Giai đoạn 6 — Chất lượng trước khi phát hành

### Bước 6.1 — Audit accessibility

**Làm gì**: Chạy axe DevTools. Xử lý cụ thể: kiểm tra contrast của `#A89086` và `#B4A196` trên nền kem; thêm `:focus-visible` cho toggle/checkbox tự chế; `aria-label` cho mọi nút chỉ có icon.
**Xong khi**: axe không còn lỗi mức critical/serious; **dùng được toàn bộ luồng mua hàng chỉ bằng bàn phím** (Tab/Enter/Space), luôn thấy rõ đang focus ở đâu.

### Bước 6.2 — E2E test

**Làm gì**: Playwright cho luồng: xem sản phẩm → thêm vào giỏ → đổi số lượng → xoá → checkout.
**Xong khi**: Test xanh, và chạy được trong CI.

### Bước 6.3 — Đo web-vitals thật

**Làm gì**: Gắn `web-vitals`, bắn số liệu về một endpoint.
**Xong khi**: Xem được LCP/CLS/INP từ người dùng thật, không chỉ điểm Lighthouse trên máy mình.

### Bước 6.4 — Chốt bảo vệ giá (phối hợp backend)

**Làm gì**: Backend xác thực lại giá khi add-to-cart và checkout; frontend hiện thông báo rõ ràng khi giá đổi.
**Xong khi**: Đổi giá trong DB giữa lúc đang xem trang → bấm đặt hàng → nhận được thông báo giá mới, **không** bị đặt theo giá cũ.
**Vì sao**: Đây là chốt an toàn quan trọng nhất của cả hệ thống — xem plan §2.3.

---

## Giai đoạn 7 — Đóng gói & deploy

### Bước 7.1 — Build standalone

**Làm gì**: `output: 'standalone'` trong `next.config.js`; image build bằng `rules_oci`.
**Xong khi**: Chạy container ở local, mở được trang.

### Bước 7.2 — Health check

**Làm gì**: `/api/health`; khai báo readiness + liveness probe trong k8s manifest.
**Xong khi**: `kubectl describe pod` thấy probe pass.

### Bước 7.3 — Cấu hình qua env, không hardcode

**Làm gì**: URL `gateway`, URL imgproxy... lấy từ env (ConfigMap/Secret).
**Xong khi**: `grep -rn "http://" app/ components/ lib/` không còn URL nội bộ nào bị hardcode.

### Bước 7.4 — Rolling update không downtime

**Xong khi**: Chạy `curl` liên tục trong lúc deploy phiên bản mới → không có một response 5xx nào.

---

## Bẫy thường gặp

| Bẫy                                       | Hậu quả                                 | Cách đúng                              |
| ----------------------------------------- | --------------------------------------- | -------------------------------------- |
| Đọc `localStorage` lúc render             | Hydration mismatch                      | Đọc trong `useEffect`                  |
| `'use client'` ở layout/page gốc          | Cả cây thành client, mất SEO và tốc độ  | Chỉ đặt ở component lá                 |
| Gọi API từ Client Component khi không cần | Thêm round-trip, chậm, lộ endpoint      | Gọi ở Server Component                 |
| Skeleton sai kích thước                   | Layout giật, CLS xấu                    | Skeleton đúng kích thước nội dung thật |
| Hardcode chuỗi tiếng Việt sau giai đoạn 2 | Nợ i18n tích tụ, chắc chắn sót khi dịch | Luôn qua file message                  |
| Hardcode URL backend                      | Không deploy được sang môi trường khác  | Env var                                |
| Ảnh thiếu `width`/`height`                | CLS xấu                                 | Luôn khai báo kích thước               |
| Cache giá lâu ở Redis                     | Vô hiệu hoá micro-caching ở CDN         | TTL vài giây cho giá/tồn kho           |
