# Backend Plan — `backend/services/*` (Go)

Tài liệu này ghi **các quyết định kiến trúc backend và lý do** cho Nhà Bé. Cách làm từng bước nằm ở [`backend-steps.md`](./backend-steps.md). Đọc cùng [`frontend-plan.md`](./frontend-plan.md) — các quyết định ở đó (cache 2 tầng, bảo vệ giá, slug theo locale, Bazel) ràng buộc trực tiếp backend.

Mục tiêu đặt ra có hai vế kéo ngược nhau: **chuẩn production cho hàng triệu user** và **tiết kiệm tài nguyên vì self-host**. Toàn bộ tài liệu này xoay quanh cách hoà giải hai vế đó, nên đọc §0 trước.

**Phạm vi dự án: thuần kỹ thuật, để học và thực hành.** Không có công ty, không có launch thật, không ai cần xin phép ai. Các mục pháp lý và kinh doanh xuất hiện trong tài liệu (§13, và bảng ở `database-design.md` §11) **chỉ ghi lại để hiểu vì sao thiết kế kỹ thuật có hình dạng như vậy** — ví dụ vì sao có cờ `promotion_restricted`, vì sao sổ địa chỉ 2 cấp, vì sao bảng xoá tài khoản tách `"xoá"` khỏi `"giữ nhưng ẩn danh hoá"`. Đây không phải việc đang chờ xử lý, không phải checklist cần đi làm thủ tục hay hỏi luật sư — chỉ là bối cảnh để hiểu quyết định kỹ thuật, giữ nguyên trong tài liệu vì nó giải thích _vì sao_.

---

## 0. "Triệu user" thực ra cần bao nhiêu máy?

**Nguyên tắc: thiết kế cho quy mô lớn, triển khai cho quy mô hôm nay.** Kiến trúc (ranh giới service, contract, event, idempotency) phải đúng từ đầu vì sửa sau rất đắt. Còn _số lượng máy_ thì bắt đầu nhỏ và chỉ tăng khi có số đo chứng minh cần.

Ước lượng thô để có con số cụ thể (giả định, cần thay bằng số đo thật sau khi launch):

| Đại lượng                        | Giả định                            | Kết quả                           |
| -------------------------------- | ----------------------------------- | --------------------------------- |
| Người dùng hoạt động/tháng (MAU) | 1.000.000                           |                                   |
| Hoạt động/ngày (DAU)             | ~15% MAU                            | 150.000                           |
| Lượt xem trang/ngày              | ~12 trang/người                     | 1,8 triệu                         |
| Trung bình                       | 1,8 triệu ÷ 86.400 giây             | **~21 trang/giây**                |
| Giờ cao điểm tối                 | ×5–10                               | **~100–200 trang/giây**           |
| Flash sale (vài phút)            | ×30–50                              | **~1.000 trang/giây**             |
| Request tới được backend         | CDN hấp thụ ~90% trang công khai ⚠️ | vài trăm req/s lúc cao điểm       |
| Đơn hàng/ngày                    | ~1% DAU                             | ~1.500 đơn — rất nhỏ với Postgres |

⚠️ **Con số "CDN hấp thụ ~90%" là giả định chưa kiểm chứng, và là giả định nguy hiểm nhất trong bảng.** Khoá cache là URL × locale trên hàng nghìn trang sản phẩm/danh mục, Cloudflare cache riêng theo từng datacenter, nên TTL ngắn chỉ giúp được các URL nóng — với danh mục đuôi dài, tỉ lệ thật có thể thấp hơn nhiều. Mỗi lần SSR tốn vài chục ms CPU, nên 100–200 lần trượt cache/giây đã có thể ăn gần hết 4 vCPU. Vì vậy: (1) **tăng thời gian cache HTML** — `s-maxage` dài hơn kèm `stale-while-revalidate` dài, vì độ tươi của giá đã được bảo vệ ở server lúc thêm giỏ và lúc checkout (§5.5), không dựa vào cache ngắn; (2) bật **Cloudflare Tiered Cache** (miễn phí — datacenter trượt hỏi datacenter lớn trước khi về máy chủ); (3) **đo thật** tỉ lệ trúng cache và CPU cho mỗi lần SSR ở B11 trước khi tin bất kỳ con số nào ở đây. **Rủi ro tài nguyên lớn nhất của cả plan là CPU, không phải RAM.**

Một service Go viết đúng xử lý được **hàng nghìn request/giây trên 1 vCPU**. Nghĩa là với 1 triệu MAU, lưu lượng _trung bình_ gần như không đáng kể; thứ thật sự khó là:

1. **Đột biến** (flash sale ×50 trong vài phút) → giải bằng hàng đợi, rate limit, scale ngang, không phải bằng máy to thường trực.
2. **Hot row** — 5.000 người cùng mua một mã sữa đang giảm giá → cùng tranh một dòng tồn kho trong Postgres. Đây là bài toán thiết kế dữ liệu, không phải bài toán phần cứng (§5.2).
3. **Độ tin cậy** — không bán quá tồn kho, không trừ tiền hai lần, không mất đơn khi một pod chết giữa chừng.

→ Trước mắt **một máy 4 vCPU / 16 GB RAM chạy toàn bộ bằng Docker Compose là đủ** (ngân sách ở §9.2). Chuyển lên Kubernetes nhiều máy là bước sau, chỉ khi số đo cho thấy một máy không còn đủ hoặc cần chịu được mất một máy (§9.5, §12). Đây là lý do "chuẩn FAANG" và "tiết kiệm" không mâu thuẫn: cái bigtech làm tốt không phải là dùng nhiều máy, mà là **cache đúng tầng, xử lý đột biến bằng hàng đợi, và thiết kế để không cần máy to**.

---

## 1. Quyết định công nghệ

| Hạng mục                                         | Chọn                                                                                                                                                                                                                                                                                                     | Không chọn (và vì sao)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| ------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Ngôn ngữ                                         | **Go** (bản stable hiện hành, pin trong `go.mod`)                                                                                                                                                                                                                                                        | —                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| HTTP                                             | **`net/http` chuẩn** (ServeMux có method + path pattern)                                                                                                                                                                                                                                                 | Gin/Echo/Fiber — không cần thêm framework; stdlib đủ, ít phụ thuộc, dễ đọc source khi học                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| RPC nội bộ                                       | **gRPC qua `connect-go`**, contract bằng Protobuf                                                                                                                                                                                                                                                        | `grpc-go` thuần: nặng hơn, không chạy trên `net/http` chuẩn. Connect tương thích dây (wire-compatible) với gRPC nên không bị khoá                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| API public (cho frontend + app mobile sau này)   | **GraphQL**, schema viết trước (schema-first), phục vụ tại `gateway` (§3.4)                                                                                                                                                                                                                              | REST + OpenAPI: đơn giản hơn khi chỉ có một client web, nhưng khi có thêm app mobile cần dữ liệu khác web thì mỗi màn hình mobile lại cần endpoint riêng hoặc phải gọi nhiều lần. GraphQL để mỗi client tự chọn đúng field mình cần từ **một** schema. Cái giá phải trả được liệt kê ở §3.4. gRPC-Web cho frontend: trình duyệt/mobile khó debug, ít công cụ                                                                                                                                                                                                                                                                                                                                                                                                |
| API gateway                                      | **Mô hình hai tầng**: tầng biên dùng **sản phẩm có sẵn** (Cloudflare + Envoy — TLS, chống DDoS, định tuyến, chia tải, rate limit thô theo IP); tầng API **tự viết** là `backend/services/gateway` bằng Go + `gqlgen` (GraphQL, ghép gRPC, DataLoader, kiểm JWT, rate limit theo user/operation, circuit breaker) | **Kong/APISIX/Tyk/KrakenD**: mạnh ở chuyển tiếp REST và plugin, nhưng không resolve GraphQL bằng cách ghép nhiều service gRPC — vẫn phải có server GraphQL tự viết đằng sau, thành thêm một chặng mạng và một thành phần tốn RAM. **Apollo Router/Cosmo Router**: cho GraphQL Federation, đòi mỗi service tự có schema GraphQL — ngược với thiết kế gRPC nội bộ (§12). **Envoy** làm gateway nghiệp vụ: proxy lớp 7 rất mạnh (và được dùng ở tầng biên, xem dòng dưới) nhưng không làm GraphQL. Đây cũng là cách hệ thống thật thường làm: tầng proxy chung dùng hàng có sẵn, tầng hiểu nghiệp vụ luôn tự viết (GitHub, Shopify tự viết GraphQL API)                                                                                                        |
| Codegen GraphQL                                  | **`gqlgen`** (server Go, sinh code từ schema) + **GraphQL Code Generator** (type TS cho `packages/api-client`)                                                                                                                                                                                           | Viết tay type hai phía — lệch contract là chuyện sớm muộn. `graphql-go` (dựng schema bằng code Go): không có schema file làm nguồn sự thật                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| Quản lý proto                                    | **`buf`** (lint + phát hiện breaking change)                                                                                                                                                                                                                                                             | `protoc` + script tay                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| Database                                         | **PostgreSQL**, 1 cụm, **mỗi service 1 database riêng**                                                                                                                                                                                                                                                  | Mỗi service 1 cụm Postgres riêng: tốn gấp 8 lần tài nguyên ở giai đoạn chưa cần (§4.1)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| Truy cập DB                                      | **`pgx` v5 + `sqlc`** (viết SQL, sinh code Go type-safe)                                                                                                                                                                                                                                                 | ORM (GORM): che mất câu SQL thật — thứ quan trọng nhất cần hiểu khi tối ưu                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| Migration                                        | **`goose`**, chạy bằng binary riêng một lần trước khi deploy (container chạy-rồi-thoát; sau này là k8s Job). **Sinh file migration** (kiểu `makemigrations` của Django) bằng **`stripe/pg-schema-diff`**: so `backend/services/<svc>/schema/*.sql` (trạng thái mong muốn, viết tay — cũng là nguồn cho `sqlc`) với trạng thái mà các migration hiện có tạo ra; output tự đặt `lock_timeout`, dùng `CONCURRENTLY`, ghi chú hazard (`infra/scripts/schema.sh`) | Tự chạy migration lúc service khởi động: nhiều replica cùng chạy migration một lúc. **Atlas**: CLI mã nguồn mở ngừng phát hành dạng Go module từ 2024 (commit cuối `cmd/atlas` 11/2024, có `replace` nên không `go run` được) — bản đang phát triển chỉ có binary theo điều khoản riêng. **`AutoMigrate` của ORM**: không sinh file để review, không bao giờ xoá gì                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| Cache                                            | **Redis** (mặc định) hoặc **Dragonfly**, đổi qua lại bằng cấu hình, không sửa code (§4.4)                                                                                                                                                                                                                | Khoá cứng vào một sản phẩm: cả hai cùng nói giao thức Redis nên chỉ cần code theo phần lệnh chung là đổi được. Redis làm mặc định vì là bản gốc, tương thích tuyệt đối, tài liệu và cộng đồng lớn nhất. License: Redis có lựa chọn AGPLv3 (chạy nguyên bản không sửa để tự dùng thì không phát sinh nghĩa vụ gì); Dragonfly dùng BSL 1.1 — tự host cho mình dùng thì được, nhưng không phải license mã nguồn mở                                                                                                                                                                                                                                                                                                                                             |
| Message broker (event nghiệp vụ nội bộ)          | **NATS JetStream**                                                                                                                                                                                                                                                                                       | Kafka cho việc này: nặng hơn nhiều cho khối lượng nhỏ (vài nghìn đơn/ngày); NATS là một binary Go ~vài chục MB, đủ cho saga/outbox. (Kafka vẫn được dùng — nhưng cho luồng hành vi người dùng, dòng dưới)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| Luồng hành vi người dùng cho AI bên ngoài (§5.8) | **Apache Kafka** (chế độ KRaft, không ZooKeeper), client Go **`franz-go`**                                                                                                                                                                                                                               | Dùng lại NATS: bên AI phải tích hợp với NATS, và NATS không phải thứ đội data quen đọc/replay. `confluent-kafka-go`: phụ thuộc thư viện C (cgo) → khó build binary static cho image distroless và cho Bazel; `franz-go` là Go thuần. Redpanda (tương thích giao thức Kafka, không JVM, nhẹ hơn): lựa chọn tiết kiệm RAM nếu cần sau này — §12                                                                                                                                                                                                                                                                                                                                                                                                               |
| Tìm kiếm                                         | **Postgres full-text + `unaccent` + `pg_trgm`**                                                                                                                                                                                                                                                          | Elasticsearch/OpenSearch: JVM, ngốn RAM. Nâng cấp lên Meilisearch khi search thành điểm nghẽn (§12)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| Chạy container (trước mắt)                       | **Docker Compose trên một máy** (§9.1)                                                                                                                                                                                                                                                                   | Kubernetes ngay từ đầu: đúng hướng lâu dài nhưng thêm nhiều thứ phải học/vận hành trước khi có nhu cầu thật — để sau (§9.5)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| Kubernetes (giai đoạn sau, bàn sau)              | **Kubernetes chuẩn (upstream)** — dự kiến dựng bằng `kubeadm`; công cụ dựng cụ thể chốt ở B12                                                                                                                                                                                                            | **k3s**: nhẹ hơn và dễ dựng hơn, nhưng là bản phân phối rút gọn (gộp thành một binary, có thể dùng SQLite thay etcd, kèm sẵn Traefik/ServiceLB/Flannel) — khác với cách các công ty vận hành k8s thật. Chọn bản chuẩn để kiến thức dùng được y nguyên ở môi trường production thật. Cái giá: control plane tốn RAM hơn (§9.5) và phải tự chọn/lắp thêm thành phần (CNI, storage, Gateway)                                                                                                                                                                                                                                                                                                                                                                   |
| Postgres trên k8s (giai đoạn sau)                | **CloudNativePG** (operator)                                                                                                                                                                                                                                                                             | Tự viết StatefulSet: failover, backup, PITR đều phải tự làm                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| Proxy biên / load balancer vào hệ thống          | **Envoy** — ngay từ giai đoạn Docker, cấu hình bằng file YAML (§6.4, §9.1); giai đoạn k8s dùng **Envoy Gateway** (chuẩn Gateway API) — cùng Envoy bên dưới, kiến thức dùng tiếp được                                                                                                                     | **HAProxy**: nhẹ nhất, mặc định an toàn cho biên, đủ tính năng ở bản miễn phí — lựa chọn rất mạnh; không chọn vì muốn **một công cụ xuyên suốt Docker → k8s** và metrics/tracing chi tiết nhất ngay tại cổng vào. Cái giá phải trả: cấu hình dài hơn và **mặc định không được cứng hoá cho Internet — phải tự làm đủ danh sách ở §6.4**. **nginx** (bản miễn phí): nhớ DNS của upstream lúc khởi động (trả 502 khi container đổi IP nếu không cấu hình `resolver`), chỉ kiểm tra sức khoẻ kiểu bị động. **Traefik**: tự cấu hình theo label Docker rất tiện, nhưng hiếm gặp ở tầng biên của hệ thống lớn và phải đổi công cụ khi muốn dùng Envoy ở k8s. ingress-nginx (bộ điều khiển Ingress cho k8s — khác với bản thân nginx): đã thông báo ngừng bảo trì |
| CDN/bảo vệ biên                                  | **Cloudflare** (gói free) + Cloudflare Tunnel                                                                                                                                                                                                                                                            | Mở port thẳng từ máy nhà/datacenter ra Internet                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| Observability                                    | **OpenTelemetry SDK** đẩy OTLP thẳng vào **VictoriaMetrics** + **VictoriaLogs**, xem bằng **Grafana**; trace vào **Grafana Tempo** (chỉ bật từ B10, §8)                                                                                                                                                  | Prometheus + Loki + Elasticsearch: cùng chức năng nhưng tốn RAM hơn nhiều lần. Chưa cần OTel Collector ở giữa — cả hai đều nhận OTLP trực tiếp                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| Deploy                                           | Bây giờ: **CI build + ký image → máy chủ tự kéo về (pull-based), kiểm chữ ký rồi chạy script deploy Compose** (§9.4). Giai đoạn k8s: **GitOps với Flux** + **Kustomize** (cũng là pull-based)                                                                                                            | Sửa tay container trên máy chủ; CI đẩy thẳng vào máy (máy không mở port nào nên CI không vào được, và mở đường vào là thêm bề mặt tấn công); Argo CD (có UI đẹp nhưng nặng hơn Flux)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| Secret                                           | **HashiCorp Vault** từ đầu (quyết định 2026-09-30, dev cũng chạy giống production: raft + unseal Shamir). Service **không gọi Vault**: **Vault Agent** chạy cạnh service ghi secret ra file, service đọc qua biến `<SVC>_<KEY>_FILE`. Credential Postgres **động** (user tạm, hết hạn sau 1 giờ). **SOPS + age** chỉ còn cho số ít secret phải có trước khi Vault chạy (§9.6) | SOPS + age làm nơi chứa chính: chỉ có secret tĩnh, không tự hết hạn, không audit ai đọc. Vault cần unseal sau mỗi lần khởi động lại và phải backup — chấp nhận để học đúng cách vận hành secret của hệ thống thật (§9.6) |
| Cấu hình động / feature flag                     | **Unleash** (self-hosted, server AGPL-3.0 — chạy nguyên bản, dùng nội bộ), gói `backend/libs/go-common/flags` bọc SDK chính thức (§9.6)                                                                                                                                                                                                              | Tự viết bảng `feature_flags` + cache TTL: nhìn đơn giản nhưng là tự build lại đồng bộ nhiều instance/fallback khi chết — rủi ro hơn cái tiết kiệm được (§9.6)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| Image                                            | **`rules_oci`** + base **distroless static**                                                                                                                                                                                                                                                             | Dockerfile per service (đã loại ở `backend/services/README.md`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |

**Về Bazel**: vẫn giữ quyết định ở `frontend-plan.md` §8. Điểm quan trọng khi học: vì dùng **một `go.mod` chuẩn trong `backend/` + BUILD file do Gazelle sinh**, lệnh `go build ./...` và `go test ./...` **vẫn chạy bình thường song song với Bazel**. Có thể học Go bằng toolchain chuẩn trước, Bazel chỉ là lớp bọc thêm cho CI/image — không bị khoá vào nó.

---

## 2. Phân rã service & ranh giới dữ liệu

Giữ đúng 8 service đã chốt ở `backend/services/README.md`, **nhưng không làm cùng lúc** — xem thứ tự ở §11.

| Service        | Sở hữu dữ liệu (chỉ nó được ghi)                                                                                                                                                             | Phát event (NATS)                                                                                                        | Nghe event                                                                                                            |
| -------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------- |
| `gateway`      | Không có DB. Chỉ rate-limit counter trong cache                                                                                                                                              | —                                                                                                                        | —                                                                                                                     |
| `catalog`      | Sản phẩm, trục biến thể + SKU, combo, bản dịch + slug theo locale, danh mục, giá + lịch giá, cờ `promotion_restricted` (§13), **kho, tồn kho theo lô/hạn dùng, phiếu giữ kho**, **đánh giá** | `catalog.price_changed`, `catalog.stock_low`                                                                             | `user.deleted` (ẩn danh hoá đánh giá). Giữ/nhả/chốt/nhập lại kho qua gRPC do `order` gọi (§5.1, §5.9)                 |
| `user`         | Tài khoản, xác thực, refresh token, vai trò quản trị + passkey, hồ sơ bé, sổ địa chỉ + danh mục địa giới, consent, tuỳ chọn nhận thông báo                                                   | `user.registered`, `user.logged_in` (kèm `anonymous_id` — nguồn của event `identify`), `user.deleted`, `consent.changed` | —                                                                                                                     |
| `cart`         | Giỏ hàng server-side (khi đã đăng nhập), **danh sách yêu thích**                                                                                                                             | —                                                                                                                        | `order.confirmed` (xoá giỏ — **không** xoá lúc `order.created`, vì thanh toán online có thể thất bại; **chưa xây (2026-11)**: `cart` chưa có consumer này và `OrderConfirmed` chưa mang `user_id` — làm cùng frontend 3.4), `user.deleted` |
| `order`        | Đơn hàng, vòng đời đơn (§5.9), điều phối checkout (saga), vận chuyển, voucher + quà tặng + **suất flash sale**, **điểm thưởng/hạng thành viên**                                              | `order.created`, `order.confirmed`, `order.cancelled`, `order.shipped`, `order.delivered`, `order.returned`              | `payment.succeeded`, `payment.failed`, `user.deleted`                    |
| `payment`      | Giao dịch thanh toán, callback từ cổng (VNPay/MoMo/ZaloPay), COD, hoàn tiền                                                                                                                  | `payment.succeeded`, `payment.failed`, `payment.refunded`                                                               | — (`order` gọi đồng bộ `CreatePayment`, vì cổng online phải trả URL redirect cho trình duyệt ngay lúc checkout; đối soát COD cũng là lời gọi đồng bộ `RecordCODStatement`, không có event `payment.cod_collected`)       |
| `content`      | Bài cẩm nang + bản dịch                                                                                                                                                                      | `content.published`                                                                                                      | —                                                                                                                     |
| `notification` | Nhật ký gửi thông báo, template                                                                                                                                                              | —                                                                                                                        | `order.confirmed`, `order.cancelled`, `payment.refunded`                                                                        |
| `tracking`     | Không có DB. Nhận event hành vi, đẩy vào Kafka, chuyển tiếp cho service AI bên ngoài (§5.8)                                                                                                  | Kafka: `user-behavior.v1`, `commerce-events.v1`, `user-privacy.v1`, `user-consent.v1` (compacted)                        | NATS: `order.confirmed`, `order.cancelled`, `user.logged_in`, `user.deleted`, `consent.changed`                       |

**Mọi service có phát event đều dùng transactional outbox** (§5.4) — `user`, `payment`, `catalog`, `content` cũng như `order`. Không service nào gọi thẳng `nats.Publish` sau khi commit.

**Payload event chỉ chứa id và dữ liệu tối thiểu**, không chứa số điện thoại/địa chỉ/tên. Service cần dữ liệu cá nhân (ví dụ `notification` cần số điện thoại để gửi Zalo) tự gọi gRPC sang service sở hữu. Lý do: event được nhiều service nghe (kể cả `tracking`, nơi dữ liệu có thể rời hệ thống) và được giữ lại trong stream — dữ liệu cá nhân nằm trong event là dữ liệu cá nhân nằm rải rác khắp nơi.

⚠️ **Lỗ hổng tìm thấy trong danh sách gốc: không service nào sở hữu _tồn kho_.** Tồn kho là dữ liệu tranh chấp nhất hệ thống (flash sale). Quyết định: **đặt trong `catalog`** dưới dạng module riêng (`internal/inventory`), có bảng riêng, để sau này tách thành service `inventory` mà không phải đổi contract với bên ngoài. Tách khi: tồn kho cần đa kho/đa chi nhánh, hoặc tải ghi tồn kho làm chậm luồng đọc catalog.

**Các miền nghiệp vụ chưa có chủ trong danh sách 8 service** — ghi rõ để không bị quên, xử lý theo cùng cách với tồn kho (bắt đầu là module trong một service có sẵn, tách khi cần):

| Miền                                                         | Tạm đặt ở                                                                         | Ghi chú                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| ------------------------------------------------------------ | --------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Vận chuyển** (GHN/GHTK...), phí ship, mã vận đơn           | `order` (`internal/shipping`)                                                     | Với COD, **tiền đi qua đơn vị vận chuyển**, không qua cổng thanh toán — đối soát COD là đối soát với nhà vận chuyển. Webhook trạng thái giao hàng của nhà vận chuyển là nguồn của các trạng thái SHIPPED/DELIVERED/DELIVERY_FAILED (§5.9). Mã địa chỉ theo **địa giới hành chính mới từ 1/7/2025** (§13)                                                                                                                                     |
| **Voucher / khuyến mãi**                                     | `order` (`internal/promotion`)                                                    | Frontend đã có mã `NHABE50` và tab "Ưu đãi của mẹ" dạng mock. Áp mã phải được tính lại ở server lúc checkout. **Sản phẩm có cờ `promotion_restricted` (sữa công thức cho trẻ dưới 24 tháng — §13) không được áp voucher, flash sale hay quà tặng**; kiểm ở server, không chỉ ẩn ở giao diện                                                                                                                                                  |
| **API quản trị** (thêm/sửa sản phẩm, giá, tồn kho, bài viết) | Mỗi service tự có, lộ ra qua `gateway` trên **hostname riêng** (`admin.<domain>`) | Người dùng là `apps/admin`. Nếu không có luồng ghi này, `catalog` chỉ có dữ liệu seed. **Không đi chung đường với site công khai**: hostname admin nằm sau **Cloudflare Access** (chỉ tài khoản được mời mới tới được máy chủ), tài khoản admin **chỉ đăng nhập bằng passkey (WebAuthn) có xác minh người dùng** — **không có OTP lúc đăng nhập** (passkey có UV đã là hai yếu tố: có thiết bị + sinh trắc/PIN, và chống lừa đảo; OTP qua SMS chỉ thêm rủi ro đổi SIM mà không thêm bảo vệ nào; OTP chỉ dùng lúc **đăng ký** passkey, B4.6b), JWT admin có **`aud` riêng** mà gateway công khai từ chối. Lý do: một JWT admin bị lộ trên đường công khai là toàn quyền sửa giá và tồn kho từ Internet |
| **Đánh giá sản phẩm**                                        | `catalog` (`ReviewService`, `ReviewReadService`, `ReviewAdminService`)           | Chỉ người đã mua (tham chiếu `order_id`, `catalog` hỏi `order`) mới đánh giá được; `rating_sum`/`rating_count` do job `product_stats` cộng lại mỗi phút từ đánh giá đã duyệt, không lưu trung bình (`database-design.md` §2.3)                                                                                                                                                                                                                                                                                |
| **Yêu thích (wishlist)**                                     | `cart`                                                                            | Cùng miền "sản phẩm người dùng muốn mua" với giỏ hàng                                                                                                                                                                                                                                                                                                                                                                                        |
| **Điểm thưởng / hạng thành viên**                            | `order` (`internal/loyalty`)                                                      | Dùng điểm là một phần của cùng transaction tạo đơn — đặt ở service khác thì checkout thêm một bước saga phải bù trừ. Sổ cái + số dư (`database-design.md` §5.4)                                                                                                                                                                                                                                                                              |
| **Hoá đơn điện tử**                                          | Chưa quyết (§13)                                                                  | Ngoài phạm vi dự án — bối cảnh pháp lý ở §13                                                                                                                                                                                                                                                                                                                                                                                                 |

**Luật cứng** (đã có ở `backend/services/README.md`, nhắc lại vì đây là thứ dễ phá nhất):

- Không service nào đọc/ghi database của service khác. Cần dữ liệu → gọi API (đồng bộ) hoặc nghe event rồi tự lưu bản sao (bất đồng bộ).
- Frontend chỉ gọi `gateway`. Không bao giờ gọi thẳng một service.

---

## 3. Giao tiếp

```
Browser / app mobile ──HTTPS──► Cloudflare ──Tunnel──► Envoy (proxy biên), cùng một domain:
                                                         │
                     ┌───────────── /*  ─────────────────┴──── /api/* ────────────┐
                     ▼                                                            ▼
           Next.js storefront ── GraphQL, gọi qua mạng nội bộ ──►   backend/services/gateway (BFF)
           (SSR; CDN chỉ cache HTML ở đây)   (không qua CDN)         /api/graphql  + vài REST
                                                                                   │
                                                                     gRPC (connect-go, Protobuf)
                                                             ┌────────┬───────┬────┴───┬────────┐
                                                             ▼        ▼       ▼        ▼        ▼
                                                         catalog    user    cart    order   payment ...
                                                             │                         │
                                                             └───── NATS JetStream ────┘
                                                                (event bất đồng bộ)
```

Ba quyết định trong sơ đồ này:

- **Gateway nằm dưới đường dẫn `/api/*` của chính domain site**, không phải subdomain riêng. Trình duyệt gọi `/api/graphql` (thao tác giỏ hàng phía client) là gọi **cùng site** → cookie xác thực là cookie first-party, không cần CORS.
- **SSR gọi gateway trực tiếp qua mạng nội bộ** (DNS nội bộ của Docker bây giờ, của k8s sau này), không vòng ra Cloudflare. Nghĩa là **CDN chỉ cache HTML** như `frontend-plan.md` §2.1 đã chốt, còn response của gateway **không bao giờ được CDN cache** — không sinh ra tầng cache thứ ba. (Đây cũng là lý do nhược điểm kinh điển "GraphQL làm mất cache HTTP" không ảnh hưởng thiết kế này: API vốn không được cache ở CDN.)
- **GraphQL chỉ ở biên ngoài.** Bên trong, các service vẫn nói gRPC với nhau. GraphQL là "mặt tiền" cho client (web, mobile); `gateway` resolve từng field bằng cách gọi gRPC xuống service sở hữu dữ liệu đó.

### 3.1. Bốn kiểu giao tiếp, mỗi kiểu một việc

| Kiểu                       | Dùng khi                                                     | Ví dụ                                                                 |
| -------------------------- | ------------------------------------------------------------ | --------------------------------------------------------------------- |
| **GraphQL** (public)       | Frontend web / app mobile ↔ gateway                          | `query { product(slug: "sua-cong-thuc", locale: VI) { name price } }` |
| **REST** (public)          | Những việc REST làm tốt hơn — danh sách đầy đủ ngay bên dưới | Đăng nhập OTP, callback VNPay/MoMo, upload ảnh, tải file              |
| **gRPC** (đồng bộ, nội bộ) | Service cần câu trả lời **ngay** mới làm tiếp được           | `order` hỏi `catalog` giá hiện tại lúc checkout                       |
| **Event** (bất đồng bộ)    | Bên phát không cần chờ bên nhận; bên nhận có thể chậm/down   | `order.created` → `notification` gửi Zalo                             |

Quy tắc chọn giữa gRPC và event: **nếu bên gọi vẫn làm tiếp được khi bên kia đang down, dùng event.** Gửi thông báo, xoá giỏ sau khi đặt, cập nhật thống kê — đều là event. Chỉ dùng gRPC đồng bộ khi thực sự cần câu trả lời để quyết định.

**Nguyên tắc chia**: GraphQL cho việc **đọc/ghi dữ liệu nghiệp vụ mà màn hình web và mobile cần** (sản phẩm, danh mục, tìm kiếm, giỏ hàng, đặt hàng, tài khoản, bài viết) — đây là chỗ lợi thế "mỗi client tự chọn field" có giá trị. Còn lại, **chỗ nào REST làm tốt hơn thì dùng REST** (`/api/v1/...`):

| Việc                                                                         | Endpoint REST                                                    | Vì sao REST tốt hơn                                                                                                                                                                                                                                 |
| ---------------------------------------------------------------------------- | ---------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Xác thực**: xin OTP, xác minh OTP, refresh, đăng xuất                      | `/api/v1/auth/*`                                                 | Các endpoint này **đặt/xoá cookie** (với `Path` riêng — §6.1) và cần **rate limit riêng từng cái** (OTP fail-closed, ngân sách gửi — §6.2). Tách hẳn ra endpoint riêng thì dễ kiểm soát và dễ kiểm tra hơn là một mutation lẫn trong `/api/graphql` |
| **Callback từ bên thứ ba**: IPN của VNPay/MoMo/ZaloPay, webhook của GHN/GHTK | `/api/v1/webhooks/{provider}`                                    | Bên thứ ba gọi theo định dạng _của họ_ (form-urlencoded, chữ ký riêng) — không thể bắt họ gọi GraphQL                                                                                                                                               |
| **Nhận event hành vi người dùng** (§5.8)                                     | `/api/v1/events` → `backend/services/tracking`                           | Trình duyệt gửi bằng `sendBeacon` khi rời trang (chỉ hỗ trợ `POST` đơn giản), gửi theo lô, không cần câu trả lời — trả `202` ngay                                                                                                                   |
| **Upload file**: ảnh sản phẩm (admin), ảnh đại diện                          | `/api/v1/uploads` (hoặc cấp URL upload thẳng lên object storage) | GraphQL không có cách upload file chuẩn; nhồi file nhị phân vào query là lãng phí và khó giới hạn kích thước                                                                                                                                        |
| **Tải file**: xuất dữ liệu cá nhân (§6.3), hoá đơn PDF                       | `/api/v1/me/export`, `/api/v1/orders/{id}/invoice`               | Trả về luồng nhị phân (file) với `Content-Disposition` — thứ GraphQL (luôn trả JSON) không làm được                                                                                                                                                 |
| **Feed/xuất hàng loạt**: sitemap, feed sản phẩm cho Google Merchant/Facebook | `/api/v1/feeds/*`                                                | Là một lượt đọc lớn theo định dạng cố định (XML/CSV) cho máy khác đọc; cache được bằng HTTP `GET` bình thường                                                                                                                                       |
| **Hạ tầng**: public key JWT, health                                          | `/.well-known/jwks.json`, `/livez`, `/readyz`                    | Theo chuẩn có sẵn, công cụ khác (k8s, Docker, thư viện JWT) đọc trực tiếp                                                                                                                                                                           |

Các endpoint REST này vẫn dùng envelope `{success, data, error, meta}` của dự án (nếu trả JSON) và versioning `/api/v1/`; GraphQL thì theo định dạng riêng ở §3.3. REST quản trị (`/admin/api/v1/...` trên listener `staff-api`, `gateway/internal/staffapi`) dùng cùng envelope (`gateway/internal/rest`); `data` là protojson của message trong `*/v1/admin.proto`, nên **contract của nó chính là proto đó**: `apps/admin` sinh type từ proto (`pnpm generate`) và `lib/wire.ts` bắt lệch lúc biên dịch.

### 3.2. Contract là nguồn sự thật

- **Proto** ở `backend/libs/proto/<service>/v1/*.proto`. `buf lint` + `buf breaking` chạy ở CI — đổi contract làm vỡ client cũ thì CI fail.
- **GraphQL schema** ở `backend/services/gateway/graph/schema/*.graphqls`. `gqlgen` sinh code Go (resolver phải implement); GraphQL Code Generator sinh type TS vào `packages/api-client`. CI chạy kiểm tra **breaking change của schema** (ví dụ GraphQL Inspector) — xoá hay đổi kiểu một field mà app mobile đã phát hành đang dùng thì CI fail.
- **Event schema** ở `backend/libs/events/` (Protobuf; thực tế: `backend/libs/proto/events/<service>/v1/` trong cùng module buf với contract RPC, từ B4.5b), có trường `event_id` (UUID), `occurred_at`, `version`.
- **Versioning**: GraphQL **không dùng `/v1`, `/v2`** — schema tiến hoá bằng cách thêm field mới; field cũ được đánh dấu `@deprecated(reason: "...")` và chỉ xoá khi số liệu cho thấy không còn client nào dùng. Điều này quan trọng hơn hẳn khi có app mobile: web deploy là mọi người dùng lên bản mới ngay, còn app mobile bản cũ **vẫn chạy trên máy người dùng nhiều tháng**. Gói proto nội bộ vẫn theo `catalog.v1`.

### 3.3. Định dạng response và lỗi

GraphQL có định dạng response chuẩn riêng — `{ "data": ..., "errors": [...] }` — và **với GraphQL, định dạng đó thay cho envelope `{success, data, error, meta}`** của dự án (envelope là quy ước cho REST và vẫn áp dụng cho các endpoint REST ở §3.1; áp lên GraphQL sẽ phá công cụ client chuẩn). Lỗi GraphQL được tách hai loại:

| Loại lỗi                                             | Trả về ở đâu                                                                                    | Ví dụ                                                                           |
| ---------------------------------------------------- | ----------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| **Lỗi nghiệp vụ** (người dùng cần biết và xử lý)     | **Trong schema**, là một phần của kiểu trả về của mutation: `userErrors { code field message }` | `PRICE_CHANGED`, `OUT_OF_STOCK`, `IDEMPOTENCY_IN_PROGRESS`, `VALIDATION_FAILED` |
| **Lỗi kỹ thuật** (bug, service down, chưa đăng nhập) | Mảng `errors` chuẩn của GraphQL, mã ở `errors[].extensions.code`                                | `UNAUTHENTICATED`, `FORBIDDEN`, `INTERNAL`, `SERVICE_UNAVAILABLE`               |

Ví dụ:

```graphql
type CreateOrderPayload {
  order: Order
  paymentRedirectUrl: String
  userErrors: [UserError!]!
}
type UserError {
  code: UserErrorCode! # PRICE_CHANGED, OUT_OF_STOCK, ...
  field: [String!]
  message: String!
  details: JSON # ví dụ { oldPrice, newPrice } cho PRICE_CHANGED
}
```

Vì sao tách: lỗi nghiệp vụ nằm trong schema thì **có kiểu** — client TS/mobile biết chính xác có những mã lỗi nào và bắt buộc phải xử lý; còn nhét hết vào `errors` thì chỉ là chuỗi tự do. (Đây là cách Shopify và GitHub thiết kế GraphQL API của họ.)

- **Ranh giới đã áp dụng cho mọi mutation** (2026-12-09): mỗi mutation trả về `…Payload` có `userErrors` (mỗi domain một kiểu mã: `CartUserError`, `OrderUserError`, `ReviewUserError`, `AccountUserError`, `WishlistUserError`), kể cả khi hiện chưa có từ chối nào, để thêm từ chối về sau không phải breaking change. Ngoại lệ có chủ ý: `mergeCart` báo từng dòng không gộp được trong `notes` (một dòng xấu không làm hỏng cả lần gộp). Nằm trong `errors` chỉ còn những thứ client không sửa được bằng cách hỏi lại khác đi: `UNAUTHENTICATED`/`FORBIDDEN` (CSRF), `BAD_USER_INPUT` (input sai luật đã ghi trong schema — client phải kiểm trước), `NOT_FOUND` cho **id danh mục chưa từng hợp lệ** (SKU lạ ở `addToCart`, sản phẩm catalog không hiển thị ở `addToWishlist` — client tự bịa hoặc lấy sai chỗ), `RATE_LIMITED`, `SERVICE_UNAVAILABLE`, `INTERNAL`. Còn bản ghi **của chính người mua** đã biến mất (bé/địa chỉ bị xoá ở tab khác, địa chỉ giao hàng của `createOrder`) là trường hợp người dùng gặp thật, nên là user error: `AccountUserError.NOT_FOUND`, `ADDRESS_NOT_FOUND`.
- **Breaking có chủ ý phải ghi vào `docs/api-changelog.md`**: pre-commit (`packages/api-client/scripts/check-schema.mjs`) chặn mọi thay đổi breaking của schema trừ khi cùng commit thêm một mục changelog nêu tên field/kiểu bị phá — quyết định nằm lại trong git, không có cờ bỏ qua.
- `code` là **mã máy đọc được** — client dịch sang câu tiếng Việt/Anh (web qua `messages/*.json`), backend không trả câu thông báo theo ngôn ngữ.
- **Phân trang bằng cursor theo chuẩn Connection** của GraphQL (`first`, `after`, `nodes`, `pageInfo { hasNextPage endCursor }` — no per-edge cursors or `totalCount`, see B3.1) — không dùng `OFFSET` (trang 5.000 của `OFFSET` quét lại 100.000 dòng).

### 3.4. Cái giá của GraphQL — các biện pháp bắt buộc

GraphQL cho client quyền tự viết query, nên một số thứ REST có sẵn thì GraphQL phải tự làm. **Đây không phải phần tuỳ chọn** — thiếu bất kỳ mục nào là lỗ hổng hoặc lỗi hiệu năng thật:

| Vấn đề                                  | Nếu bỏ qua thì                                                                                                       | Biện pháp                                                                                                                                                                                                |
| --------------------------------------- | -------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **N+1**                                 | Danh sách 20 sản phẩm, mỗi cái lấy danh mục → 1 + 20 lần gọi `catalog`                                               | **DataLoader**: gom mọi lần lấy cùng loại trong một request thành một lần gọi gRPC dạng batch (`GetCategories(ids)`). Mỗi service cung cấp RPC batch tương ứng                                           |
| **Query độc hại / quá nặng**            | Một query lồng 20 tầng hoặc đòi 10.000 bản ghi làm gateway và DB quá tải — một request là đủ để làm chậm cả hệ thống | Giới hạn **độ sâu** và **độ phức tạp** (gqlgen có sẵn cơ chế tính complexity), giới hạn `first` tối đa (ví dụ 100)                                                                                       |
| **Ai cũng gửi được query tuỳ ý**        | Kẻ tấn công dò toàn bộ schema và thử các query tốn kém                                                               | **Trusted documents** (persisted queries dạng danh sách cho phép): ở production, gateway **chỉ chạy các query đã đăng ký sẵn** lúc build web/mobile; query lạ bị từ chối. Tắt introspection ở production |
| **Rate limit không theo endpoint được** | Chỉ có một endpoint `/api/graphql` → không phân biệt được đặt hàng với xem sản phẩm                                  | Có trusted documents thì mỗi query có tên cố định → **rate limit theo tên operation** (`createOrder` chặt, `product` lỏng), cộng với giới hạn theo điểm complexity                                       |
| **Phân quyền theo field**               | Field `order.customerPhone` lộ ra cho người không phải chủ đơn                                                       | Kiểm quyền trong resolver (hoặc directive `@auth`), và luôn kiểm quyền **theo đối tượng** (đơn này có phải của user này không), không chỉ theo loại field                                                |
| **CSRF**                                | Form ở site khác gửi mutation kèm cookie của người dùng                                                              | Chỉ nhận mutation qua `POST` với `Content-Type: application/json` + CSRF token (§6.1) — không nhận mutation qua `GET`                                                                                    |

Có trusted documents thì phần lớn các rủi ro trên nhỏ đi hẳn — vì vậy nó là biện pháp đầu tiên nên làm, không phải cuối cùng. Web và mobile đều là client do mình viết nên đăng ký trước query là làm được.

**Web và mobile xác thực khác nhau** (`gateway` hỗ trợ cả hai): web dùng cookie `httpOnly` (§6.1); app mobile không có cookie theo kiểu trình duyệt nên gửi access token qua header `Authorization: Bearer ...` và giữ refresh token trong kho bảo mật của hệ điều hành (Keychain / Keystore).

### 3.5. Load balancing nằm ở đâu

Hệ thống có load balancer ở ba tầng — không phải một "hộp" load balancer riêng:

| Tầng             | Ai làm                                                 | Chia tải giữa những gì                                                                                                                                                                                                                    |
| ---------------- | ------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Biên Internet    | **Cloudflare**                                         | Hàng trăm datacenter của Cloudflare nhận request gần người dùng nhất (anycast), chặn DDoS, trả thẳng từ cache ~90% trang công khai, chỉ chuyển phần còn lại về máy chủ qua Tunnel                                                         |
| Vào hệ thống     | **Envoy** (proxy lớp 7)                                | Chia **từng request** HTTP giữa các bản chạy của cùng một service — ví dụ khi chạy 2 bản `gateway` (§9.4). Envoy **tự gọi `/readyz`** của từng bản (kiểm tra sức khoẻ chủ động) và rút bản không sẵn sàng ra trước khi người dùng gặp lỗi |
| Giữa các service | **DNS nội bộ** của Docker (sau này là Service của k8s) | `order` gọi `catalog` theo tên, không cần biết `catalog` có mấy bản chạy                                                                                                                                                                  |

**Thứ cố ý chưa có: load balancer chia tải giữa nhiều _máy_.** Giai đoạn hiện tại chỉ có một máy (§9.1) — đặt load balancer trước một máy thì không chia được gì, chỉ thêm một thành phần có thể hỏng. Nó trở thành cần thiết khi lên nhiều máy (§9.5), và khi đó có hai cách rẻ cho self-host:

- **Chạy `cloudflared` trên mỗi máy**: Cloudflare tự chia tải giữa các kết nối tunnel; một máy chết thì tunnel của nó rớt và traffic tự sang máy còn lại. Không cần thêm thiết bị hay IP nào.
- **IP ảo tự chuyển máy** (MetalLB hoặc kube-vip trên k8s) nếu cần cổng vào không phụ thuộc Cloudflare.

⚠️ **Bẫy của gRPC khi có nhiều bản chạy**: gRPC dùng **một kết nối HTTP/2 lâu dài** và gửi mọi request qua kết nối đó. Load balancer lớp 4 (DNS round-robin của Docker, Service mặc định của k8s) chỉ chia _kết nối_, không chia _request_ → chạy 3 bản `catalog` nhưng một bản gánh gần hết, hai bản kia ngồi không. Giai đoạn hiện tại không bị (mỗi service nội bộ một bản). Khi scale service nội bộ lên nhiều bản thì cần một trong hai: **giới hạn tuổi kết nối phía server** (server định kỳ đóng kết nối để client kết nối lại và rải đều), hoặc **cho lời gọi nội bộ đi qua proxy lớp 7**. Chọn cụ thể khi tới B12.

---

## 4. Dữ liệu

👉 **Schema cụ thể của từng database (bảng, cột, ràng buộc, index), key Redis, stream NATS, topic Kafka nằm ở [`database-design.md`](./database-design.md)** — mục này giữ các nguyên tắc; tài liệu kia là thiết kế chi tiết và là nguồn khi viết migration.

### 4.1. Một cụm Postgres, nhiều database

**Quyết định**: **một Postgres** (giai đoạn Docker: một container; giai đoạn k8s: cụm CloudNativePG primary + replica), trong đó **mỗi service có database riêng + user Postgres riêng chỉ có quyền trên database của mình**.

- Giữ được ranh giới "không service nào đụng DB service khác" — cưỡng chế bằng **quyền Postgres**, không phải bằng lời hứa.
- Tốn tài nguyên của **một** cụm, không phải tám.
- Cái giá: các service chia chung CPU/IO của một máy. Một service chạy query tệ có thể làm chậm service khác ("noisy neighbor").
- **Khi nào tách**: một service chiếm >50% tải DB, hoặc cần lịch bảo trì/backup riêng → chuyển database đó sang cụm riêng. Vì đã tách database + user từ đầu, việc này chỉ là đổi connection string.

**Cứng hoá bắt buộc khi nhiều service chung một Postgres** — mặc định của Postgres rộng hơn nhiều người nghĩ:

- ⚠️ **Mặc định mọi role đều `CONNECT` được vào mọi database** (quyền cấp cho `PUBLIC`). Chỉ cấp quyền bảng là chưa đủ: `REVOKE CONNECT ON DATABASE <db> FROM PUBLIC` rồi chỉ `GRANT CONNECT` cho đúng role của service; `REVOKE CREATE ON SCHEMA public FROM PUBLIC`.
- **Giới hạn kết nối theo database** (`ALTER DATABASE ... CONNECTION LIMIT n`, 12: 7 database × 12 + Unleash 6 = 90 ≤ 97 dùng được của `max_connections=100`) — một service rò kết nối không được phép làm cạn giới hạn chung của cả tám service. ⚠️ Không đặt theo role: service đăng nhập bằng user `v-…` do Vault tạo (`IN ROLE <svc>_app`), và `CONNECTION LIMIT` lẫn `ALTER ROLE … SET` **không kế thừa** qua membership; Vault lại cấp nhiều user sống song song.
- **`statement_timeout`** và **`idle_in_transaction_session_timeout`** đặt theo database (60 giây, lưới chặn việc chạy mất kiểm soát; deadline của request ngắn hơn nhiều, và `order.Settle` giữ khoá dòng trong lúc gọi service khác nên giá trị ngắn hơn sẽ cắt cả người chờ lẫn người giữ) — một query chạy mãi hay một transaction bị bỏ quên không được giữ khoá vô hạn. User migrator đặt `statement_timeout = 0` ở cấp role (cấp role thắng cấp database).
- **Đếm đủ mọi kết nối**, không chỉ pool của service: relay outbox, sweeper, migration, backup agent, exporter metrics, và kết nối riêng giữ advisory lock (§5.4).
- **Autovacuum** chỉnh riêng cho các bảng ghi/xoá liên tục (`outbox`, `processed_events`, `stock_reservations`) và dòng nóng `inventory` — mặc định để bảng phình rất lâu mới dọn.

**Connection pooling** (PgBouncer — bắt buộc khi lên k8s nhiều replica, chưa cần khi chạy Docker 1 bản mỗi service, §9.2): 8 service × 2 replica × pool 10 = 160 kết nối — Postgres mặc định chỉ 100, và mỗi kết nối tốn ~10 MB RAM phía Postgres. Ba chi tiết hay làm hỏng:

- PgBouncer chế độ **transaction pooling** không tương thích với prepared statement mặc định của `pgx` — phải bật `max_prepared_statements` ở Pooler, hoặc cấu hình `pgx` dùng chế độ `QueryExecModeCacheDescribe`/`SimpleProtocol`. Lỗi này chỉ hiện ra dưới tải, không hiện khi dev.
- **Migration kết nối thẳng vào primary** (service `-rw` của CNPG), không qua PgBouncer — `goose` dùng advisory lock, mà lock theo session không sống qua transaction pooling.
- **Replication mặc định là bất đồng bộ**: primary chết ngay sau khi commit một đơn → replica lên thay có thể chưa nhận đơn đó → mất đơn đã báo thành công. Bật đồng bộ của CNPG với `dataDurability: preferred` (có replica thì chờ replica xác nhận; replica chết thì tự hạ về bất đồng bộ thay vì chặn mọi thao tác ghi).

### 4.2. Quy ước schema

| Quy ước                         | Lý do                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| ------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Tiền = `bigint` đơn vị đồng** | VND không có đơn vị lẻ. Tuyệt đối không dùng `float` cho tiền (`0.1 + 0.2 ≠ 0.3`)                                                                                                                                                                                                                                                                                                                                                                                       |
| **ID = UUIDv7**                 | Sinh ở app không cần hỏi DB, không lộ số lượng đơn như ID tăng dần, lại **có thứ tự theo thời gian** nên index B-tree không bị phân mảnh như UUIDv4                                                                                                                                                                                                                                                                                                                     |
| **`timestamptz`, lưu UTC**      | Hiển thị giờ Việt Nam là việc của frontend                                                                                                                                                                                                                                                                                                                                                                                                                              |
| **Bản dịch ở bảng riêng**       | `product_translations(product_id, locale, name, slug, description)`, `UNIQUE(locale, slug)`. API trả kèm `alternates: { vi: "<slug>", en: "<slug>" }` để nút đổi ngôn ngữ về đúng sản phẩm. `en` bắt buộc, `vi` tùy chọn: thiếu `vi` thì trả nguyên bản `en` (`database-design.md` §2.3). Hiện frontend chưa dùng slug (route `/product` còn tĩnh, `i18n/routing.ts` chưa có `pathnames` — xem `CLAUDE.md`); frontend chuyển sang `[slug]` khi xử lý nợ "Product routing" ở `frontend-plan.md` §6, lúc đó `LanguageSwitcher` và `getLocaleAlternates()` phải đổi theo |
| **Lịch sử slug**                | Bảng `product_slug_history(locale, old_slug, product_id)`. Đổi tên sản phẩm → slug đổi → link cũ (đã được Google index, đã chia sẻ trên Facebook) phải `301` về slug mới thay vì `404`                                                                                                                                                                                                                                                                                  |
| **Không soft-delete mặc định**  | Chỉ dùng cho bảng thật sự cần khôi phục; soft-delete khắp nơi làm mọi query phải nhớ `WHERE deleted_at IS NULL`                                                                                                                                                                                                                                                                                                                                                         |

⚠️ Quyết định schema đa ngôn ngữ **phải làm trước khi có dữ liệu thật** (đã ghi ở `frontend-plan.md` §3) — đó là lý do nó nằm ngay bước đầu của catalog.

### 4.3. Migration: expand → migrate → contract

Không bao giờ đổi schema theo kiểu "một phát là xong" khi app đang chạy nhiều replica, vì trong lúc rollout có cả code cũ lẫn code mới cùng chạy. Ví dụ đổi tên cột `name` → `title`:

1. **Expand**: thêm cột `title`, code mới ghi cả hai cột.
2. **Migrate**: backfill dữ liệu cũ sang `title`.
3. **Contract**: bản deploy sau mới xoá cột `name`.

Migration chạy bằng binary `cmd/migrate` **một lần trước khi deploy** (bây giờ: container chạy-rồi-thoát trong script deploy; sau này: k8s Job trước rollout), không chạy lúc service khởi động.

**Checklist cho mỗi migration** (lỗi migration là cách phổ biến nhất làm sập site đang chạy):

- **`SET lock_timeout = '5s'`** ở đầu migration. Một `ALTER TABLE` đang chờ khoá sẽ chặn **mọi** query xếp hàng sau nó — thà migration thất bại và chạy lại còn hơn làm treo cả bảng.
- **`CREATE INDEX CONCURRENTLY`** cho bảng đã có dữ liệu — không chạy được trong transaction, nên file migration đó phải có `-- +goose NO TRANSACTION`.
- **Mỗi bản phát hành phải chạy được với schema của bản trước** (chính là expand → contract ở trên). Đây là điều kiện để **rollback = chạy lại image cũ** mà không phải gỡ migration — gỡ migration dưới áp lực sự cố là việc nguy hiểm nhất có thể làm.
- Thêm cột `NOT NULL` → thêm cột cho phép `NULL` trước, backfill, rồi mới thêm ràng buộc.

### 4.4. Cache — Redis / Dragonfly, đổi qua lại được

Chính sách TTL đã chốt ở `frontend-plan.md` §2.2 — backend chỉ thực thi:

- **Cache-aside**: đọc cache → miss thì đọc Postgres → ghi vào cache.
- **Service ghi dữ liệu là service xoá cache**, ngay trong luồng ghi, **sau khi transaction đã commit** (xoá trước khi commit thì một request đọc chen vào giữa sẽ nạp lại giá trị cũ vào cache). Key có prefix theo service (`catalog:product:v1:{id}:{locale}`).
- **Client cache có timeout ngắn** (kết nối và đọc ~50–100 ms): cache chậm phải bị coi như cache chết, không được làm chậm cả request.
- **Giá và tồn kho: TTL vài giây hoặc không cache.**
- **Chống cache stampede**: khi một key nóng hết hạn, 1.000 request cùng miss sẽ cùng đập vào Postgres. Dùng `singleflight` (gộp các request cùng key thành một lần đọc DB) — có sẵn trong `golang.org/x/sync`.
- **Production: cache có mật khẩu** (`requirepass` hoặc ACL theo service), mật khẩu nằm trong `CACHE_URL` do Vault render — dev chưa có vì cổng chỉ bind `127.0.0.1`. Không có thì mọi container cùng mạng đọc/ghi được cache và đặt lại được rate limit.
- **Cache là thứ được phép mất**: nếu cache chết, hệ thống chậm đi nhưng vẫn đúng. Không bao giờ để cache là nguồn sự thật duy nhất của bất cứ thứ gì.

Ngoài cache dữ liệu, cùng server này còn giữ **bộ đếm rate limit** (§6.2), **bộ đếm số lần nhập OTP** (§6.1), và **cổng lọc flash sale** (§5.2).

#### Chọn server cache

Cả hai đều nói **giao thức Redis (RESP)**, nên cùng một client Go dùng được cho cả hai:

| Server               | Điểm mạnh                                                                                                                                                | Lưu ý                                                                                                                                                                                                                                                                                                 |
| -------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Redis** (mặc định) | Bản gốc, tương thích tuyệt đối với mọi thư viện, tài liệu và cộng đồng lớn nhất                                                                          | Lệnh chạy trên một luồng chính (bản mới có thêm luồng I/O) — một instance khó dùng hết nhiều core. License hiện có lựa chọn AGPLv3: dùng nguyên bản không sửa để phục vụ hệ thống của mình thì không phát sinh nghĩa vụ; chỉ cần đọc kỹ nếu sau này sửa mã nguồn Redis hoặc đóng gói lại để phân phối |
| **Dragonfly**        | Viết lại từ đầu, **dùng được mọi core** trong một instance, thường tiết kiệm RAM hơn cho cùng lượng dữ liệu — hợp khi một instance cache thành nghẽn CPU | License **BSL 1.1** (được tự host cho mình dùng, không phải mã nguồn mở). Tương thích _gần_ Redis nhưng có khác biệt — xem quy tắc bên dưới. Yêu cầu bộ nhớ tối thiểu tăng theo số luồng → trên máy nhỏ phải giới hạn số luồng (`--proactor_threads`)                                                 |

**Đổi server = thêm file compose `infra/docker-compose.dragonfly.yml` vào `COMPOSE_FILE`** (đổi image + cờ chạy; `infra/README.md`), địa chỉ cache `CACHE_URL` không đổi vì cả hai cùng nghe cổng 6379 trong mạng compose. Không sửa code. Để giữ được điều đó, **code chỉ được dùng phần chung của cả hai**:

1. **Mọi truy cập cache đi qua một package trong `backend/libs/go-common/cache`** — service không import thẳng thư viện Redis. Package này là chỗ duy nhất phải kiểm tra khi đổi server.
2. **Chỉ dùng lệnh cốt lõi**: `GET/SET` có TTL, `DEL`, `INCR/DECRBY`, `EXPIRE`, hash, và Lua script. **Không dùng Redis module** (RedisJSON, RediSearch...) và **không dựa vào keyspace notification** — hỗ trợ khác nhau giữa hai server.
3. **Lua script phải khai báo đủ mọi key nó chạm tới qua `KEYS[]`**, không tự ghép tên key bên trong script. Redis cho phép ghép tuỳ ý, nhưng Dragonfly mặc định từ chối script chạm key không khai báo — viết đúng cách từ đầu thì chạy được trên cả hai.
4. **Không dùng chế độ cluster** ở giai đoạn này — một instance là đủ (§9.2), và cách chia cluster của Dragonfly khác Redis.
5. **Test tích hợp của package cache chạy trên cả Redis và Dragonfly** (testcontainers, hai lượt) — đây là thứ bảo đảm "đổi được" là thật, không phải lời hứa (`backend-steps.md` bước B2.8).

**Khi nào đổi sang Dragonfly**: đo thấy một instance cache dùng gần hết **một** core trong khi các core khác rảnh (dấu hiệu nghẽn của mô hình một luồng), thường chỉ xảy ra lúc flash sale khi bộ đếm và rate limit bị gọi dồn dập (§12). ⚠️ Dragonfly cần **≥ 256 MiB `maxmemory` cho mỗi luồng (`--proactor_threads`)**: ngân sách cache ~384 MB ở bảng công suất (§9.2) chỉ đủ **1 luồng**; 4 luồng cần ≥ 1 GiB. Bản dev dùng 2 luồng + 512 MB.

### 4.5. Tìm kiếm tiếng Việt

Người dùng gõ "sua cong thuc" (không dấu) phải ra "Sữa công thức". Bắt đầu bằng Postgres: `unaccent` (bỏ dấu) + `pg_trgm` (so khớp gần đúng, chịu lỗi gõ sai) + index GIN. Đủ tốt cho vài chục nghìn sản phẩm mà không phải chạy thêm hệ thống nào.

⚠️ `unaccent()` được Postgres đánh dấu `STABLE`, không phải `IMMUTABLE` (vì kết quả phụ thuộc từ điển có thể đổi), nên **không dùng thẳng được trong biểu thức index**. Cách chuẩn: bọc trong một hàm tự khai báo `IMMUTABLE`, hoặc lưu tên đã bỏ dấu vào một cột riêng rồi index cột đó.

---

## 5. Các luồng nghiệp vụ khó — phần "chuẩn FAANG" thật sự

### 5.1. Checkout = saga, không phải transaction

Một đơn hàng chạm tới `order`, `catalog` (tồn kho), `payment` — ba database khác nhau, **không có transaction chung**. Giải bằng **saga do `order` điều phối** (orchestration):

```
Client ── mutation createOrder (header Idempotency-Key) ──► gateway ──► order
  order:  0. Giành khoá idempotency (user_id, key) → sinh order_id (UUIDv7) và LƯU order_id VÀO KHOÁ
             ngay lúc giành (§5.3) — retry sau sự cố dùng lại đúng order_id này, không sinh id mới
          1. Hỏi catalog giá hiện tại (gRPC) → lệch giá client gửi? trả PRICE_CHANGED
          2. Gọi catalog.Reserve(order_id, các dòng SKU hoặc combo — catalog tự tách combo và cộng dồn SKU trùng, hết hạn 20 phút)
             → hết hàng? OUT_OF_STOCK
          3. MỘT transaction trong DB order: giành suất flash sale (hết suất → dòng đó tính giá thường),
             dùng lượt voucher theo người, trừ điểm thưởng, phân bổ mọi khoản giảm xuống từng dòng,
             ghi đơn PENDING_PAYMENT + event order.created vào outbox
          4. Tổng tiền = 0 (voucher/điểm trả hết) → phương thức ZERO_TOTAL: CONFIRMED ngay, không gọi payment.
             Còn lại gọi payment.CreatePayment(order_id, phương thức, hạn thanh toán 10 phút) — đồng bộ:
               COD      → payment ở trạng thái PENDING_COD (CHƯA có tiền) → order CONFIRMED ngay
               online   → trả URL redirect của cổng (VNPay/MoMo), hạn thanh toán ở cổng = 10 phút
          5. Trả CreateOrderPayload cho client, kèm paymentRedirectUrl nếu thanh toán online
  payment: nhận callback IPN từ cổng → phát payment.succeeded / payment.failed
  order:  nghe payment.succeeded → gọi catalog.Commit(order_id):
               OK                   → CONFIRMED
               RESERVATION_EXPIRED  → gọi Reserve lại (phiếu đã nhả được "hồi sinh" — database-design.md §2.4);
                                      giữ được → Commit → CONFIRMED; hết hàng → hoàn tiền (§5.9)
          nghe payment.failed, hoặc quá hạn thanh toán (job hết hạn của order, 10 phút + biên)
                                 → CANCELLED → catalog.Release(order_id), trả suất flash sale,
                                   trả lượt voucher, hoàn điểm đã trừ   (các bước bù trừ)
  catalog: sweeper chỉ là LƯỚI AN TOÀN: nhả phiếu HELD quá expires_at + 40 phút (= 60 phút) mà order chưa xử lý
```

**Ba đồng hồ phải xếp theo đúng thứ tự** — đây là chỗ dễ bán quá tồn kho nhất của cả hệ thống:

| Đồng hồ                                                 | Giá trị     | Vì sao                                                                                                                                      |
| ------------------------------------------------------- | ----------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| Hạn thanh toán ở cổng (`vnp_ExpireDate`, hạn link MoMo) | **10 phút** | Ngắn nhất: sau mốc này cổng không nhận thanh toán nữa                                                                                       |
| Hạn giữ hàng của phiếu (`expires_at`)                   | **20 phút** | Dài hơn hạn cổng + độ trễ callback (IPN thường về trễ vài phút) → khách trả tiền ở phút cuối thì hàng vẫn đang được giữ                     |
| Sweeper của `catalog` (`expires_at` + 40 phút)          | **60 phút** | Chỉ dọn phiếu mà `order` không bao giờ xử lý (ví dụ `order` chết giữa bước 2 và 3). **Chỉ `order` là bên nhả hàng trong luồng bình thường** |

Nếu thứ tự này sai (ví dụ sweeper nhả ở 15 phút mà callback về ở phút 16), đơn **đã trả tiền nhưng hàng đã giao cho người khác**. Vì vậy `Commit` trên phiếu không còn HELD **không được lặng lẽ không làm gì** — nó trả lỗi `RESERVATION_EXPIRED` để `order` xử lý tường minh.

- **Vì sao orchestration thay vì choreography** (mỗi service tự nghe event của nhau): luồng checkout nằm gọn ở một chỗ (`order`) nên đọc hiểu và debug được. Choreography linh hoạt hơn nhưng khi có lỗi phải lần theo event qua 4 service.
- **Bước bù trừ (compensation)** thay cho rollback: không "huỷ transaction" được, chỉ có thể làm một hành động ngược lại (nhả kho, hoàn tiền).
- **Vì sao `payment.CreatePayment` là gọi đồng bộ, không phải event**: cổng online phải trả **URL redirect cho trình duyệt ngay lúc bấm đặt hàng** — một event bất đồng bộ không có cách nào mang URL đó về cho client đang chờ. Quy tắc ở §3.1 vẫn đúng: bên gọi _cần_ câu trả lời mới làm tiếp được → gọi đồng bộ.
- **Vì sao `catalog` vẫn cần sweeper**: nếu pod `order` chết giữa bước 2 và 3, kho đã được giữ nhưng không có đơn nào tồn tại — job hết hạn của `order` không bao giờ biết tới phiếu giữ đó. Chỉ `catalog` (bên giữ phiếu) mới dọn được. Nhưng sweeper chạy ở mốc dài (60 phút) để không bao giờ tranh việc với `order`.
- **COD không phải "đã thanh toán"**: đơn COD được xác nhận ngay (để đi giao), nhưng tiền **chưa về** — chỉ về khi nhà vận chuyển thu được và đối soát (`payment.cod_collected`). Khách từ chối nhận hàng ("bom hàng") là chuyện thường ở Việt Nam, nên vòng đời đơn phải có đường cho nó (§5.9).
- **Chỉ một đường nhả kho cho mỗi phiếu**, và mọi thao tác phiếu đều idempotent theo `order_id` (§5.2) — gọi `Release` hai lần (retry, event tới hai lần) không nhả kho hai lần.

### 5.2. Không bao giờ bán quá tồn kho

Sai lầm kinh điển: đọc `stock`, kiểm tra `>= qty` ở code Go, rồi `UPDATE`. Hai request đọc cùng lúc, cùng thấy còn 1, cùng trừ → tồn kho âm. Cách đúng có **hai phần**: câu `UPDATE` có điều kiện (nguyên tử), và **phiếu giữ kho** có danh tính để các thao tác sau không bị làm hai lần.

Tồn kho tính theo **(kho, SKU)** — "Hộp 400g" và "Hộp 800g" có giá và tồn kho riêng; hiện một kho mặc định nhưng khoá chính đã có `warehouse_id` — và mỗi (kho, SKU) chia thành **lô có hạn sử dụng**, xuất lô hết hạn trước (FEFO). **Các câu SQL giữ/chốt/nhả/nhập lại kho nằm ở [`database-design.md`](./database-design.md) §2.4** (nguồn duy nhất, đã chạy thử trên Postgres 17); ở đây là các quyết định và lý do:

```
inventory(warehouse_id, sku_id) PK, on_hand, reserved   CHECK (reserved >= 0 AND reserved <= on_hand)
stock_reservations(order_id, sku_id) PK, qty, status HELD | COMMITTED | RELEASED, expires_at

Reserve:  (0) catalog tách combo thành SKU thành phần, cộng dồn SKU trùng
          (1) khoá các dòng inventory theo thứ tự sku_id bằng SELECT ... FOR UPDATE
          (2) INSERT phiếu — hoặc "hồi sinh" phiếu RELEASED — rồi trừ kho chỉ cho phiếu vừa tạo/hồi sinh
          trả về touched (số phiếu vừa tạo/hồi sinh) và reserved (số dòng giữ được):
            touched = 0          → đã giữ từ trước: thành công, không đụng kho
            touched = reserved   → giữ thành công
            reserved < touched   → hết hàng → ROLLBACK → OUT_OF_STOCK
Commit:   phiếu HELD → COMMITTED, trừ reserved và on_hand, phân bổ lô FEFO (lot_allocations)
          0 dòng mà phiếu RELEASED → RESERVATION_EXPIRED
Release:  phiếu HELD → RELEASED, trừ reserved — gọi lại không nhả hai lần
```

⚠️ **Vì sao Reserve phải "hồi sinh" được phiếu đã nhả**: phiếu bị sweeper nhả vẫn còn dòng với cùng khoá `(order_id, sku_id)`. Nếu chỉ `ON CONFLICT DO NOTHING`, lần giữ lại sau `RESERVATION_EXPIRED` bị hiểu là "đã giữ từ trước" trong khi **không giữ gì** → đơn đã trả tiền mà không có hàng. Lỗi này tìm ra khi phản biện thiết kế database và đã tái hiện trên Postgres thật.

⚠️ **Vì sao phải khoá tường minh theo thứ tự `sku_id` trước — ở MỌI thao tác ghi, không chỉ Reserve**: thứ tự khoá dòng của một câu `UPDATE ... FROM` phụ thuộc kế hoạch thực thi của Postgres (thường là thứ tự heap), không phụ thuộc thứ tự dòng mình truyền vào, và `ON CONFLICT DO UPDATE` khoá dòng phiếu kể cả khi `WHERE` sai — sắp xếp input không đủ. Đã tái hiện deadlock thật giữa Reserve-retry và Release/Commit của cùng một đơn, và giữa Release/Commit của hai đơn chung SKU (`database-design.md` §2.4).

⚠️ **Vì sao phải trả về hai con số `touched` và `reserved`**: nếu chỉ nhìn số dòng `UPDATE inventory` bị ảnh hưởng, thì "gọi lại cùng `order_id`" và "hết hàng" **đều ra 0 dòng** — app không phân biệt được, hoặc báo `OUT_OF_STOCK` cho một lần retry hợp lệ, hoặc tệ hơn là coi hết hàng là thành công và giữ lại một phiếu không có hàng. Đã kiểm chứng trên Postgres 17 thật (`database-design.md` §2).

⚠️ **Vì sao thứ tự "ghi phiếu trước" là bắt buộc**: nếu `UPDATE inventory` chạy trước rồi mới `INSERT ... ON CONFLICT DO NOTHING`, thì một lần gọi lại (timeout rồi retry với cùng `order_id`) sẽ **cộng `reserved` thêm lần nữa** trong khi INSERT lặng lẽ không làm gì — hàng bị giữ gấp đôi nhưng chỉ có một phiếu. `Release` sau đó chỉ nhả đúng số trên phiếu, phần dư bị giữ **vĩnh viễn**, và sweeper cũng không thấy vì nó chỉ nhìn phiếu.

`CHECK` trên `inventory` là lưới an toàn cuối: kể cả code có bug, DB cũng từ chối để `reserved` âm hoặc vượt `on_hand`. Thêm một lưới nữa: **job đối chiếu mỗi giờ** kiểm tra các bất biến `inventory.reserved = SUM(qty) của các phiếu HELD` và `inventory.on_hand = SUM(on_hand của các lô)`, lệch thì cảnh báo — lỗi kiểu trên sẽ bị bắt trong vòng một giờ thay vì nằm im mãi.

**Hot row lúc flash sale**: 5.000 request cùng khoá một dòng → xếp hàng tuần tự ở Postgres. Nâng cấp theo thứ tự, chỉ khi đo thấy cần:

1. Rate limit + hàng đợi ở trước (đa số người mua flash sale không bao giờ tới được bước trừ kho).
2. Chia tồn kho thành N "ngăn" (ví dụ 10 dòng mỗi dòng 100 cái), mỗi request chọn ngẫu nhiên một ngăn → giảm tranh chấp N lần.
3. Đặt một **cổng lọc** bằng bộ đếm trong cache trước Postgres: hết suất trong cache thì từ chối ngay, còn suất thì mới đi tiếp. **Postgres vẫn là nguồn sự thật cho cả tồn kho lẫn suất flash sale** (`flash_sale_items.sold ≤ quota`, `database-design.md` §5.3) — cache mất key thì script Lua tự nạp lại từ `quota - sold` (`database-design.md` §7.2): chậm một lần, **không chặn ai và không bán quá**. (Bản đầu chỉ giữ suất ở cache: mất key là hoặc bán vượt suất ở giá flash, hoặc báo hết suất cho mọi người.) Đây cũng là lúc Dragonfly (§4.4) có ích nếu đo thấy cache nghẽn CPU.

**Giới hạn mua mỗi người** cho sản phẩm flash sale (ví dụ tối đa 2 cái/tài khoản/đợt) và **giới hạn dùng voucher mỗi người**: đều là bộ đếm có điều kiện, nguyên tử trong Postgres (`database-design.md` §5.3) — kiểm bằng code "đếm rồi so" thì hai lần checkout cùng lúc cùng lọt. Và theo §2: sản phẩm `promotion_restricted` không được đưa vào flash sale, không được giảm giá dưới mọi hình thức — mọi khoản giảm được phân bổ xuống từng dòng hàng để DB kiểm được ở từng dòng (`database-design.md` §5.1).

### 5.3. Idempotency — bấm "Đặt hàng" hai lần không ra hai đơn

Mạng chập chờn → client gửi lại request → phải ra **đúng một đơn**. Mọi mutation tạo đơn/thanh toán nhận header HTTP `Idempotency-Key` (UUID do client sinh — gửi kèm request GraphQL như một header bình thường). Server lưu `(key → response)` trong 24h: gặp lại key thì trả lại response cũ, không làm lại.

Trường hợp khó là **hai request cùng key tới cùng lúc**, khi bản đầu còn đang xử lý. Quy ước: key được ghi vào DB với trạng thái `IN_PROGRESS` bằng ràng buộc `UNIQUE` _trước_ khi làm việc; request thứ hai đụng ràng buộc → nhận `userErrors: [{ code: IDEMPOTENCY_IN_PROGRESS }]` và client thử lại sau vài trăm ms (lúc đó sẽ nhận response đã lưu). Cùng key nhưng **nội dung khác** → `IDEMPOTENCY_KEY_REUSED`, vì đó là bug phía client, không phải gửi lại.

Ba chi tiết để cơ chế này không tự kẹt:

- **Khoá theo `(user_id, key)`**, không chỉ `key` — key do client sinh, không được để client này đụng key của client khác.
- **`IN_PROGRESS` có hạn (`locked_until`, ví dụ 30 giây)**. Process chết sau khi ghi `IN_PROGRESS` thì không có hạn này, mọi lần thử lại sẽ nhận `IDEMPOTENCY_IN_PROGRESS` **mãi mãi**. Quá hạn → request sau được **tiếp quản** khoá.
- **`order_id` được lưu vào dòng khoá ngay lúc giành khoá** (§5.1 bước 0). Request tiếp quản **làm tiếp với đúng `order_id` cũ** — nhờ `Reserve` và `CreatePayment` đều idempotent theo `order_id`, làm lại từ đầu với cùng id là an toàn. Sinh `order_id` mới thì kho bị giữ hai lần dưới hai đơn khác nhau.
- **Fencing (`lock_version`)**: request gốc có thể chưa chết mà chỉ chạy chậm quá `locked_until`. Mỗi lần tiếp quản tăng `lock_version`, và mọi lần ghi của một request kèm điều kiện đúng `lock_version` của nó — request gốc tỉnh lại không ghi đè được kết quả của request đã tiếp quản.

Tương tự ở phía **nhận event**: NATS đảm bảo "at-least-once" — một event có thể tới hai lần. Mỗi consumer lưu `event_id` đã xử lý và bỏ qua bản trùng.

### 5.4. Transactional outbox — không bao giờ "ghi DB xong mà quên gửi event"

Nếu code làm `INSERT order` rồi mới `nats.Publish(order.created)`, pod chết đúng giữa hai lệnh → có đơn mà không ai biết. Cách đúng: **ghi event vào bảng `outbox` trong cùng transaction với đơn hàng**, rồi một relay đọc `outbox`, publish lên NATS, publish xong mới đánh dấu đã gửi.

Outbox đảm bảo **đơn và event không bao giờ lệch nhau** (đơn tồn tại ⇔ event chắc chắn sẽ được gửi) — nhưng việc _gửi_ là **ít nhất một lần**, không phải đúng một lần: relay chết sau khi publish nhưng trước khi đánh dấu → lần chạy sau publish lại. Ba chi tiết:

- Đặt header `Nats-Msg-Id = event_id` → JetStream tự bỏ bản trùng trong cửa sổ dedup của nó. Consumer vẫn phải tự chống trùng (§5.3), vì bản trùng có thể tới sau khi cửa sổ đã qua.
- **Chỉ một relay chạy tại một thời điểm** (bầu leader bằng Postgres advisory lock). Hai relay song song với `SKIP LOCKED` có thể publish `order.cancelled` _trước_ `order.created` của cùng một đơn. Một relay là đủ nhanh cho quy mô này; nếu không đủ thì chia theo `order_id` để giữ thứ tự trong từng đơn.
  - Advisory lock theo session **phải giữ trên một kết nối riêng, không trả về pool** — trả kết nối về pool là mất khoá mà không biết, và hai relay cùng chạy.
  - Relay đọc theo **`WHERE sent_at IS NULL ORDER BY id`**, không theo "id lớn nhất đã gửi". Transaction ghi outbox commit không theo thứ tự id — đọc theo mốc id sẽ **bỏ sót vĩnh viễn** dòng có id nhỏ nhưng commit muộn.
- **Consumer không được dựa vào thứ tự event tới.** Một relay giữ thứ tự lúc _gửi_, nhưng redelivery, nak, hay consumer xử lý song song đều có thể làm event tới _sai thứ tự_. Consumer xử lý theo state machine: event không hợp lệ với trạng thái hiện tại (ví dụ `order.cancelled` tới trước `order.created`) thì ghi lại/để xử lý sau, không làm hỏng trạng thái.
- Job dọn các dòng outbox đã gửi quá vài ngày, không thì bảng phình mãi.

### 5.5. Bảo vệ giá (thực thi `frontend-plan.md` §2.3)

Giá được tính lại từ `catalog` ở hai thời điểm: **khi thêm vào giỏ** (do `cart` làm) và **khi đặt hàng** (do `order` làm). Lệch với giá client gửi → lỗi `PRICE_CHANGED` kèm `details: { old_price, new_price }`, không âm thầm tính theo giá mới.

Lưu ý: **giỏ hàng khách vãng lai** nằm trong `localStorage` nên không đi qua `cart` lúc thêm — giá chỉ được kiểm lại khi gộp giỏ (§5.7) hoặc khi checkout. Kiểm tra lúc checkout mới là lớp bảo vệ bắt buộc; kiểm tra lúc thêm giỏ chỉ để trải nghiệm tốt hơn.

### 5.6. Thanh toán

- **COD** (phổ biến nhất ở Việt Nam) — không qua cổng; đơn được xác nhận ngay để đi giao, nhưng payment ở trạng thái **`PENDING_COD`** cho tới khi nhà vận chuyển thu tiền và đối soát xong (`payment.cod_collected`). Rủi ro nằm ở khâu giao hàng (bom hàng — §5.9).
- **VNPay / MoMo / ZaloPay** — cổng redirect người dùng đi, rồi **gọi callback (IPN) về server**. Các việc bắt buộc với callback:
  - **Kiểm tra chữ ký** — không tin request tự xưng từ cổng.
  - **Kiểm tra số tiền và mã đơn**, không chỉ chữ ký: `vnp_Amount` phải bằng đúng tổng tiền của đơn × 100 (VNPay tính theo đơn vị nhỏ hơn), mã đơn phải là đơn đang `PENDING_PAYMENT`. Chữ ký đúng chỉ chứng minh request đến từ cổng, không chứng minh khách đã trả đủ tiền cho đúng đơn.
  - **Idempotent** — cổng gửi lại callback nhiều lần. Chống trùng **chỉ tính callback có chữ ký hợp lệ**: nếu tính cả callback giả, kẻ gian (thấy được mã giao dịch trên URL quay về) gửi trước một callback giả là callback thật bị bỏ qua như "bản trùng".
  - **Tiền về cho một lần thử đã bị thay thế** (callback trễ của lần thử 1 tới sau khi khách đã mở lần thử 2): ghi nhận là `SUCCEEDED_ORPHAN` và **tự động hoàn tiền** — mỗi đơn tối đa một giao dịch được tính là tiền của đơn (DB chặn bằng unique index, `database-design.md` §6.1).
  - **Cập nhật giao dịch + ghi `payment.succeeded` vào outbox trong cùng một transaction, rồi mới trả lời cổng** theo đúng định dạng họ yêu cầu (VNPay đòi JSON có `RspCode`). Trả lời "đã nhận" trước khi ghi xong là mất giao dịch nếu process chết đúng lúc đó.
  - **Hỏi lại cổng khi nghi ngờ** (API tra cứu giao dịch, ví dụ `querydr` của VNPay) — ví dụ callback về quá muộn, hoặc trạng thái mâu thuẫn.
  - **Đối soát định kỳ** — job hằng ngày so giao dịch của mình với báo cáo của cổng, vì callback có thể mất.
  - Đường dẫn webhook **không bị chặn bởi rate limit theo IP ở Envoy, bot protection hay WAF của Cloudflare** (§6.2) — cổng gửi dồn nhiều callback từ vài IP cố định, bị chặn là mất xác nhận thanh toán.
- **Không bao giờ lưu số thẻ.** Để cổng giữ; nhờ vậy không phải gánh chuẩn PCI DSS.

### 5.7. Gộp giỏ hàng khách vãng lai khi đăng nhập

Frontend đã có guest cart trong `localStorage` (`lib/cart-store.ts`). Khi đăng nhập: frontend gửi guest cart lên bằng mutation `mergeCart` → `cart` gộp theo `sku_id` (cộng số lượng, chặn trên theo tồn kho) → trả về giỏ đã gộp → frontend xoá `localStorage`. Đây là việc của frontend bước 3.4.

⚠️ "Cộng số lượng" tự nó **không idempotent** — gửi lại cùng một lần gộp (mạng chập chờn, hai tab cùng đăng nhập) là cộng hai lần. Vì vậy guest cart có một **`guestCartId`** (UUID sinh ở client, lưu cùng giỏ trong `localStorage`) gửi kèm `mergeCart`; `cart` ghi lại các `guestCartId` đã gộp **trong cùng transaction với việc gộp**, gặp lại id đã gộp thì chỉ trả giỏ hiện tại.

### 5.8. Thu thập hành vi người dùng cho hệ thống gợi ý (AI bên ngoài)

**Phạm vi**: chỉ **thu thập** thao tác của người dùng và **chuyển đi** cho service AI (recommendation) của bên khác. Mô hình AI, việc huấn luyện, và API trả gợi ý **không thuộc hệ thống này**. Ranh giới trách nhiệm: ta chịu trách nhiệm tới lúc event được **giao thành công** cho bên AI.

```
Browser / app ── POST /api/v1/events (gom lô) ──► Envoy ──► backend/services/tracking ──► Kafka: user-behavior.v1
backend/services/order, payment ── NATS (order.confirmed, ...) ──► backend/services/tracking ──► Kafka: commerce-events.v1
backend/services/user ── NATS (user.deleted, consent.changed) ──► backend/services/tracking ──► Kafka: user-privacy.v1
                                                                                     │
                            forwarder (consumer group trong tracking) ◄──────────────┘
                                   │  kết nối đi RA (không mở port nào vào hệ thống)
                                   ▼
                          service AI của bên khác (API HTTPS / Kafka của họ — chốt với bên AI, §13)
```

#### Vì sao Kafka cho luồng này (NATS vẫn giữ cho event nghiệp vụ)

Hai loại event có nhu cầu khác nhau, nên dùng hai hệ thống, mỗi cái một việc:

|                  | Event nghiệp vụ nội bộ (NATS JetStream, §3.1) | Luồng hành vi cho AI (Kafka)                                                                                     |
| ---------------- | --------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| Khối lượng       | Nhỏ (vài nghìn đơn/ngày)                      | **Lớn nhất hệ thống** — hàng chục triệu event/ngày                                                               |
| Bên đọc          | Service của mình                              | **Hệ thống của bên khác**                                                                                        |
| Đọc lại (replay) | Hiếm                                          | **Thường xuyên** — bên AI huấn luyện lại mô hình, sửa lỗi pipeline của họ thì cần đọc lại dữ liệu mấy ngày trước |
| Thứ tự           | Theo từng đơn                                 | **Theo từng người dùng** (chuỗi hành vi trong một phiên là dữ liệu quan trọng nhất cho gợi ý)                    |
| Hệ sinh thái     | —                                             | Kafka là "ngôn ngữ chung" của đội data/AI: Kafka Connect, Flink, Spark đều đọc trực tiếp                         |

Kafka lưu dữ liệu dạng **log chỉ ghi thêm, chia partition, giữ theo thời gian** — đúng hình dạng của bài toán này. NATS JetStream làm được một phần, nhưng bắt bên AI tích hợp với NATS là đẩy chi phí sang họ.

#### Event thu thập

| Nguồn                 | Event                                                                                                                                                                                               | Ghi chú                                                                                                                                                      |
| --------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Client** (web, app) | `page_view`, `product_impression` (sản phẩm hiện trong danh sách, kèm vị trí), `product_view`, `product_click`, `search` (từ khoá, số kết quả), `add_to_cart`, `remove_from_cart`, `begin_checkout` | Hành vi duyệt — chỉ client mới thấy                                                                                                                          |
| **Client**            | `recommendation_shown`, `recommendation_clicked` (kèm `recommendation_id` do bên AI trả về)                                                                                                         | Để bên AI đo được gợi ý của họ có hiệu quả không — thiếu cặp này thì họ không cải thiện được mô hình                                                         |
| **Server** (từ NATS)  | `order_confirmed` (sản phẩm, số lượng, giá), `order_cancelled`                                                                                                                                      | **Mua hàng lấy từ server, không lấy từ client**: trình chặn quảng cáo làm rơi event phía client, và client có thể bị làm giả — sự thật về tiền nằm ở `order` |
| **Server**            | `identify` (gắn `anonymous_id` với user khi đăng nhập), `user_deleted`, `consent_changed`                                                                                                           | Nối lịch sử trước và sau đăng nhập; lan truyền quyền xoá dữ liệu (§6.3)                                                                                      |

Mỗi event có phần bọc chung: `event_id` (UUIDv7 — bên AI dùng để chống trùng), `event_type`, `schema_version`, `occurred_at` (giờ client) + `received_at` (giờ server — tin được hơn), `anonymous_id`, `user_id` (đã ẩn danh hoá, xem dưới), `session_id`, `locale`, `platform` (`web`/`ios`/`android`), `app_version`, và phần `properties` riêng theo loại.

**Contract**: schema ở `backend/libs/events/analytics/v1/` (mặc định Protobuf, cùng `buf breaking` như các contract khác — §3.2). Định dạng gửi đi cuối cùng (Protobuf hay JSON) chốt với bên AI (§13); schema file là contract dù chọn định dạng nào.

#### Nhận event: `backend/services/tracking`

Một service riêng, **không** nhét vào `gateway`:

- **Cô lập**: đây là luồng nhiều request nhất hệ thống; tách riêng để lũ event không tranh CPU với luồng đặt hàng. Envoy route thẳng `/api/v1/events` → `tracking`.
- **REST, không GraphQL** (§3.1): trình duyệt gửi bằng `navigator.sendBeacon` khi người dùng rời trang — API này chỉ gửi được `POST` đơn giản. Client **gom lô** (ví dụ tối đa 50 event hoặc 5 giây) rồi gửi một lần.
- **Trả `202 Accepted` ngay**, không chờ Kafka xác nhận.
- **Validate**: đúng schema, lô tối đa 50 event / 64 KB, `occurred_at` không lệch quá xa giờ server. Event sai bị loại và **đếm lại** (metric), không làm hỏng cả lô.
- **Rate limit theo `anonymous_id`** và loại bot hiển nhiên (user-agent) — chống bơm event giả làm lệch mô hình của bên AI.
- **`anonymous_id` sinh ở phía client** (JavaScript lưu cookie first-party / bộ nhớ app), **không set qua header `Set-Cookie` của trang HTML** — trang công khai có `Set-Cookie` là mất cache CDN (§9.1).
- **Mỗi lô mang cờ consent** hiện tại của client; lô không có consent cá nhân hoá bị bỏ ngay ở đây (chặn sớm, xem thêm phần consent bên dưới).
- **Chỉ gửi thật khi đã có hợp đồng**: ở production, forwarder dùng **sink giả** (chỉ đếm, không gửi ra ngoài) cho tới khi hợp đồng xử lý dữ liệu với bên AI được ký (§13) — code, test và luồng dữ liệu vẫn làm đủ ở B8, chỉ việc _gửi ra ngoài_ là chưa bật.

#### Không bao giờ làm chậm việc mua hàng

Thu thập hành vi là **việc phụ**: mất vài event thì chấp nhận được, còn làm chậm hay hỏng checkout thì không.

- `tracking` **fail-open**: Kafka chậm hoặc chết → giữ event trong bộ đệm có giới hạn, đầy thì **bỏ và đếm** (metric `events_dropped`), không bao giờ chặn request.
- Producer Kafka (thư viện `franz-go`): bật **idempotent producer**, `acks=all`, nén `zstd`, gom lô vài mili-giây.
- Giao hàng **ít nhất một lần** (at-least-once): `event_id` cho phép bên AI bỏ bản trùng. Forwarder **chỉ commit offset sau khi bên AI xác nhận đã nhận** — bên AI chết vài giờ thì event dồn lại trong Kafka, hồi phục thì gửi tiếp, không mất.
- Message không gửi được sau N lần (ví dụ bên AI từ chối vì sai định dạng) → topic **dead-letter** `user-behavior.dlq`, luồng chính chạy tiếp.
- Theo dõi **consumer lag** (event đã vào Kafka nhưng chưa giao cho bên AI) — đây là chỉ số chính của cả luồng.

#### Dữ liệu cá nhân — ràng buộc cứng

Đây là dữ liệu hành vi của **mẹ và bé**, gửi sang **một bên thứ ba**. Theo luật dữ liệu cá nhân Việt Nam (§6.3), tối thiểu:

- **Có đồng ý (consent) riêng cho cá nhân hoá/gợi ý.** Người dùng không đồng ý → event của họ **không rời hệ thống** (có thể giữ số liệu tổng hợp ẩn danh cho thống kê nội bộ).
  - **Consent được kiểm ở hai chỗ**: lúc nhận (cờ consent trong lô, ở trên) **và lúc gửi ra ngoài** ở forwarder. Chỉ kiểm lúc nhận là chưa đủ: người dùng rút consent trong khi event cũ của họ còn nằm chờ trong Kafka (bên AI chết vài giờ → event dồn lại) thì những event đó vẫn bị gửi đi.
  - `tracking` không có DB, nên trạng thái consent hiện tại nằm trong **topic Kafka dạng compacted `user-consent.v1`** (Kafka chỉ giữ bản ghi mới nhất cho mỗi khoá — khoá là `anonymous_id` hoặc mã ẩn danh của user). Nguồn: `consent.changed` từ `user` (người đã đăng nhập) và cờ consent trong lô (khách vãng lai). Forwarder đọc hết topic này vào một bảng trong RAM lúc khởi động (vài chục MB), cập nhật liên tục, và **tra bảng trước mỗi lần gửi**.
  - Event `identify` (nối lịch sử khách vãng lai với tài khoản) cũng cần consent — nó chính là thứ biến dữ liệu ẩn danh thành dữ liệu gắn với một người.
- **Không gửi dữ liệu định danh**: không tên, số điện thoại, email, địa chỉ. `user_id` được **ẩn danh hoá bằng HMAC** (khoá bí mật do mình giữ) trước khi ra ngoài — bên AI có một mã ổn định cho mỗi người để gợi ý, nhưng không đảo ngược được ra user thật.
- **Dữ liệu về bé** (tháng tuổi): chỉ gửi dạng khoảng thô (ví dụ "6–12 tháng") và chỉ khi người dùng đồng ý và bên AI thật sự cần.
- **Quyền xoá lan truyền sang bên AI**: xoá tài khoản → event `user_deleted` đi qua topic `user-privacy.v1`; bên AI có nghĩa vụ xoá theo.
- **Hợp đồng xử lý dữ liệu** với bên AI (họ là bên xử lý dữ liệu nhận uỷ quyền) — việc pháp lý, cần có trước khi bật luồng này ở production.

#### Khối lượng và tài nguyên

| Đại lượng             | Ước lượng (dựa trên §0)                                            |
| --------------------- | ------------------------------------------------------------------ |
| Event/ngày            | 1,8 triệu lượt xem trang × ~5–10 event/trang ≈ **10–20 triệu**     |
| Trung bình / cao điểm | ~120–230 event/giây / ~2.000 event/giây                            |
| **Flash sale**        | ~1.000 trang/giây (§0) × 5–10 event/trang ≈ **~10.000 event/giây** |
| Dung lượng            | ~0,5–1 KB/event → 10–20 GB/ngày thô, ~3–6 GB/ngày sau nén          |
| Giữ 7 ngày            | **~20–40 GB đĩa**                                                  |

**Mục tiêu thiết kế là 10.000 event/giây** (mức flash sale), không phải mức cao điểm thường. Kèm một **van xả khi quá tải**: khi bộ đệm của `tracking` vượt ngưỡng, **lấy mẫu `product_impression`** (event nhiều nhất và ít giá trị nhất khi đứng riêng — ví dụ giữ 1/5) trước khi phải bỏ bất kỳ event nào khác; tỉ lệ lấy mẫu được ghi vào event để bên AI tính bù. Event mua hàng lấy từ server (NATS) không bao giờ bị lấy mẫu.

Một broker Kafka xử lý mức này dư sức. Để tiết kiệm tài nguyên:

- **Kafka chế độ KRaft** (từ Kafka 4.0 không còn ZooKeeper), **một broker kiêm controller** ở giai đoạn Docker, heap JVM ~512 MB–1 GB → **~1–1,5 GB RAM**.
- Topic: 6 partition (cho phép tăng số consumer sau này), khoá partition = `anonymous_id` (giữ thứ tự theo người dùng), giữ 7 ngày (`user-privacy.v1` giữ lâu hơn, ví dụ 30 ngày, để chắc bên AI nhận được yêu cầu xoá). **Giới hạn cả theo dung lượng** (`retention.bytes`), không chỉ theo thời gian — một đợt tăng đột biến không được phép làm đầy ổ đĩa chung (§9.1).
- ⚠️ **Một broker = replication factor 1**: đĩa của broker hỏng là mất event chưa giao. Chấp nhận được vì đây không phải dữ liệu tiền; giao cho bên AI càng nhanh thì cửa sổ rủi ro càng nhỏ. Khi lên k8s: 3 broker, replication factor 3 (§9.5).
- Chỉ bật Kafka từ giai đoạn B8 — trước đó không chạy, kể cả trên máy dev.

### 5.9. Vòng đời đơn hàng và thanh toán

Đơn không dừng ở "đã xác nhận". Ở Việt Nam, COD chiếm phần lớn và khách từ chối nhận hàng ("bom hàng") hay giao thất bại là chuyện hằng ngày — thiết kế thiếu các trạng thái này thì hàng bị trả về không bao giờ quay lại kho và tiền COD không bao giờ được đối soát. **Thiết kế đầy đủ ngay từ đầu (trong plan); phần code sau B7** (khi `payment` đã có).

**Đơn hàng (`order`)**:

```
PENDING_PAYMENT ──payment.succeeded / COD──► CONFIRMED ──► SHIPPED ──► DELIVERED ──(khách trả hàng)──► RETURN_REQUESTED ──► RETURNED
      │                                          │             │                                                        │
      │ payment.failed / quá hạn                  │ huỷ trước   │ DELIVERY_FAILED (bom hàng, không liên lạc được)        ▼
      ▼                                          ▼ khi giao    ▼                                                  catalog.Restock
  CANCELLED ◄────────────────────────────────── CANCELLED   RETURNING_TO_SENDER ──► RETURNED ──► catalog.Restock
                                                 (online đã trả tiền → payment hoàn tiền)
```

| Chuyển trạng thái                       | Nguồn                                                                          | Hệ quả                                                                                                                                                                                                           |
| --------------------------------------- | ------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| → CONFIRMED                             | `payment.succeeded` (online), tạo đơn COD, hoặc đơn `ZERO_TOTAL` (tổng 0 đồng) | `catalog.Commit` (§5.1, phân bổ lô FEFO); `cart` xoá giỏ (chưa xây, xem §2)                                                                                                                                                         |
| → SHIPPED / DELIVERED / DELIVERY_FAILED | **Webhook trạng thái của nhà vận chuyển** (GHN/GHTK) + job hỏi lại định kỳ     | Nhà vận chuyển là nguồn sự thật về giao hàng. Webhook cũng cần chữ ký/idempotent như IPN thanh toán                                                                                                              |
| → RETURNED                              | Nhà vận chuyển báo hàng đã về kho                                              | **`catalog.Restock(order_id)`** — idempotent theo `order_id`, cộng lại `on_hand` vào **đúng lô đã xuất** (lô đã hết hạn thì huỷ, không nhập lại); thu hồi điểm đã tích (hạ về 0 nếu khách đã tiêu, ghi `ADJUST`) |
| → CANCELLED sau khi đã trả tiền online  | Admin huỷ, hoặc `RESERVATION_EXPIRED` mà hết hàng (§5.1)                       | `payment` hoàn tiền qua API của cổng                                                                                                                                                                             |

**Thanh toán (`payment`)**:

| Trạng thái         | Nghĩa                                                                                    |
| ------------------ | ---------------------------------------------------------------------------------------- |
| `PENDING`          | Đã tạo link thanh toán online, chưa có callback                                          |
| `SUCCEEDED`        | Cổng xác nhận đã nhận đủ tiền (đã kiểm số tiền — §5.6)                                   |
| `FAILED`           | Cổng báo thất bại                                                                        |
| `EXPIRED`          | Quá hạn thanh toán ở cổng (10 phút) mà không có callback thành công                      |
| `SUCCEEDED_ORPHAN` | Tiền về cho một lần thử đã bị thay thế (§5.6) — không tính là tiền của đơn, tự động hoàn |
| `PENDING_COD`      | Đơn COD — **chưa có tiền**                                                               |
| `COD_COLLECTED`    | Nhà vận chuyển đã thu và **đối soát xong** (từ file/API đối soát COD của nhà vận chuyển) |
| `COD_FAILED`       | Giao thất bại, không thu được                                                            |

**Hoàn tiền** không phải một trạng thái của giao dịch mà là các bản ghi riêng (`refunds`: `PENDING` → `SUCCEEDED`/`FAILED`), cộng dồn vào `payments.refunded_total` — DB bảo đảm tổng hoàn không vượt số đã trả (`database-design.md` §6.1). Đơn `ZERO_TOTAL` không có giao dịch thanh toán.

**Đối soát COD** là job định kỳ so danh sách đơn `DELIVERED` với báo cáo tiền thu hộ của nhà vận chuyển: đơn đã giao mà quá N ngày chưa có trong báo cáo → cảnh báo. Đây là chỗ tiền thật bị thất thoát nếu không ai nhìn.

---

## 6. Xác thực & bảo mật

### 6.1. Token

- `user` cấp **access token JWT ký bất đối xứng (EdDSA/Ed25519), sống 15 phút** (`iss=user`, `aud=public`), và công bố public key qua endpoint JWKS (cổng API nội bộ của `user`, `/.well-known/jwks.json`). `gateway` **tự kiểm tra chữ ký bằng public key** (tải nền, giữ trong bộ nhớ) — không phải gọi `user` cho mỗi request. Đã làm ở B4.2 (cách xoay khoá, giới hạn: `backend-steps.md` B4.2).
- **Token nhân viên** (B4.6b): cũng EdDSA nhưng **bộ khoá riêng** (`USER_ADMIN_JWT_KEYS_FILE`, JWKS ở `/.well-known/admin-jwks.json` trên cổng nội bộ), `aud=admin`, claim `roles`, **sống 5 phút**; kiểm tra chung một đường (`authn`: audience là tham số), nên token khách và token nhân viên không thay thế được cho nhau. Đăng nhập bằng **passkey khám phá được (discoverable), UV bắt buộc ở server** (cờ UV bị kiểm ở mỗi lần đăng nhập, bộ đếm lùi hoặc cảnh báo clone thì từ chối). **Phiên quản trị nằm ở cache** (`admin:session:*`, rảnh 30 phút, tối đa 8 giờ), mỗi refresh kiểm lại Postgres: thu hồi vai trò có hiệu lực trong ≤ 5 phút (+ leeway). Đăng ký passkey cần **mã dùng một lần từ lệnh vận hành** (`-enroll-passkey`, 15 phút) **và OTP gửi tới số của chính tài khoản đó**. Thu hồi vai trò cuối cùng xoá passkey. **Quản lý nhân viên** (B4.6c): ADMIN cấp/thu hồi vai trò và cấp mã đăng ký passkey qua `staff-api`; gateway chỉ chuyển token (`X-Staff-Token`), `user` kiểm lại ADMIN **trong Postgres** và phiên còn sống ở mỗi lần gọi (không tin claim `roles`), API không bỏ được ADMIN cuối (CLI được), mọi thay đổi nhân viên cần đăng nhập passkey trong 15 phút gần nhất.
- **Gọi API quản trị của service khác** (B4.7a, mẫu cho `order`/`content` về sau): ba lớp, mỗi lớp tự đứng được. (1) `gateway`: `RequireStaff` (token `aud=admin` hợp lệ trong cookie) rồi **hỏi `user.AuthorizeStaff`** — phiên còn sống, tài khoản ACTIVE và **mọi vai trò trong token còn trong DB** (không có luật "đăng nhập gần đây": luật đó chỉ dành cho đổi nhân viên) — nên thu hồi vai trò hay đăng xuất có hiệu lực **ngay** cho API catalog, không chờ token 5 phút hết hạn (một lời gọi `user` mỗi request quản trị; lưu lượng quản trị nhỏ; client `user` riêng, bulkhead 5). (2) `catalog` **tự kiểm** `X-Staff-Token` bằng JWKS quản trị (`CATALOG_USER_ADMIN_JWKS_URL`, `aud=admin`) và tự quyết "cần ADMIN" từ claim `roles` đã ký (`authn.VerifyStaff` trả `Claims{UserID, SID, Roles}`; `Verify` giữ nguyên cho đường khách) — gateway bị chiếm cũng không bịa được người thực hiện, và tài khoản trong nhật ký kiểm toán là tài khoản trong token chứ không phải trường của message. Chưa tải được JWKS thì RPC quản trị trả UNAVAILABLE (gateway 503), `/readyz` và đường đọc công khai không phụ thuộc nó. (3) service token + allow-list: `CatalogAdminService` chỉ `gateway` gọi được. Hiện chỉ ADMIN được ghi catalog; `content` (B8.1 PR2) làm đúng ba lớp này với `authn.RequireRole(v, "CONTENT_EDITOR")` (ADMIN không tự viết bài được: phải được cấp thêm vai trò đó), SUPPORT dành cho đơn hàng.
- **Refresh token** sống 7 ngày (đăng nhập hết hạn tuyệt đối sau 1 tuần, phải nhập OTP lại; đổi từ 30 ngày ngày 2026-12-07), lưu **dạng hash** trong DB của `user`, **xoay vòng** mỗi lần dùng (dùng lại refresh token cũ = dấu hiệu bị đánh cắp → thu hồi cả họ token). **Không có cửa sổ ân hạn** — dùng lại token cũ, dù chỉ sau một giây, luôn là tín hiệu tấn công.
  - Vì sao bỏ cửa sổ ân hạn: cách "trong 10–30 giây, dùng lại token cũ thì trả về đúng token mới" có hai lỗi. (1) Token chỉ lưu dạng hash thì server **không thể trả lại** token mới — muốn trả lại thì phải lưu token mới ở dạng đọc được. (2) Kẻ trộm được token cũ và dùng nó trong cửa sổ đó sẽ **nhận được token mới hợp lệ** mà bộ phát hiện dùng lại không bao giờ kêu — chiếm trọn phiên.
  - Bài toán "mở 3 tab, cả 3 cùng refresh" được giải **ở phía client**: chỉ một lần refresh chạy tại một thời điểm cho cả trình duyệt (**Web Locks API** — `navigator.locks.request('auth-refresh', ...)`; tab khác chờ khoá rồi dùng token vừa được làm mới, báo cho nhau qua `BroadcastChannel`). App mobile làm tương tự trong process của nó.
  - Cookie refresh chỉ gửi kèm đường dẫn `Path=/api/v1/auth` (chung cho `refresh` và `logout`, đều cần nó; cookie xoá phải trùng `Path` này) — không đi theo mọi request. `SameSite=Strict`.
  - ⚠️ **Hệ quả: chỉ trình duyệt refresh được, SSR thì không.** Cookie có `Path` hẹp (`/api/v1/auth`) nên request trang (`/vi/...`) không mang theo nó, và mọi `/api/*` đều do Envoy chuyển tới `gateway`, không tới Next.js — `proxy.ts` hay Route Handler đều không bao giờ thấy refresh token. Vì vậy: SSR của trang cần đăng nhập (tài khoản, checkout) gặp access token hết hạn thì **render phần khung không cần dữ liệu cá nhân**, phía client gọi `/api/v1/auth/refresh` (qua khoá ở trên) rồi tải phần dữ liệu cá nhân. Trang công khai không bị ảnh hưởng vì không cần đăng nhập.
- Web: token nằm trong **cookie `httpOnly`, `Secure`, `SameSite=Lax`** — JavaScript không đọc được nên XSS không lấy trộm được. Tên cookie có tiền tố **`__Host-`** (cookie access) và **`__Secure-`** (cookie refresh, vì nó cần `Path` hẹp mà `__Host-` bắt buộc `Path=/`) — trình duyệt không cho subdomain ghi đè cookie `__Host-`.
- **CSRF — hai lớp chính** (B4.4), vì `SameSite=Lax` chặn phần lớn tấn công từ site khác nhưng **không chặn request từ một subdomain cùng site bị chiếm quyền**, và subdomain đó còn **tự đặt được cookie cho domain cha** (cookie tossing) — nên double-submit kiểu thường (so cookie với header) bị lách bằng cách đặt sẵn cả hai:
  1. **Token CSRF có chữ ký**: `HMAC(khoá server, session_id + nonce)`, server kiểm chữ ký và kiểm nó thuộc đúng phiên hiện tại — kẻ gian tự đặt cookie được nhưng không tự tạo được token hợp lệ.
  2. **Cookie CSRF `__Host-csrf`** chỉ là **kênh chuyển** token cho script (không HttpOnly), không phải bảo vệ: subdomain không ghi đè được cookie `__Host-`, nhưng cái đáng tin là chữ ký HMAC gắn với `sid` (claim trong access token HttpOnly, = family refresh token). Header `X-CSRF-Token` phải bằng cookie (kiểm rẻ thêm).
  3. **`Sec-Fetch-Site`** phải là `same-origin` khi trình duyệt có gửi. **Không kiểm `Origin`** (đã cắt ở B4.4: `Sec-Fetch-Site` phủ trình duyệt hiện đại, danh sách origin sau Envoy dễ cấu hình sai). Request Bearer (mobile) không cần CSRF. Refresh/logout không đòi token (access token hết hạn thì không có `sid`), chỉ `Sec-Fetch-Site` + JSON `{}` + cookie `SameSite=Strict`.
- Đăng nhập: **số điện thoại + OTP** là chính (thói quen người Việt), mật khẩu là phụ. Mật khẩu băm bằng **argon2id**. OTP có giới hạn số lần thử và hết hạn sau vài phút. OTP lưu dạng **HMAC có khoá bí mật** (theo số điện thoại + mã yêu cầu), không phải hash thường — mã 6 số chỉ có 10⁶ khả năng, ai đọc được bảng là dò ngược hash thường ngay lập tức.
- **Giữa các service**: **token service ngắn hạn** (60 giây, `iss` = service gọi, `aud` = service nhận, ký bằng khoá riêng của từng service gọi) chứng minh "lời gọi này đến từ `gateway`/`order`", cộng một allow-list trong code "ai được gọi RPC nào" (mặc định chặn); interceptor trong `backend/libs/go-common/authn` kiểm cả hai (B4.2). **JWT của người dùng** được truyền xuống service để service tự kiểm quyền theo đối tượng (B4.5a, **đã làm cho `user`**): gateway giữ token truy cập **đã kiểm** và gắn header `X-User-Token` chỉ cho các RPC cần người dùng; `user` kiểm lại bằng chính khoá công khai của mình (không tải JWKS) rồi lấy `sub` — RPC không có trường `user_id`, nên người gọi không thể chỉ định người khác. Service khác (`order`, `cart`…) làm cùng cách khi tới lượt. Không có nó thì bất kỳ container nào vào được mạng nội bộ đều gọi được `catalog.Reserve` hay RPC quản trị của `user`. Kết hợp với chia mạng Docker (§9.1). mTLS giữa service để tới k8s.

Tự xây auth trong `user` (thay vì Keycloak/Zitadel) là **lựa chọn có chủ đích để học** — nhưng phải dùng thư viện chuẩn cho phần mật mã (`golang-jwt/jwt`, `golang.org/x/crypto/argon2`), không tự chế thuật toán.

### 6.2. Rate limit hai tầng + bảo vệ ở `gateway`

Theo đúng mô hình API gateway hai tầng (§1): việc chung đẩy xuống tầng có sẵn, gateway tự viết chỉ giữ phần cần hiểu nghiệp vụ.

| Tầng                                          | Chặn cái gì                                                                                                                                                                    | Công cụ                                                                                                                                                                                                                                                                                  |
| --------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Cloudflare** (tuỳ chọn)                     | Lũ request rõ ràng từ một IP, trước khi vào tới máy chủ                                                                                                                        | Rate Limiting Rule (gói miễn phí giới hạn số rule — dành cho đường dẫn nhạy cảm nhất như `/api/v1/auth/*`)                                                                                                                                                                               |
| **Envoy** — **rate limit thô theo IP**        | Mọi request vào hệ thống (trang và `/api/*`) vượt ngưỡng chung theo IP. **Ngưỡng đặt rộng** (xem lưu ý CGNAT bên dưới); đường dẫn webhook (`/api/v1/webhooks/*`) **được miễn** | Filter `local_ratelimit` có sẵn, đếm theo IP thật lấy từ header `CF-Connecting-IP` (§6.4). Envoy chỉ nhận traffic từ `cloudflared` (mạng `edge`, §9.1) nên header này tin được. Không phải viết code nào. Chỉ có một bản Envoy nên giới hạn "cục bộ" này cũng chính là giới hạn toàn cục |
| **`gateway`** — **rate limit hiểu nghiệp vụ** | Theo **user**, theo **tên operation GraphQL** (`createOrder` chặt, `product` lỏng — có được nhờ trusted documents, §3.4), và **ngân sách gửi OTP**                             | Token bucket trong cache (§4.4)                                                                                                                                                                                                                                                          |

Vì sao tách: lũ request bị chặn ở Envoy **trước khi chạm tới code Go**, nên gateway không tốn CPU cho nó, và phần tự viết nhỏ đi. Còn những giới hạn cần biết "đây là user nào, đang làm thao tác gì" thì Envoy không biết được — phải ở gateway.

Các lưu ý:

- ⚠️ **Nhiều người dùng thật chung một IP.** Nhà mạng di động Việt Nam (Viettel, Vinaphone, Mobifone) đặt rất nhiều thuê bao sau cùng một IP công khai (CGNAT). Ngưỡng theo IP chỉnh cho "chặn kẻ xấu" sẽ chặn nhầm cả nghìn người thật — đúng vào lúc flash sale. Vì vậy **giới hạn theo IP ở Envoy chỉ để chặn lũ hiển nhiên (đặt rộng)**; giới hạn thật sự chặt là **theo user/phiên ở gateway**.
- **Load test cần đường tắt có kiểm soát**: k6 chạy từ một máy sẽ bị chính giới hạn theo IP chặn. **Không có đường tắt**: mỗi VU của k6 gửi một `CF-Connecting-IP` riêng (dải `198.18.0.0/15`, dải benchmark RFC 2544) nên mọi giới hạn — Envoy, gateway, OTP — vẫn bật như với khách thật (B11, `infra/loadtest/`). k6 chỉ chạy trong profile `loadtest` của dev, không bao giờ ở production: khi cloudflared vào mạng `edge`, bất cứ thứ gì khác ở đó đều giả được `CF-Connecting-IP`.
- ⚠️ **Kiểm lại khả năng của `local_ratelimit`** với bản Envoy đang pin: bộ đếm riêng cho **từng IP** (tự tạo theo IP gặp phải) không phải lúc nào cũng có sẵn — bản cũ chỉ đếm theo các descriptor khai báo tĩnh. Nếu bản đang dùng không hỗ trợ, dùng rate limit của Cloudflare cho tầng này.
- ⚠️ **"IP" là IP nào?** Request SSR từ storefront tới gateway đi thẳng qua mạng nội bộ, không qua Envoy — nhưng request _trang_ gốc của người dùng đã qua Envoy và bị giới hạn ở đó rồi. Ở gateway, giới hạn nào còn cần IP (ví dụ gửi OTP theo IP) phải lấy IP thật từ `CF-Connecting-IP`, và **chỉ tin header đó khi request mang kèm một header bí mật dùng chung** do Envoy và storefront đặt (storefront chuyển tiếp IP thật của người dùng) — không nhận diện "nguồn tin cậy" bằng IP container, vì IP container đổi mỗi lần tạo lại. Tin header từ bất kỳ đâu thì ai cũng giả được IP. Lấy IP của kết nối TCP sẽ gộp cả site thành IP của container storefront và chặn tất cả.
- Rate limit `local_ratelimit` của Envoy đếm trong bộ nhớ của chính nó — đúng khi chỉ có một bản Envoy. Khi lên nhiều máy (§9.5) với nhiều bản Envoy, mỗi bản đếm riêng → ngưỡng thực tế nhân lên theo số bản; lúc đó dùng rate limit toàn cục của Envoy (cần thêm một service rate limit dùng chung cache), chuyển phần này sang Cloudflare, hoặc chia ngưỡng tương ứng.
- Rate limiter ở gateway **fail-open** khi cache chết (cho qua, không sập site), riêng **gửi OTP fail-closed** (từ chối) — vì mỗi OTP là tiền SMS thật. OTP còn cần **ngân sách gửi toàn hệ thống** mỗi giờ và CAPTCHA (Cloudflare Turnstile) để chống _SMS pumping_ (kẻ gian dùng form OTP của bạn để gửi hàng loạt SMS tới số trả phí của chúng).

Các bảo vệ khác ở gateway:

- **Validate mọi input**: GraphQL tự kiểm kiểu theo schema; các ràng buộc nghiệp vụ (độ dài, định dạng số điện thoại, số lượng tối đa) kiểm ở service trước khi chạm business logic. Endpoint REST (§3.1) validate body tương tự.
- Giới hạn kích thước body, timeout mọi request.

### 6.3. Dữ liệu cá nhân

Số điện thoại, địa chỉ, và đặc biệt **hồ sơ của bé (trẻ em)** là dữ liệu cá nhân nhạy cảm theo luật Việt Nam (Nghị định 13/2023 và Luật Bảo vệ dữ liệu cá nhân 2025 — bối cảnh pháp lý, ngoài phạm vi dự án, xem ghi chú ở đầu tài liệu). Hệ quả kỹ thuật tối thiểu: có sự đồng ý (consent) lưu kèm thời điểm, người dùng xoá/tải được dữ liệu của mình, không ghi dữ liệu cá nhân ra log, mã hoá backup. Luồng dữ liệu hành vi gửi sang bên AI có thêm ràng buộc riêng (consent cho cá nhân hoá, ẩn danh hoá `user_id`, lan truyền quyền xoá) — xem §5.8.

**"Xoá tài khoản" không có nghĩa là xoá mọi thứ.** Luật kế toán/thuế bắt buộc giữ chứng từ bán hàng (đơn, hoá đơn) nhiều năm (thời hạn cụ thể — §13), và bản ghi consent là bằng chứng pháp lý. Nguyên tắc: **xoá** thứ không có nghĩa vụ giữ; **giữ nhưng cắt liên kết** thứ luật bắt giữ; **không để sót `user_id` ở bất kỳ bảng nào** — sót một chỗ là nối lại được danh tính bằng một phép join. **Bảng quy tắc cho từng bảng của từng service nằm ở một chỗ duy nhất: [`database-design.md`](./database-design.md) §10** — plan này và `backend-steps.md` B4.5 không lặp lại bảng đó để không lệch nhau.

**Chuyển dữ liệu ra nước ngoài**: backup lên object storage ở nước ngoài (B2/R2 — §9.3) và gửi dữ liệu cho bên AI (nếu họ xử lý ở nước ngoài) đều có thể bị coi là **chuyển dữ liệu cá nhân ra nước ngoài** — cần hồ sơ đánh giá tác động theo luật hiện hành (§13).

### 6.4. Cứng hoá Envoy ở biên

Mặc định của Envoy được thiết kế cho môi trường nội bộ, nơi các bên tin nhau (service mesh) — **không được cứng hoá cho traffic từ Internet**. Đặt Envoy làm proxy biên thì phải tự bật đủ các mục dưới đây (theo hướng dẫn "edge proxy best practices" trong tài liệu Envoy). Thiếu mục nào là một lỗ hổng thật; mỗi mục có một bài kiểm tra ở `backend-steps.md` bước B9.3.

| Mục                                       | Thiết lập                                                                                                                                          | Chặn được gì                                                                                                                                            |
| ----------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **IP thật của người dùng**                | Phát hiện IP gốc bằng header tuỳ chỉnh `CF-Connecting-IP` (`original_ip_detection_extensions`), chỉ tin vì Envoy chỉ nhận traffic từ `cloudflared`. Envoy cũng **ghi đè** header này trên **mọi** route, kể cả tới `storefront` (storefront chuyển nguyên IP kèm `X-Edge-Secret` tới gateway), và `storefront` không mở port nào ngoài Envoy: nếu không, khách tự gửi `CF-Connecting-IP` tuỳ ý là tự chọn bucket rate limit | Rate limit và log dùng nhầm IP của `cloudflared` → cả site thành một IP                                                                                 |
| **Timeout đọc header**                    | `request_headers_timeout` (ví dụ 10 giây)                                                                                                          | Slowloris — kẻ tấn công gửi header cực chậm để giữ kết nối và chiếm tài nguyên                                                                          |
| **Timeout nhàn rỗi và cả request**        | `idle_timeout` của kết nối, `stream_idle_timeout`, `request_timeout`                                                                               | Kết nối treo mãi, request không bao giờ kết thúc                                                                                                        |
| **Giới hạn kích thước header**            | `max_request_headers_kb`                                                                                                                           | Header khổng lồ làm tốn RAM                                                                                                                             |
| **Từ chối header có dấu gạch dưới**       | `headers_with_underscores_action: REJECT_REQUEST`                                                                                                  | Kẻ gian dùng `X_Forwarded_For` để lách qua bước kiểm tra của backend đọc `X-Forwarded-For`                                                              |
| **Giới hạn bộ đệm mỗi kết nối**           | `per_connection_buffer_limit_bytes` (ví dụ 32 KiB)                                                                                                 | Một kết nối gửi body rất lớn mà đọc response rất chậm → Envoy phải giữ hết trong RAM                                                                    |
| **Overload manager**                      | Giám sát heap, tự **ngừng nhận request mới** khi RAM gần chạm giới hạn container                                                                   | Envoy bị giết vì OOM giữa lúc tải cao — làm cả site mất kết nối cùng lúc                                                                                |
| **Giới hạn kết nối/request tới upstream** | `circuit_breakers` của từng cluster (`max_connections`, `max_pending_requests`)                                                                    | Lũ request dồn hết vào `gateway` đang chậm, làm nó chết theo                                                                                            |
| **Trang quản trị**                        | Admin chỉ nghe `127.0.0.1`                                                                                                                         | Admin có endpoint xem cấu hình, đổi log, **tắt Envoy** — lộ ra mạng là mất quyền kiểm soát                                                              |
| **Rate limit thô theo IP**                | Filter `local_ratelimit`, descriptor theo IP thật, ngưỡng rộng, miễn cho webhook                                                                   | Lũ request từ một IP (§6.2)                                                                                                                             |
| **Chuẩn hoá đường dẫn**                   | `normalize_path: true`, `merge_slashes: true`, `path_with_escaped_slashes_action: UNESCAPE_AND_REDIRECT` (hoặc `REJECT_REQUEST`)                   | Định tuyến theo tiền tố (`/api/*`, `/api/v1/events`, `/api/v1/webhooks/*`) bị lừa bằng `%2F`, `//`, `..` — ví dụ lọt vào đường dẫn được miễn rate limit |
| **Giới hạn HTTP/2**                       | `max_concurrent_streams`, cửa sổ stream/kết nối, `max_requests_per_connection` hợp lý                                                              | Tấn công kiểu "rapid reset" (mở rồi huỷ stream liên tục) làm Envoy tốn CPU mà không cần nhiều băng thông                                                |

WebSocket (nếu sau này dùng để đẩy trạng thái đơn hàng) phải bật riêng qua `upgrade_configs` và có timeout riêng cho kết nối sống lâu — ghi lại để không quên, chưa cần bây giờ.

---

## 7. Độ tin cậy

| Cơ chế                   | Quy tắc                                                                                                                                                                                                                                                                                                                                                                                                   |
| ------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Timeout**              | Mọi lời gọi ra ngoài (DB, gRPC, HTTP) đều có deadline qua `context`. Không có lời gọi nào được chờ vô hạn                                                                                                                                                                                                                                                                                                 |
| **Retry**                | Chỉ retry thao tác **idempotent**, có backoff + jitter, có giới hạn số lần. Retry thao tác không idempotent = tạo hai đơn                                                                                                                                                                                                                                                                                 |
| **Circuit breaker**      | Ở `gateway` cho từng service phía sau: service phụ chết thì ngắt nhanh, không để request treo dồn lại                                                                                                                                                                                                                                                                                                     |
| **Graceful degradation** | Gợi ý sản phẩm/bài viết liên quan lỗi → trả rỗng, không làm hỏng trang sản phẩm                                                                                                                                                                                                                                                                                                                           |
| **Graceful shutdown**    | Nhận SIGTERM → ngừng nhận request mới, xử lý xong request đang chạy, rồi mới thoát. Với Docker: đặt `stop_grace_period` dài hơn thời gian shutdown (mặc định Docker chỉ chờ 10 giây rồi giết hẳn). Khi lên k8s thêm `preStop` sleep (§9.5). Không có cái này thì mỗi lần deploy làm rơi request đang chạy                                                                                                 |
| **Health probe**         | `/livez` (process còn sống) tách khỏi `/readyz` (đã sẵn sàng nhận traffic — DB kết nối được). Gộp hai cái = k8s khởi động lại pod chỉ vì DB chậm. Với Docker: `healthcheck` dùng `/readyz`, nhưng Docker **không tự restart container `unhealthy`** — service phải tự thoát khi hỏng không hồi phục được                                                                                                  |
| **SLO**                  | Mục tiêu đầu: **99,5%** request thành công (~3,6 giờ lỗi/tháng), p99 < 300 ms cho API đọc. Không đặt 99,9% (~43 phút/tháng) khi chỉ có một máy: riêng khởi động lại để vá hệ điều hành, mất điện hay mất mạng một lần đã có thể vượt. **Thời gian gián đoạn khi deploy cũng tính vào ngân sách lỗi.** Có SLO mới biết khi nào cần scale, khi nào đang ổn; nâng lên 99,9% cùng lúc chuyển nhiều máy (§9.5) |
| **RPO / RTO**            | **RPO ≤ 5 phút** (mất tối đa 5 phút dữ liệu — nhờ WAL archive liên tục, §9.3); **RTO ≤ 4 giờ** (dựng lại toàn bộ trên máy trống — con số được _đo_ trong diễn tập B9.5, không phải đoán)                                                                                                                                                                                                                  |

---

## 8. Observability

**OpenTelemetry là chuẩn duy nhất trong code** — service chỉ nói OTLP, không biết dữ liệu đi về đâu. Không cần OTel Collector ở giữa lúc đầu: VictoriaMetrics và VictoriaLogs **nhận OTLP trực tiếp**. Thêm Collector khi cần lọc/lấy mẫu/định tuyến dữ liệu tập trung — đổi endpoint là xong, code không phải sửa.

| Tín hiệu             | Lưu ở             | Ghi chú                                                                                                          |
| -------------------- | ----------------- | ---------------------------------------------------------------------------------------------------------------- |
| Metrics              | VictoriaMetrics   | Theo dõi **RED** cho mỗi endpoint: **R**ate (req/s), **E**rrors (% lỗi), **D**uration (p50/p95/p99)              |

**Đã làm (B9.0)**: `go-common/telemetry` — `Start` đẩy OTLP mỗi 15 giây tới `<SVC>_OTLP_ENDPOINT` (rỗng = không gửi); `telemetry.HTTP` bọc đúng cái mux của 8 listener API. Metric: `http_server_request_duration_seconds_*` (nhãn `http_route`, `http_response_status_code`, `server_address` = tên service, `rpc_grpc_status_code` đọc từ `grpc-status` vì gRPC trả lỗi bằng HTTP 200), và `graphql_server_errors_total{code}` ở gateway (lỗi GraphQL cũng HTTP 200). Cảnh báo `ServiceErrorsHigh` (>5% lỗi của ta, >0,1 req/s, 10 phút). Theo từng RPC và burn-rate: B10.
| Logs                 | VictoriaLogs      | Log JSON có cấu trúc (`log/slog`) ra stdout, mỗi dòng trong trace được lấy mẫu có `trace_id`. **Không đi qua OTLP**: Docker (log driver `fluentd`, async) → Fluent Bit → VictoriaLogs, để log của Postgres/Envoy/NATS/Vault cũng vào và log đã che dữ liệu tại nguồn (B10.2). Giữ 14 ngày, `user_id`/`order_id`/IP của Envoy nằm trong đó                                      |
| Traces               | Grafana Tempo     | Chưa cần ở ngày đầu — **bật ở giai đoạn B10**, khi đã có ≥3 service gọi nhau. Lấy mẫu 5–10% để tiết kiệm lưu trữ |
| Dashboard + cảnh báo | Grafana + vmalert | Cảnh báo theo **triệu chứng người dùng thấy** (tỉ lệ lỗi, độ trễ), không theo nguyên nhân (CPU 80%)              |

### 8.1. Schema log — cố định từ service đầu tiên, không phải "dọn sau"

Gộp log tập trung (VictoriaLogs) chỉ hữu ích nếu **tên trường giống nhau ở mọi service** — `search across all services` với một service ghi `order_id` và service khác ghi `orderId`/`order`/`id_order` thì không lọc/join được gì. Vì tất cả sinh log qua cùng một logger dùng chung (`backend/libs/go-common/logging`), quy ước này chỉ cần đúng **một chỗ**, không phải nhớ ở tám service:

| Trường                                     | Kiểu / giá trị                                                                          |                Bắt buộc                 | Ghi chú                                                                                                                                                                          |
| ------------------------------------------ | --------------------------------------------------------------------------------------- | :-------------------------------------: | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `timestamp`                                | RFC3339, UTC                                                                            |                   ✅                    | `slog` tự thêm; không format lại theo giờ Việt Nam trong log — đó là việc của UI hiển thị                                                                                        |
| `level`                                    | `DEBUG` \| `INFO` \| `WARN` \| `ERROR`                                                  |                   ✅                    | Xem quy tắc chọn level bên dưới                                                                                                                                                  |
| `service`                                  | tên service (`catalog`, `order`, ...)                                                   |                   ✅                    | Gắn tự động bởi `go-common`, không phải mỗi dev tự nhớ thêm                                                                                                                      |
| `env`                                      | `dev` \| `staging` \| `prod`                                                            |                   ✅                    | Lọc theo môi trường khi tra cứu                                                                                                                                                  |
| `msg`                                      | câu ngắn, tiếng Anh, không nội suy giá trị vào câu                                      |                   ✅                    | `"reserve stock failed"`, không phải `"reserve stock failed for order abc123"` — giá trị đi vào trường riêng để lọc được, không nằm trong chuỗi tự do                            |
| `source`                                   | `"<đường dẫn tương đối từ gốc module backend>:<dòng>"`, ví dụ `"services/catalog/internal/handler/product.go:42"` | ✅ | Nơi gọi lệnh log, không phải nơi lỗi phát sinh — nơi phát sinh nằm trong `error` (bọc `%w`) và trace. Giống nhau dù build bằng `go build` hay `-trimpath`/Bazel. Chi phí đo được: ~0,44 µs và ~380 B mỗi dòng — không đáng kể với một dòng INFO mỗi request |
| `trace_id`, `span_id`                      | từ OpenTelemetry context                                                                |                   ✅                    | Tự động gắn bởi middleware trong `go-common` (interceptor gRPC + middleware HTTP) — handler không tự truyền tay. Đây là sợi chỉ nối log ↔ trace                                  |
| `request_id`                               | UUID, sinh ở request đầu tiên (Envoy/gateway), truyền xuyên service qua header/metadata | ✅ (mọi log trong vòng đời một request) | Khác `trace_id`: sống cả khi chưa bật tracing (trước B10); giữ luôn sau khi có tracing vì dễ đọc bằng mắt hơn `trace_id` dạng hex                                                |
| `error`                                    | `err.Error()`, kèm `%w` đã bọc ngữ cảnh (§10)                                           |               khi có lỗi                | Không log cả stack trace tự chế — để OpenTelemetry/Tempo làm việc đó. **Ngoại lệ duy nhất: panic** — xem `panic`/`stack` bên dưới                                                 |
| `version`                                  | git commit của bản build (12 ký tự, thêm `-dirty` nếu có thay đổi chưa commit); `dev` khi build không mang thông tin VCS (`go run`, `go test`) | ✅ | Biết ngay lỗi xuất hiện từ bản deploy nào. Bazel phải stamp commit vào binary (B1.5) — không có thì mọi dòng ghi `dev` |
| `component`                                | `app` (mặc định), `http`, `startup`, `db`, `cache`, `outbox`, `consumer`…              |                   ✅                    | Lọc log hệ thống theo phần của service: `logging.Component(logger, "db")`. Dòng của middleware HTTP luôn là `http`; dòng khởi động là `startup` |
| HTTP (dòng `http request`, `component=http`) | `method`, `route` (mẫu của ServeMux, ví dụ `GET /products/{id}` — gom thống kê được, khác `path` thật), `path` (**không** query string), `query_keys` (chỉ **tên** tham số, đã sắp xếp), `status`, `duration_ms`, `bytes_in`, `bytes_out`, `user_agent` | ✅ một dòng mỗi request | 5xx là `ERROR`, còn lại `INFO` |
| `request_body`, `response_body`            | body JSON hoặc form, đã parse, **mọi khoá nhạy cảm bị che ở mọi độ sâu**; không có nếu body rỗng, không phải JSON/form, hoặc lớn hơn 8 KB (khi đó có `request_body_truncated`/`response_body_truncated: true`) | mọi request có body | **Quyết định 2026-10-01: ghi ở mọi môi trường, kể cả prod** (người vận hành chọn, sau khi đã cân nhắc lựa chọn "chỉ dev/staging"). Giới hạn 8 KB là kỹ thuật, không phải chính sách: Docker cắt dòng log > 16 KB thành nhiều mảnh, phá dòng JSON; body bị cắt dở thì không parse được nên không che được, vì vậy không ghi. Chi phí đo được: +7,5 µs/request với body ~300 B |
| `panic`, `stack`                           | giá trị panic + stack của goroutine (một chuỗi, nằm gọn trong một dòng JSON)            |          khi handler panic           | Middleware bắt panic, ghi `ERROR` `msg=panic`, trả 500, service chạy tiếp; `http.ErrAbortHandler` được ném lại theo quy ước của `net/http` |
| `go_version`, `config`                     | chỉ ở dòng `service starting` (`component=startup`, `logging.Startup`)                 |           một lần khi khởi động           | `config` là struct do `config.Load` trả về: `config.Secret` → `[REDACTED]`, `config.SecretFile` → chỉ đường dẫn |
| `user_id`, `order_id`, `anonymous_id`, ... | id nghiệp vụ liên quan, **không phải dữ liệu cá nhân** (§6.3)                           |              tuỳ ngữ cảnh               | Cùng tên trường ở mọi service khi cùng ý nghĩa (không phải mỗi service tự đặt tên) — `order_id` luôn là `order_id`, không bao giờ đổi thành `orderID`/`OrderId` giữa các service |

Quy tắc chọn **level**, để không cần "dọn log" trước khi tra cứu thật:

- **`DEBUG`**: tắt ở production theo mặc định (bật tạm qua biến môi trường khi cần điều tra) — không log ở mức này trên đường hot path bình thường.
- **`INFO`**: một dòng mỗi request/event xử lý xong (không phải một dòng mỗi bước bên trong) — dùng để đếm/tính RED bằng log khi cần đối chiếu với metric.
- **`WARN`**: fallback đã xảy ra nhưng request vẫn xong đúng (cache miss bất thường, retry thành công, rơi về nhánh dự phòng).
- **`ERROR`**: request/event **thất bại theo góc nhìn người dùng hoặc dữ liệu** — mọi `ERROR` phải là thứ đáng để có người đọc, không log `ERROR` cho lỗi nghiệp vụ bình thường (`OUT_OF_STOCK` là `INFO`, không phải `ERROR`; lỗi kết nối DB là `ERROR`).

**Không bao giờ**: nhiều dòng cho một sự kiện (log multi-line phá cấu trúc JSON), nội suy giá trị động vào `msg` thay vì trường riêng, dữ liệu cá nhân trong bất kỳ trường nào (§6.3 — middleware log của `go-common` có bộ lọc chặn cứng các tên trường nhạy cảm như một lưới an toàn, không chỉ dựa vào tự giác). ⚠️ **Rủi ro còn lại do ghi body ở mọi môi trường**: bộ lọc chỉ biết *tên khoá*. Dữ liệu cá nhân nằm dưới một khoá có tên vô hại (ví dụ `{"note": "gọi 0901234567 trước khi giao"}`, `{"receiver": {"n": "..."}}`) sẽ lọt vào log production. Khi thêm API nhận dữ liệu cá nhân dưới tên khoá mới, phải thêm tên đó vào `sensitiveKeys` (`backend/libs/go-common/logging/logging.go`) **trong cùng PR**.
**Định dạng**: JSON ở mọi nơi; riêng `Env=dev` khi ghi ra terminal (`go run`) tự chuyển sang text `key=value` cùng tên trường (ép bằng `Config.Format`). **Đổi level khi đang chạy**: truyền `*slog.LevelVar` vào `Config.Level`, đổi qua cổng quản trị nội bộ: `PUT /admin/log-level {"level":"debug","for":"15m"}` (tối đa 1 giờ, tự trả về mức mặc định — `backend/libs/go-common/admin`, B1.4).

---

## 9. Hạ tầng self-host

**Quyết định theo giai đoạn**: **trước mắt chạy mọi thứ bằng Docker container trên một máy, điều phối bằng Docker Compose**. Kubernetes là đích đến sau này (§9.5), **chưa chốt chi tiết — sẽ bàn khi tới**. Lý do đi theo thứ tự này: mọi thứ quan trọng về mặt ứng dụng — image, health check, graceful shutdown, config qua biến môi trường, giới hạn tài nguyên, backup — học và làm đúng được ngay trên Docker, và **dùng lại nguyên vẹn** khi chuyển lên k8s. Thứ k8s thêm vào (chạy nhiều máy, tự chuyển container khi máy chết, rolling deploy) chỉ đáng giá khi một máy không còn đủ — và lúc đó sẽ có số đo để quyết định (§12).

### 9.1. Trước mắt: Docker Compose trên một máy

```
Internet ──► Cloudflare (CDN + chống DDoS) ──Tunnel──► [ một máy chủ ]
   mạng "edge"   cloudflared ─► Envoy
   mạng "front"                 Envoy ─► storefront, gateway, tracking
                                         (/api/* → gateway, /api/v1/events → tracking, còn lại → storefront)
   mạng "svc"                   storefront, gateway, tracking ─► catalog, user, cart, order, payment, content,
                                notification; NATS, cache (Redis/Dragonfly), Kafka, imgproxy
   mạng "data"                  các service Go (trừ gateway) ─► Postgres
   mạng "obs"                   mọi thứ ─► VictoriaMetrics/Logs, Grafana
```

**Chia mạng theo tầng** (Docker network, tốn 0 RAM — chỉ là cấu hình): một container chỉ nói chuyện được với các container **chung mạng**.

- `storefront` (Next.js — hàng trăm gói npm, bề mặt tấn công chuỗi cung ứng lớn nhất hệ thống) **không nằm trong mạng `data`** → kể cả khi bị chiếm quyền, nó không tới được Postgres.
- `gateway` không có database nên cũng không nằm trong `data`.
- Chỉ `cloudflared` và Envoy nằm ở `edge`; không service nào khác ra/vào được Internet trực tiếp.
- Mạng chặn được _đường đi_; còn _ai được gọi RPC nào_ thì do token service kiểm (§6.1).

**Đã làm ở B9.1 (khác sơ đồ trên)**: mạng `svc`, `data`, `vault` là `internal`; `vault` (Vault + các agent) tách khỏi `svc`, riêng Vault cũng ở `data` vì chính nó gọi Postgres; `obs` chỉ chứa container giám sát (service **không** vào `obs` — VictoriaMetrics nằm ở `svc` để nhận OTLP); `egress_user` (Turnstile) và `egress_alert` (Telegram) là hai mạng ra Internet riêng, mỗi mạng một container (nếu chung, `user` bị chiếm quyền sẽ gọi được `alertmanager` và tắt cảnh báo), không allow-list (cần proxy); `storefront` chỉ ở `front`.

**Ổ đĩa**: Postgres (dữ liệu + WAL), Kafka và log **không chung một volume không giới hạn**. Ổ đầy là Postgres ngừng nhận ghi — tức là ngừng bán hàng. Tách volume (hoặc đặt quota), giới hạn giữ dữ liệu theo dung lượng cho Kafka (§5.8) và VictoriaLogs, và có cảnh báo dung lượng ổ trước khi lên production (B9.0).

- **Một máy = điểm hỏng duy nhất.** Máy chết (ổ cứng, mất điện, bản cập nhật hỏng) là site chết cho tới khi dựng lại. Đây là **đánh đổi chấp nhận có ý thức** cho giai đoạn đầu, được bù bằng: backup ra ngoài máy (§9.3) và **đã diễn tập dựng lại từ đầu trên máy trống** (`backend-steps.md` bước B9.5).
- Mỗi service **1 container**, kể cả `gateway` — chỉ chạy 2 bản `gateway` khi số request lỗi mỗi lần deploy đo được ở B9.4 cho thấy cần (§9.4). Postgres, cache, NATS mỗi thứ 1 container.
- **Cloudflare Tunnel** (`cloudflared` chạy như một container): máy chủ **không mở port nào** ra Internet. ⚠️ Gói Free **không tự cache HTML** — phải tạo Cache Rule cho các đường dẫn trang công khai; và response nào có `Set-Cookie` (ví dụ cookie locale của next-intl) sẽ **không được cache** — trang công khai không được set cookie.
- **Envoy** là proxy biên: đọc cấu hình từ một file YAML (`infra/compose/envoy/envoy.yaml`), gọi các service theo **tên container** (cluster kiểu `STRICT_DNS` — tự phân giải lại DNS định kỳ, nên container được tạo lại với IP mới không gây lỗi), và **tự kiểm tra sức khoẻ** từng bản qua `/readyz`. Trang quản trị (admin) của Envoy **chỉ nghe trên `127.0.0.1`**, không bao giờ mở ra mạng — nó có cả endpoint tắt Envoy. Cứng hoá cho traffic Internet: §6.4. Đổi cấu hình = sửa file + khởi động lại container Envoy (vài giây gián đoạn, hiếm khi xảy ra vì route gần như không đổi); nếu cần đổi không gián đoạn thì chuyển sang cấu hình động đọc từ file (filesystem xDS) — chưa cần ở giai đoạn này.
- **Truy cập quản trị** (SSH, Grafana) **không đi qua Internet công khai**: dùng Tailscale hoặc Cloudflare Access. "Không mở port nào" áp dụng cả cho cổng quản trị.
- **Khoá `age` giải mã secret (SOPS)** là thứ quý nhất: mất nó là mất mọi secret, lộ nó là lộ mọi secret. Giữ bản sao offline (trình quản lý mật khẩu + bản in cất riêng), không bao giờ commit.

### 9.2. Ngân sách tài nguyên (một máy)

| Thành phần                                                                                  | Số container | RAM giới hạn mỗi container                                       | Tổng                                         |
| ------------------------------------------------------------------------------------------- | ------------ | ---------------------------------------------------------------- | -------------------------------------------- |
| Hệ điều hành + Docker                                                                       | —            | —                                                                | ~1 GB                                        |
| Service Go (8 service, mỗi service 1 bản)                                                   | 8            | ~128 MB                                                          | ~1 GB                                        |
| Next.js storefront                                                                          | 1–2          | ~384 MB                                                          | ~0,8 GB                                      |
| imgproxy (`frontend-plan.md` §2.5)                                                          | 1            | ~512 MB                                                          | ~0,5 GB                                      |
| Postgres                                                                                    | 1            | **~4 GB** (`shared_buffers` ~1 GB, `effective_cache_size` ~3 GB) | ~4 GB                                        |
| Cache (Redis mặc định; Dragonfly nếu đổi — cần giới hạn số luồng để giữ RAM tối thiểu thấp) | 1            | ~384 MB                                                          | ~0,4 GB                                      |
| NATS JetStream                                                                              | 1            | ~128 MB                                                          | ~0,1 GB                                      |
| Kafka (KRaft, một broker kiêm controller, từ giai đoạn B8) + `tracking`                     | 2            | Kafka ~1–1,5 GB (heap JVM ~512 MB–1 GB); `tracking` ~128 MB      | ~1,5 GB (+ ~20–40 GB đĩa cho 7 ngày dữ liệu) |
| Envoy + cloudflared                                                                         | 2            | ~64–128 MB                                                       | ~0,2 GB                                      |
| VictoriaMetrics + VictoriaLogs + Grafana + vmalert + Tempo + Fluent Bit                     | 6–7          | —                                                                | ~1,6 GB (+ bộ đệm 8192 dòng/container trong dockerd, ngoài giới hạn) |
| Backup agent (pgBackRest/WAL-G)                                                             | 1            | ~128 MB                                                          | ~0,1 GB                                      |
| Unleash (feature flag, §9.6)                                                                | 1            | ~256 MB                                                          | ~0,3 GB                                      |
| **Tổng**                                                                                    |              |                                                                  | **~11,3 GB**                                 |

→ Kể cả Kafka và Unleash, **một máy 4 vCPU / 16 GB RAM vẫn đủ**, còn ~4,7 GB cho đột biến; 8 GB thì không còn đủ. **Rủi ro thật là CPU**, không phải RAM: SSR của Next.js và luồng event của `tracking` là hai thứ tốn CPU nhất và chưa được đo (§0) — B11 phải đo cả hai.

⚠️ **Vì sao Postgres cần 4 GB chứ không phải 2 GB**: với cgroup v2 (mặc định trên Linux hiện nay), **page cache sinh ra khi Postgres đọc file dữ liệu bị tính vào giới hạn RAM của chính container Postgres**. Nghĩa là RAM còn trống của máy **không** giúp gì cho Postgres — container 2 GB chỉ có 2 GB cho cả `shared_buffers` lẫn page cache, phần còn lại phải đọc đĩa. Giới hạn đặt ở đây chính là "bộ nhớ đệm thật" của database.

**Kết nối Postgres** — đếm đủ, không chỉ pool của service: 8 service × pool ~8 ≈ 64, cộng relay outbox, sweeper, kết nối giữ advisory lock, migration, backup agent, exporter → **~80–85**, dưới mức 100 mặc định nhưng không còn nhiều chỗ. Mỗi role có `CONNECTION LIMIT` riêng (§4.1). Thêm PgBouncer khi con số này tiến gần giới hạn.

**Hai thiết lập Go giúp tiết kiệm RAM trong container** (hay bị quên, áp dụng cả Docker lẫn k8s):

- **`GOMEMLIMIT`** đặt ~90% memory limit của container → GC chạy tích cực hơn khi heap tiến gần mức đó, giảm hẳn khả năng container bị giết vì OOM chỉ do _rác chưa dọn_. Đây là **giới hạn mềm**: nếu dữ liệu thật sự đang dùng (live heap) vượt mức này thì vẫn OOM — nó không thay được việc đặt limit hợp lý và tìm memory leak.
- **`GOMAXPROCS`**: từ Go 1.25 runtime tự đọc CPU limit của cgroup (Docker `cpus` cũng là cgroup). Với Go cũ hơn phải tự đặt, nếu không một container giới hạn 1 CPU trên máy 16 CPU sẽ tạo 16 luồng tranh nhau.

### 9.3. Backup — thứ không được phép tiết kiệm

- Postgres: backup **liên tục** (WAL archive) + base backup hằng ngày bằng pgBackRest hoặc WAL-G, lên **object storage ngoài máy và ngoài nhà** (ví dụ Backblaze B2 / Cloudflare R2 — rẻ). Backup nằm cùng máy với DB không phải là backup — nhất là khi chỉ có một máy.
- Có **PITR** (khôi phục về bất kỳ thời điểm nào trong 7 ngày).
- **Mã hoá backup phía mình trước khi đẩy lên** (pgBackRest/WAL-G đều có sẵn), khoá giữ như khoá `age` (§9.1) — nhà cung cấp object storage không đọc được dữ liệu khách hàng. Backup ở nước ngoài: xem thêm §6.3.
- **Cảnh báo khi backup trễ**: WAL archive không đẩy được lên (mạng, hết quota) thì WAL dồn lại trên ổ máy chủ cho tới khi **đầy ổ và Postgres ngừng ghi**; base backup quá 26 giờ chưa có bản mới cũng phải cảnh báo.
- **Diễn tập khôi phục** định kỳ. Backup chưa từng restore thử = chưa có backup.

### 9.4. CI/CD và deploy

- **CI chạy ngoài máy chủ** (ví dụ GitHub Actions dùng runner của GitHub — không tốn RAM máy nhà): `buf lint/breaking`, `golangci-lint`, test (có integration test với Postgres thật qua testcontainers), build image bằng Bazel, đẩy lên **registry ngoài máy** (ví dụ GHCR).
- **Chuỗi cung ứng** (cũng ở CI): `govulncheck` cho Go, quét lỗ hổng image (Trivy hoặc Grype), sinh SBOM, **ký image bằng `cosign`** (keyless qua OIDC của CI), base image pin theo **digest** chứ không theo tag, Renovate/Dependabot tự mở PR cập nhật dependency.
- **Deploy kiểu pull** — CI **không** kết nối vào máy chủ (máy không mở port nào, và mở đường vào cho CI là thêm bề mặt tấn công). Thay vào đó, **một agent nhỏ trên máy chủ** định kỳ kiểm tra registry (hoặc một file "phiên bản mong muốn" trong git), thấy tag mới thì: **kiểm chữ ký `cosign`** (image không được ký bởi CI của repo này → từ chối) → kéo image → chạy migration một lần (container kết nối thẳng Postgres) → `docker compose up -d` các service đổi image → kiểm `/readyz`. Token registry trên máy chủ **chỉ có quyền đọc**. Đây cũng là mô hình của Flux ở giai đoạn k8s — chuyển sang không phải đổi tư duy.
- **Rollback = chạy lại tag image trước đó**, không gỡ migration — được vì migration luôn tương thích với bản trước (§4.3). Script deploy có sẵn lệnh rollback, và lệnh đó được diễn tập (B9.4).
- ⚠️ **Giới hạn phải biết**: Compose tạo lại container theo kiểu dừng cũ → chạy mới, nên mỗi service có **vài giây không phục vụ** mỗi lần deploy. Số request lỗi mỗi lần deploy được **đo** ở bước B9.4; nếu không chấp nhận được thì chạy 2 bản `gateway` và deploy lần lượt; triệt để thì phải là rolling update của k8s — đó là một trong các tín hiệu để quyết định khi nào chuyển k8s.
- **Bazel remote cache**: dùng cache có sẵn của CI. Self-host `bazel-remote` chỉ khi build CI chậm tới mức gây khó chịu.

### 9.5. Sau này: Kubernetes (bản nháp — bàn sau)

Không làm ở giai đoạn hiện tại. Ghi lại hướng đi và các điều đã biết để lúc bàn không phải bắt đầu từ số 0:

- **Kubernetes chuẩn (upstream)**, dự kiến dựng bằng `kubeadm`, 3 node. Mỗi node vừa chạy control plane (etcd, API server, scheduler, controller manager) vừa chạy workload — với 3 node thì etcd có quorum và chịu được mất 1 node. Khác k3s, bản chuẩn không kèm sẵn thành phần mạng/lưu trữ nên phải tự chọn: CNI (ví dụ Cilium hoặc Calico), storage cho volume của Postgres, và Envoy Gateway cho cổng vào.
- **CloudNativePG**: primary + replica, `Pooler` PgBouncer (lúc này bắt buộc vì số kết nối tăng theo số replica), replication đồng bộ với `dataDurability: preferred` (§4.1). NATS 3 bản.
- **Flux + Kustomize** (`infra/k8s/`) thay cho script deploy — deploy = merge PR đổi tag image.
- **Rolling deploy không rơi request** cần graceful shutdown (đã có) **và** `preStop` sleep 5–10 giây (action `sleep` có sẵn của k8s — image distroless không có lệnh `sleep`).
- **Ngân sách**: control plane của Kubernetes chuẩn nặng hơn k3s — ước lượng thô **~2 GB mỗi node** cho hệ điều hành + etcd + API server + các controller + CNI, so với ~1,2 GB của k3s. Với 3 × 8 GB thì khi mất 1 node gần như không còn chỗ dư → **cụm k8s chuẩn nên là 3 × 16 GB**. Dùng **PriorityClass** để luồng mua hàng được giữ khi thiếu RAM. Số cụ thể đo lại lúc dựng thử ở B12.
- **Proxy biên: Envoy Gateway** (bản triển khai Gateway API chạy chính Envoy) — cấu hình và danh sách cứng hoá ở §6.4 dùng lại, chỉ đổi cách khai báo. Envoy cũng là ứng viên để giải bẫy gRPC chia tải theo kết nối (§3.5) nếu sau này cần service mesh.
- **Kafka trên k8s: operator Strimzi**, 3 broker, replication factor 3, `min.insync.replicas=2` — mất một broker không mất event (§5.8).
- Staging: một namespace trong cùng cụm, không phải cụm riêng.

### 9.6. Cấu hình: tĩnh vs động, feature flag, đặt tên biến môi trường

"Config" trong plan này đã có **một** trục — bí mật/không bí mật (Vault + file `_FILE` cho bí mật, biến môi trường thường cho phần còn lại — xem cuối mục này) — nhưng thiếu trục thứ hai, quan trọng không kém ở hệ thống thật:

**Tĩnh vs động** — đổi có cần deploy lại hay không:

- **Tĩnh** (đa số config): connection string, timeout, tên topic, ngưỡng rate limit mặc định. Đổi qua deploy bình thường (B9.4), không cần cơ chế riêng.
- **Động**: đổi ngay lúc đang chạy, **không chờ CI/CD** — cờ bật/tắt tính năng, "kill switch" khẩn cấp tắt một luồng đang gây sự cố, ngưỡng rate limit tạm siết chặt lúc bị tấn công. Đường deploy (vài phút, qua B9.4) quá chậm cho những tình huống này.

**Cờ vận hành / feature flag: dùng Unleash ngay từ đầu, không tự xây.** Một bảng `feature_flags` tự chế cộng cache TTL nhìn có vẻ đơn giản, nhưng là tự viết lại — bằng tay — đúng những thứ một hệ thống flag thật phải làm chắc chắn: đồng bộ nhiều instance không lệch nhau, không có một request nào "kẹt" đọc giá trị cũ, chịu được cache/DB chậm mà không tự nó thành điểm hỏng. Tự build phần này rủi ro hơn cái lợi tiết kiệm được. **Unleash** (self-hosted, server **AGPL-3.0** — sửa 2026-10-20, trước đây ghi nhầm là Apache-2.0; SDK Go mới là Apache-2.0) là lựa chọn mã nguồn mở thật, không phải BSL, miễn phí, dùng ngay. **Giấy phép**: chạy server **nguyên bản, không sửa, dùng nội bộ** thì AGPL không buộc gì thêm; sửa mã Unleash hoặc cho người ngoài dùng nó qua mạng thì phải mở mã phần đã sửa — xét lại trước khi làm:

- Một container Unleash server (~150–250 MB RAM), lưu vào **một database riêng trên cùng cụm Postgres đã có** (đúng quy tắc mỗi service một database, §4.1) — không cần hạ tầng mới ngoài một container.
- Code dùng **SDK Go chính thức** (`github.com/Unleash/unleash-go-sdk/v6`, trước đây `unleash-client-go`) qua một lớp bọc mỏng `backend/libs/go-common/flags` (**Adapter pattern**, §10.2: code nghiệp vụ chỉ gọi `flags.Enabled(ctx, "checkout_enabled")`, không tự nói chuyện với Unleash) — SDK tự lo polling định kỳ + cache cục bộ trong process + fallback về giá trị mặc định khi Unleash không kết nối được, không phải tự viết lại phần đồng bộ/TTL.
- Dùng cho cờ **thật sự cần bật/tắt khẩn cấp hoặc rollout dần**, không phải mọi if/else: `checkout_enabled` (tắt tạm khi phát hiện bug nghiêm trọng ở saga, thay vì phải deploy gấp — đặt tên để TẮT/không có = bình thường, ví dụ `checkout_disabled`, vì SDK Go trả `false` ngay cho cờ đã tồn tại mà môi trường đang tắt, bỏ qua giá trị mặc định ở nơi gọi, và cờ mới tạo trong Unleash luôn ở trạng thái đó), `maintenance_mode`, rollout dần một tính năng mới theo % user. Sửa cờ qua UI có sẵn của Unleash (đăng nhập nội bộ, không public — qua Tailscale/Cloudflare Access như Grafana, §9.1), có sẵn audit "ai đổi cờ nào lúc nào" — không phải tự làm mutation admin riêng cho việc này.
- Đưa vào ngân sách tài nguyên từ đầu, không chờ B12 (§9.2).

**Secret: HashiCorp Vault ngay từ đầu** (đổi từ "SOPS trước, Vault sau" ngày 2026-09-30). Vault làm được đúng những việc SOPS không làm được: cấp credential Postgres **sống có hạn rồi tự bị huỷ** thay vì một password tĩnh dùng mãi, audit "ai đọc secret nào lúc nào", thu hồi quyền một service mà không phải đổi lại mọi secret. Cách tích hợp — áp cho mọi service, không ngoại lệ:

- **Service không import SDK Vault.** Vault Agent (Docker: container cạnh service; k8s: sidecar do Agent Injector gắn) tự đăng nhập bằng **AppRole**, ghi secret ra file, ghi lại trước khi hết hạn. Service chỉ đọc file qua biến `<SVC>_<KEY>_FILE` (B1.1). Đổi nơi cấp secret (file tĩnh, Vault, k8s Secret) không phải sửa service.
- **Credential Postgres động** (database secrets engine): Vault đăng nhập Postgres bằng `vault_admin` (`CREATEROLE`, không phải superuser, mật khẩu đã được Vault xoay nên chỉ Vault biết), tạo user tạm `IN ROLE <svc>_app` hoặc `<svc>_migrator` — quyền đi theo role đã tạo lúc init, user tạm không mang quyền riêng. User tạm của migrator có `SET role TO <svc>_migrator` để bảng tạo ra thuộc `<svc>_migrator`, không thuộc user sẽ bị huỷ. Connection pool phải đọc lại file khi mở kết nối mới (pgx `BeforeConnect`), không đọc một lần lúc khởi động.
- **Vault bị khoá (sealed) không làm service sập ngay**: credential đã cấp là user Postgres thật, dùng tiếp tới khi hết hạn (1 giờ). Nhưng sau mỗi lần Vault khởi động lại phải unseal bằng 3/5 key — chưa có auto-unseal thì máy reboot lúc đêm = service mất credential sau tối đa 1 giờ. Nâng cấp: §12.
- **Unseal key + root token** do người vận hành giữ ngoài máy (trình quản lý mật khẩu), không bao giờ vào repo hay log. Root token chỉ dùng để setup, thực hành chuẩn là revoke sau đó và `generate-root` từ unseal key khi cần.
- **SOPS + age** chỉ còn cho thứ phải có **trước khi** Vault chạy được (ví dụ token Cloudflare Tunnel ở B9) — không dùng cho secret của service.
- ⚠️ **License**: Vault Community Edition dùng **BSL 1.1** (tự host cho hệ thống của mình thì miễn phí, không phải mã nguồn mở — cùng kiểu với Dragonfly, §4.4). **OpenBao** (Linux Foundation, **MPL 2.0**, tương thích API) là đường lui nếu cần mã nguồn mở thật — Agent, AppRole, database engine dùng như nhau.

Dev: `infra/scripts/vault.sh` (`init`/`unseal`/`setup`/`verify`), xem `infra/README.md`.

**Đặt tên biến môi trường — namespacing theo service**: `<SERVICE>_<THÀNH_PHẦN>_<KEY>`, viết hoa, ví dụ `CATALOG_DATABASE_URL_FILE`, `CATALOG_CACHE_TTL_SECONDS`, `TRACKING_KAFKA_BROKERS` — không đặt tên trần `DATABASE_URL`/`CACHE_TTL`. **Secret luôn đi qua file**: biến đuôi `_FILE` chứa đường dẫn, không chứa giá trị (package `backend/libs/go-common/config` từ chối khởi động nếu bản không có `_FILE` cũng được đặt). Lý do: khi có 8 `.env.example` khác nhau, tên trần rất dễ copy nhầm giá trị của service này sang service khác mà không ai để ý (giá trị vẫn hợp lệ cú pháp, chỉ sai ngữ nghĩa). Ngoại lệ: biến đã có tên chuẩn từ thư viện/công cụ ngoài (`OTEL_EXPORTER_OTLP_ENDPOINT`, `GOMEMLIMIT`) giữ nguyên tên chuẩn, không tự thêm tiền tố — namespacing chỉ áp cho biến do chính service này định nghĩa.

---

## 10. Chuẩn code Go — kiến trúc sạch & design pattern

Mục tiêu của mục này: một người **chưa từng đọc service này** vẫn đoán đúng file nào chứa logic gì, và đổi một thứ ở đây không kéo theo sửa chỗ không liên quan. Không phải "dùng nhiều pattern cho có" — mỗi pattern dưới đây giải một vấn đề đã có thật trong plan này, tên pattern được gọi đúng tên để tra cứu tiếp được.

### 10.1. Kiến trúc phân lớp — BẮT BUỘC theo Clean Architecture, không phải tuỳ chọn

**Mọi service Go trong repo này tổ chức theo Clean Architecture (Robert C. Martin) — đây là yêu cầu cứng, có kiểm tra ở CI (xem B1.6), không phải "làm theo tinh thần" hay để tuỳ người viết.** Bốn vòng của Clean Architecture ánh xạ trực tiếp vào cây thư mục đã chốt ở `backend/services/README.md` (rút gọn còn 3 lớp code + 1 lớp cấu hình cho vừa quy mô một service vài nghìn dòng, nhưng **luật của kiến trúc giữ nguyên**: **The Dependency Rule** — phụ thuộc chỉ được trỏ **vào trong**, không bao giờ ra ngoài):

| Vòng của Clean Architecture       | Tương ứng trong repo                                                 |
| --------------------------------- | -------------------------------------------------------------------- |
| Entities (quy tắc nghiệp vụ lõi)  | `internal/model/`                                                    |
| Use Cases (nghiệp vụ ứng dụng)    | `internal/service/`                                                  |
| Interface Adapters                | `internal/handler/`, `internal/repository/`                          |
| Frameworks & Drivers (ngoài cùng) | `cmd/server/main.go`, thư viện gRPC/HTTP/sqlc/driver Postgres cụ thể |

```

```

backend/services/catalog/
cmd/server/main.go # chỉ lắp ráp: đọc config, tạo dependency (constructor), chạy server — không business logic
cmd/migrate/main.go # chạy migration một lần trước deploy
internal/
handler/ # gRPC/HTTP: parse request → gọi service → map kết quả sang response/mã lỗi. Không business logic
service/ # business logic thuần Go. Không import net/http, không import sqlc — không biết mình đang chạy sau gRPC hay sau REST, không biết DB là Postgres
repository/ # SQL (sqlc sinh code) đằng sau một interface nhỏ. Không business logic
model/ # kiểu dữ liệu domain (không phải struct proto/GraphQL sinh ra — xem 10.3)
migrations/ # *.sql cho goose
queries/ # *.sql cho sqlc

```

**The Dependency Rule, viết cụ thể cho cây thư mục này**: `handler` → `service` → `repository`, không bao giờ ngược lại, không bao giờ nhảy cóc (`handler` gọi thẳng `repository`). `model` không import bất kỳ package nào khác trong service (vòng trong cùng, không phụ thuộc gì). `service` định nghĩa interface nó cần (ví dụ `ProductRepository`) ngay trong package `service` — `repository` implement interface đó, không phải `service` import kiểu cụ thể của `repository` (**Dependency Inversion** — quy tắc lõi của Clean Architecture: lớp nghiệp vụ không phụ thuộc chi tiết kỹ thuật, chi tiết kỹ thuật phụ thuộc vào interface do nghiệp vụ định nghĩa). Đây cũng chính là **Repository pattern** đã chốt ở mức tổ chức chung (`~/.claude/rules/common-patterns.md`): `service` chỉ biết "lấy sản phẩm theo id", không biết đó là một câu `SELECT`.

**Vì sao bắt buộc, không để tuỳ chọn**: một plan cho phép "linh hoạt" ở mục kiến trúc là plan mà mỗi service dần trôi theo phong cách khác nhau — người sau đọc `catalog` xong sang `order` phải học lại cách tổ chức. Bắt buộc + kiểm tra ở CI (B1.6) giữ cho 8 service **đọc giống hệt nhau về hình dạng**, dù nghiệp vụ mỗi cái khác nhau — đây chính là mục tiêu "dễ đọc hiểu, dễ maintain" đặt ra ở đầu mục 10.

Lợi ích cụ thể, không trừu tượng: test `service/` bằng mock của interface `ProductRepository` (nhanh, không cần Postgres — table-driven test theo §10.4); đổi từ Postgres sang thứ khác cho một bảng (khó xảy ra, nhưng minh hoạ ranh giới đúng chỗ) chỉ sửa `repository/`, không đụng `service/`.

### 10.2. Design pattern đã dùng trong plan này — gọi đúng tên

Mỗi pattern dưới đây đã xuất hiện ở đâu đó trong `backend-plan.md`; liệt kê lại ở một chỗ để thấy chúng nhất quán, và để khi đọc code thấy tên interface thì tra lại được đúng mục:

| Pattern                                                            | Ở đâu trong plan                                                                                                                            | Vấn đề nó giải                                                                                                          |
| ------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| **Strategy** — hành vi thay được sau một interface chung           | `payment.Provider` (COD/VNPay/MoMo, §5.6), `Sender` của OTP (Zalo ZNS/SMS, §6.1), `Sink` của tracking forwarder (API bên AI/sink giả, §5.8) | Thêm một cách thanh toán/gửi OTP/giao dữ liệu mới **không sửa code gọi nó**, chỉ thêm một implementation mới            |
| **Adapter** — bọc một API bên ngoài thành interface nội bộ ổn định | `backend/libs/go-common/cache` bọc Redis/Dragonfly (§4.4)                                                                                           | Đổi Redis ↔ Dragonfly chỉ đổi phần implement của adapter, code gọi (`cache.Get`, `cache.Set`) không đổi                 |
| **Repository**                                                     | `internal/repository/` mọi service (10.1)                                                                                                   | Tách "làm gì với dữ liệu" khỏi "SQL cụ thể ra sao"                                                                      |
| **Functional Options**                                             | Hàm khởi tạo server dùng chung trong `go-common` (`server.New(opts...)`) — theo `~/.claude/rules/golang-patterns.md`                        | Thêm tham số cấu hình mới (timeout, middleware...) không phá chữ ký hàm hiện có, không cần constructor 8 tham số vị trí |
| **Decorator / middleware chain**                                   | Chuỗi middleware HTTP/gRPC trong `go-common`: trace (ngoài cùng, để log có `trace_id`) → log → auth → rate limit → handler (§6, §8)                                            | Mỗi mối quan tâm (logging, auth, rate limit) là một lớp bọc độc lập, thêm/bớt/đổi thứ tự mà không sửa handler nghiệp vụ |
| **Saga (orchestration)**                                           | Checkout ở `order` (§5.1)                                                                                                                   | Đã có phần riêng, nhắc lại vì đây cũng là một pattern có tên                                                            |
| **Outbox**                                                         | §5.4                                                                                                                                        | Tương tự — đã có phần riêng                                                                                             |

Đây không phải danh sách đóng — pattern mới chỉ thêm khi có vấn đề thật cần nó (đúng tinh thần "không thêm trừu tượng cho code chỉ dùng một lần"), không thêm để "cho đủ GoF".

### 10.3. DTO ở biên, domain model ở trong

**Không tái sử dụng struct do `sqlc`/`protoc`/`gqlgen` sinh ra làm domain model.** Ba loại kiểu dữ liệu tách biệt, có hàm map tường minh giữa chúng:

- Struct **sinh ra ở biên** (`sqlc` cho SQL, `connect-go` cho gRPC, `gqlgen` cho GraphQL) — hình dạng của nó do công cụ/contract quyết định, không phải do nghiệp vụ.
- **`model/`** — kiểu domain, hình dạng do nghiệp vụ quyết định (ví dụ `Money` là value object bọc quanh `int64` VND thay vì để `int64` trần chạy khắp nơi — value object cho tiền, theo `~/.claude/rules/php-patterns.md`/`golang-patterns.md` áp dụng chung, không riêng PHP).
- **Response/Payload GraphQL, Request REST** — hình dạng do client cần, có thể khác domain model (ví dụ ẩn field nội bộ).

Lý do tách: đổi cột DB (thêm/xoá/đổi tên) không tự động làm vỡ response API nếu hai bên không dùng chung một struct; ngược lại đổi contract GraphQL không đòi migration DB. Không tách thì mỗi lần đổi một phía phải rà toàn bộ service xem có chỗ nào dùng nhầm field.

### 10.4. Quy tắc chung

`backend/libs/go-common/` chứa phần dùng chung: config từ biến môi trường, logger `slog` với schema cố định (§8.1), khởi tạo OpenTelemetry, bộ khởi động server (Functional Options, §10.2) có graceful shutdown + `/livez` `/readyz`, middleware xác thực JWT, interceptor gRPC kiểm JWT người dùng + token service (§6.1), outbox + relay dùng chung (§5.4), kiểu lỗi chung.

- **`context.Context` là tham số đầu tiên** của mọi hàm có I/O — mang theo deadline, trace, và tín hiệu huỷ.
- **Lỗi được bọc kèm ngữ cảnh** (`fmt.Errorf("reserve stock: %w", err)`); lỗi nghiệp vụ là kiểu riêng để handler map sang mã lỗi (`OUT_OF_STOCK`). Không log lỗi ở nhiều lớp — bọc và trả lên, chỉ log **một lần** ở lớp ngoài cùng bắt được nó (log nhiều lần cùng một lỗi làm log tập trung đếm sai số lượng sự cố thật).
- **Dependency truyền qua constructor**, service phụ thuộc vào interface nhỏ khai báo ở phía dùng (10.1).
- **File nhỏ, mỗi file một trách nhiệm** — theo chuẩn chung của tổ chức (`~/.claude/rules/common-coding-style.md`): file khoảng 200–400 dòng, tối đa 800; một file phình vì gộp nhiều thứ không liên quan là dấu hiệu cần tách package, không phải "file lớn thì bình thường với Go".
- **Test**: unit test dạng table-driven cho `service/` (test nhanh nhờ mock interface repository — 10.1); **integration test với Postgres thật** (testcontainers-go) cho `repository/` — không mock database. Luôn chạy `go test -race`.
- **Lint**: `golangci-lint` với cấu hình chung ở root.

---

## 11. Lộ trình

Thứ tự được chọn để **frontend không phải chờ toàn bộ backend**: xong B3 là frontend có thể bắt đầu Giai đoạn 3 với dữ liệu catalog thật.

| Giai đoạn | Nội dung                                                                                                                                                                                                                                           | Mở khoá cho frontend                      |
| --------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------- |
| B0        | Nền repo: `go.mod`, Bazel + Gazelle, lint, `buf`, docker-compose hạ tầng local                                                                                                                                                                     |                                           |
| B1        | `backend/libs/go-common` + service mẫu chạy được (health, log, config, shutdown)                                                                                                                                                                           |                                           |
| B2        | `catalog`: schema đa ngôn ngữ, biến thể + combo, kho + lô/hạn dùng, giữ/chốt/nhả kho, tìm kiếm, cache đổi được Redis ↔ Dragonfly, feature flag (Unleash), giá hiển thị + "bán chạy" |                                           |
| B3        | `gateway`: GraphQL schema + DataLoader + bảo vệ query, gọi `catalog`, rate limit, circuit breaker                                                                                                                                                  | **Frontend bước 3.1–3.3**                 |
| B4        | `user`: OTP, JWT, refresh token, hồ sơ bé, địa chỉ, quyền dữ liệu; tài khoản quản trị (passkey, nhật ký thao tác); API quản trị catalog | Đăng nhập, trang tài khoản                |
| B5        | `cart`: giỏ server-side, gộp guest cart, kiểm giá, yêu thích | **Frontend bước 3.4**                     |
| B6        | `order` + tồn kho + outbox + NATS + saga (với **`payment` giả**), voucher + quà tặng, flash sale, điểm thưởng | Checkout thật                             |
| B7        | `payment`: COD, VNPay/MoMo sandbox, callback, đối soát; **vòng đời đơn đầy đủ** (giao hàng, bom hàng, trả hàng, hoàn tiền — §5.9); đánh giá sản phẩm | Thanh toán online                         |
| B8        | `content`, `notification` (Zalo ZNS/email), **`tracking` + Kafka**: thu thập hành vi người dùng và giao cho service AI bên ngoài (§5.8)                                                                                                            | Cẩm nang từ CMS, thông báo đơn            |
| B9        | Môi trường production bằng **Docker Compose trên một máy**: **giám sát tối thiểu trước tiên (B9.0)**, chia mạng, Envoy (proxy biên, đã cứng hoá), Cloudflare Tunnel, backup Postgres ra ngoài, SOPS, deploy kiểu pull + ký image, diễn tập mất máy | Môi trường production (chưa mở cho khách) |
| B10       | Observability & SLO đầy đủ: tracing, dashboard, cảnh báo theo SLO                                                                                                                                                                                  |                                           |
| B11       | Kiểm chứng quy mô: load test k6, giả lập flash sale, đo tỉ lệ trúng cache CDN + CPU của SSR, diễn tập sự cố, kế hoạch dung lượng                                                                                                                   | **Mở cho khách thật (launch)**            |
| B12       | **Chuyển lên Kubernetes** — bàn sau, khi có số đo từ B9.4/B11 (§9.5)                                                                                                                                                                               |                                           |

**Cổng launch nằm sau B11**, không phải sau B9: B9 dựng xong môi trường production (có thể deploy thử, cho người nội bộ dùng), nhưng chỉ mở cho khách thật khi đã có số đo tải (B11) **và** các việc pháp lý ở §13 đã xong. Riêng giám sát tối thiểu (B9.0: metrics RED, cảnh báo ổ đĩa/backup/chứng chỉ, kiểm tra uptime từ bên ngoài) phải có **trước** khi bất kỳ ai ngoài mình dùng hệ thống — không để tới B10.

B9–B10 có thể làm song song sớm hơn (ví dụ chạy `catalog` + `gateway` bằng Compose production ngay sau B3 để deploy thử) — thứ tự trên là thứ tự _học_ hợp lý, không phải phụ thuộc cứng.

👉 **Từng bước chi tiết nằm ở [`backend-steps.md`](./backend-steps.md).**

---

## 12. Nâng cấp khi nào — đừng làm sớm

| Chưa làm                                                   | Làm khi (đo được, không phải đoán)                                                                                                                                                           |
| ---------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Chuyển từ Docker Compose lên Kubernetes**                | Một máy không còn đủ tài nguyên (B11.4), cần chịu được mất một máy mà site vẫn chạy, hoặc số request lỗi mỗi lần deploy (B9.4) không còn chấp nhận được                                      |
| **GraphQL Federation** (mỗi service tự có một phần schema) | Có nhiều team, mỗi team sở hữu một phần graph và cần deploy độc lập — không phải trường hợp một người làm. Hiện `gateway` giữ toàn bộ schema là đủ                                           |
| Tách Postgres riêng cho một service                        | Service đó chiếm >50% tải DB, hoặc cần lịch bảo trì riêng                                                                                                                                    |
| Read replica cho đọc catalog                               | Primary CPU >60% kéo dài dù đã có cache                                                                                                                                                      |
| Tách `inventory` khỏi `catalog`                            | Đa kho, hoặc ghi tồn kho làm chậm đọc catalog                                                                                                                                                |
| Meilisearch/OpenSearch                                     | Search p95 > 200 ms, hoặc cần gợi ý/facet phức tạp Postgres không làm nổi                                                                                                                    |
| Đổi cache sang **Dragonfly**                               | Một instance cache dùng gần hết **một** core trong khi các core khác rảnh (nghẽn mô hình một luồng) — thường chỉ lúc flash sale. Thêm file compose override Dragonfly, không sửa code (§4.4)              |
| Kafka thay NATS cho cả event nghiệp vụ                     | Không có lý do ở quy mô này — Kafka đã có riêng cho luồng hành vi (§5.8), NATS vẫn gọn hơn cho saga/outbox. Chỉ gộp về một hệ thống nếu chi phí vận hành hai broker trở thành gánh nặng thật |
| Kafka nhiều broker (replication factor 3)                  | Khi lên k8s, hoặc khi mất event chưa giao (đĩa broker hỏng) không còn chấp nhận được                                                                                                         |
| Đổi Kafka sang **Redpanda** (cùng giao thức, không JVM)    | RAM của Kafka thành gánh nặng trên máy. `franz-go` nói giao thức Kafka nên phía code không đổi — cần test tương thích như cache ở B2.8                                                       |
| Service mesh (Linkerd/Istio)                               | Cần mTLS bắt buộc giữa service hoặc traffic splitting phức tạp — thường là không bao giờ ở quy mô này                                                                                        |
| Cụm thứ hai / đa region                                    | Yêu cầu uptime vượt quá những gì một datacenter đảm bảo được                                                                                                                                 |
| Tracing 100%                                               | Không bao giờ — lấy mẫu là đủ                                                                                                                                                                |
| Vault 1 node, unseal tay → **Vault 3 node (raft HA) + auto-unseal** (transit hoặc KMS) | Máy chủ khởi động lại ngoài giờ mà không ai unseal kịp trước khi credential 1 giờ hết hạn; hoặc lên k8s (B12) — một pod Vault bị chuyển node là phải unseal lại (§9.6) |

---

## 13. Bối cảnh pháp lý & thị trường Việt Nam — chỉ để hiểu thiết kế

Dự án không launch thật (xem ghi chú phạm vi ở đầu tài liệu). Bảng dưới **không phải checklist**: cột giữa là quyết định kỹ thuật đã làm trong dự án; cột phải chỉ để biết một dự án thật sẽ còn cần làm gì thêm — không phải việc của dự án này.

| Mục                                                                                                          | Ảnh hưởng tới thiết kế (đã làm)                                                                                                                                          | Một dự án launch thật sẽ còn cần                                    |
| -------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- |
| **Hạn chế khuyến mãi/quảng cáo sữa công thức cho trẻ dưới 24 tháng** (Nghị định 100/2014/NĐ-CP)                | Cờ `promotion_restricted` trên sản phẩm (B2.1): không voucher, không flash sale, không quà tặng (§2, §5.2)                                                                  | Luật sư xác nhận phạm vi                                             |
| **Địa giới hành chính mới từ 1/7/2025** (34 tỉnh/thành, bỏ cấp huyện — còn tỉnh và xã/phường)                  | Sổ địa chỉ theo mô hình **2 cấp** ngay từ đầu (B4.5); ánh xạ mã địa chỉ sang mã của GHN/GHTK                                                                                | Kiểm API nhà vận chuyển, lấy danh mục địa giới chính thức            |
| **Chuyển dữ liệu cá nhân ra nước ngoài** (Nghị định 13/2023, Luật BVDLCN 2025)                                 | Backup lên B2/R2 (§9.3), bên AI nếu xử lý ở nước ngoài (§5.8)                                                                                                               | Hồ sơ đánh giá tác động xử lý dữ liệu                                |
| **Hoá đơn điện tử** (Nghị định 123/2020, sửa đổi bởi Nghị định 70/2025)                                        | Chưa làm — chỗ nối đã chừa sẵn (`order.confirmed`/`.delivered`, `database-design.md` §11)                                                                                   | Chọn nhà cung cấp, hỏi kế toán                                       |
| **Đăng ký website thương mại điện tử với Bộ Công Thương** (online.gov.vn)                                     | Không ảnh hưởng code                                                                                                                                                         | Làm thủ tục                                                          |
| **Thời hạn lưu chứng từ kế toán**                                                                              | Quyết định bảng "xoá hay ẩn danh hoá" khi xoá tài khoản (`database-design.md` §10)                                                                                          | Xác nhận số năm phải giữ                                             |
| **Kênh OTP**: Zalo ZNS cần template được duyệt, chỉ gửi tới số có tài khoản Zalo; SMS brandname là dự phòng   | `user` có đường dự phòng ZNS → SMS (B4.1)                                                                                                                                    | Xin duyệt template/brandname (mất vài tuần, việc kinh doanh không phải kỹ thuật) |

### Quyết định kinh doanh — không phải việc kỹ thuật, chỉ ghi lại để nhớ đặt câu hỏi đúng chỗ khi cần

- **Chốt với bên AI (recommendation) trước khi làm B8.4**: (1) họ cần những event và thuộc tính nào (bảng ở §5.8 là đề xuất ban đầu); (2) định dạng — Protobuf hay JSON; (3) cách giao — ta đẩy ra API HTTPS của họ, đẩy vào Kafka của họ, hay xuất file định kỳ lên object storage cho việc huấn luyện (có thể cần cả luồng thời gian thực lẫn file theo ngày); (4) họ trả `recommendation_id` thế nào để đo hiệu quả gợi ý; (5) **hợp đồng xử lý dữ liệu cá nhân** và cam kết xoá dữ liệu khi nhận `user_deleted`.

- **Cổng thanh toán online nào trước** (VNPay/MoMo/ZaloPay) — phụ thuộc hợp đồng kinh doanh, không phải kỹ thuật. Kiến trúc `payment` hỗ trợ nhiều cổng qua một interface chung.
- **Phần cứng**: máy riêng tại nhà/văn phòng, VPS, hay dedicated server thuê — quyết định uptime thực tế (điện, mạng) nhiều hơn mọi thiết kế phần mềm.
- **Object storage cho ảnh sản phẩm** (đã treo từ `frontend-plan.md` §9): R2/B2 bên ngoài, hay self-host (Garage/SeaweedFS — tình trạng bản community của MinIO đã thay đổi nhiều từ 2025, cần kiểm tra lại trước khi chọn).
```
