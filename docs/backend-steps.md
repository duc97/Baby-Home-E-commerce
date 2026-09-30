# Backend — từng bước phát triển

Hướng dẫn thực thi cho lộ trình ở [`backend-plan.md`](./backend-plan.md) §11. Mục tiêu kép: **làm ra hệ thống chạy được** và **hiểu sâu vì sao nó được làm như vậy**. Mỗi bước có:

- **Làm gì** — việc cụ thể
- **Xong khi** — cách tự kiểm tra; chưa đạt thì đừng qua bước sau
- **Vì sao** — lý do, thường kèm một tình huống hỏng cụ thể nếu bỏ qua
- **Tìm hiểu sâu** — khái niệm nên nắm, và nguồn đọc (tài liệu chính thức của thư viện đó, trừ khi ghi khác)

---

## Sáu nguyên tắc xuyên suốt

1. **Tự làm hỏng nó trước khi tin nó.** Mỗi cơ chế an toàn (idempotency, outbox, graceful shutdown...) phải được _cố ý phá_ một lần để thấy nó chặn được lỗi. Chưa thấy nó cứu mình thì chưa biết nó có hoạt động không.
2. **Đo trước, tối ưu sau.** Không thêm cache, replica, hay index "cho chắc" — thêm khi có số đo chỉ ra chỗ chậm. Đây cũng là cách tiết kiệm tài nguyên.
3. **Một service chạy đúng end-to-end tốt hơn năm service chạy dở.** Làm `catalog` hoàn chỉnh (test, log, metric, deploy) rồi mới sang service tiếp theo — service sau sẽ copy khuôn đó.
4. **Contract trước, code sau.** Viết `.proto`/GraphQL schema, review nó, rồi mới sinh code. Đổi contract sau khi frontend đã dùng đắt hơn nhiều.
5. **PR nhỏ, mỗi PR một trạng thái chạy được.** Đúng như bên frontend.
6. **Không mock database trong test.** Chạy Postgres thật bằng testcontainers. Mock DB làm test xanh trong khi migration thật hỏng.

---

## Từ vựng cần hiểu trước khi bắt đầu

| Khái niệm                                      | Nghĩa                                                                                                                                                                                                       |
| ---------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Idempotent**                                 | Làm một lần hay mười lần cho cùng kết quả. `SET x = 5` idempotent; `x = x + 1` thì không                                                                                                                    |
| **At-least-once delivery**                     | Broker đảm bảo event tới _ít nhất_ một lần — nghĩa là có thể tới hai lần. Bên nhận phải tự chống trùng                                                                                                      |
| **Saga**                                       | Chuỗi bước qua nhiều service, mỗi bước có hành động bù trừ nếu bước sau thất bại. Thay cho transaction khi dữ liệu nằm ở nhiều DB                                                                           |
| **Outbox**                                     | Bảng trong DB của service, ghi event cùng transaction với dữ liệu, rồi mới publish. Chống "ghi DB xong mà mất event"                                                                                        |
| **Cache-aside**                                | App tự đọc cache → miss thì đọc DB → ghi lại cache. Cache không tự biết gì về DB                                                                                                                            |
| **Cache stampede**                             | Key nóng hết hạn, hàng nghìn request cùng miss và cùng đập vào DB một lúc                                                                                                                                   |
| **Hot row**                                    | Một dòng DB bị rất nhiều transaction tranh nhau khoá (tồn kho sản phẩm đang flash sale)                                                                                                                     |
| **p50 / p95 / p99**                            | 50% / 95% / 99% request nhanh hơn con số này. p99 mới là thứ người dùng xui xẻo cảm nhận — trung bình che giấu nó                                                                                           |
| **SLO / error budget**                         | Mục tiêu chất lượng (ví dụ 99,5% thành công) / phần 0,5% được phép lỗi. Hết budget thì ngừng ra tính năng, tập trung ổn định                                                                                |
| **Liveness / Readiness**                       | Process còn sống không / đã sẵn sàng nhận traffic chưa. (Trên k8s: liveness fail → restart, readiness fail → rút khỏi load balancer. Trên Docker: `healthcheck` chỉ đánh dấu `unhealthy`, không tự restart) |
| **N+1 / DataLoader**                           | Lấy danh sách 20 món rồi lấy thông tin phụ của từng món → 1 + 20 lần gọi. DataLoader gom 20 lần đó thành 1 lần gọi batch trong cùng request                                                                 |
| **Trusted documents**                          | Danh sách query GraphQL đã đăng ký sẵn lúc build client; production chỉ chạy query trong danh sách này, từ chối query lạ                                                                                    |
| **Kafka: partition / offset / consumer group** | Topic chia thành nhiều partition, mỗi partition là một log có thứ tự. Offset là vị trí đã đọc tới. Các consumer cùng group chia nhau partition; mỗi partition chỉ một consumer trong group đọc              |
| **Consumer lag**                               | Số message đã vào Kafka nhưng consumer chưa xử lý xong — chỉ số chính cho biết luồng có đang theo kịp không                                                                                                 |
| **Strategy pattern**                           | Hành vi thay được sau một interface chung, chọn implementation lúc chạy — ví dụ `payment.Provider`, `Sender` OTP (`backend-plan.md` §10.2)                                                                  |
| **Adapter pattern**                            | Bọc một API/thư viện bên ngoài (Redis, Dragonfly...) thành interface nội bộ ổn định, để đổi bên ngoài mà không sửa code gọi (`backend-plan.md` §10.2)                                                       |
| **Dependency Inversion**                       | Lớp nghiệp vụ (`service/`) định nghĩa interface nó cần; lớp kỹ thuật (`repository/`) implement interface đó — nghiệp vụ không phụ thuộc chi tiết kỹ thuật (`backend-plan.md` §10.1)                         |
| **Backpressure**                               | Khi quá tải, từ chối sớm (429/503) thay vì nhận hết rồi chậm dần tới chết                                                                                                                                   |

---

## Giai đoạn B0 — Nền repo & môi trường local

### Bước B0.1 — `go.mod` trong `backend/`

**Làm gì**: `go mod init` **trong thư mục `backend/`**, không phải ở gốc repo — vì phần còn lại của repo (`apps/storefront`) không phải code Go, đặt `go.mod` ở gốc sẽ khiến module path trỏ vào cả những thứ không liên quan. Module path = URL repo + hậu tố `/backend` (ví dụ `github.com/<user>/<repo>/backend`). Tạo thư mục `backend/services/`, `backend/libs/` theo đúng cấu trúc đã chốt. Directive `go` ghi đúng bản patch (`go 1.x.y`) — từ Go 1.21 trở đi, chính dòng `go` này (không cần thêm dòng `toolchain` riêng nếu trùng bản đang cài) đã đóng vai trò pin bản Go, nhờ `GOTOOLCHAIN=auto` tự tải đúng bản khi máy khác có bản thấp hơn.
**Xong khi**: Từ trong `backend/`: `go build ./...` chạy sạch (chỉ có warning vô hại "matched no packages" vì chưa có file `.go`); `go vet ./...` báo "no packages to vet" — đây **không phải lỗi**, chỉ là hành vi của Go khi chưa có gói nào để kiểm, sẽ tự hết khi có service đầu tiên ở B1.5. Lưu ý: các lệnh `go build`/`go test`/`go vet` phải chạy với cwd là `backend/` (hoặc dùng `go -C backend ...`), không chạy được `./...` từ gốc repo vì `go.mod` không nằm ở đó.
**Vì sao**: Một module duy nhất là điều kiện để Gazelle hoạt động trơn (`backend-plan.md` §1). Đặt trong `backend/` thay vì gốc repo giữ ranh giới Go tách bạch khỏi phần frontend — không có tác động kỹ thuật (Go/Bazel không quan tâm độ sâu thư mục), nhưng module path tự nói đúng phạm vi của nó. Chốt module path ngay từ đầu vì đổi sau phải sửa mọi dòng import.
**Tìm hiểu sâu**: Go modules — `go.mod`, `go.sum`, MVS (Minimal Version Selection: vì sao Go chọn bản _thấp nhất_ thoả mãn mọi yêu cầu, khác npm). Đọc: Go Modules Reference.

### Bước B0.2 — Hạ tầng local bằng docker-compose

**Làm gì**: `infra/docker-compose.yml` chạy **Postgres (bật sẵn extension `pg_stat_statements` — các bước sau dùng nó để đếm query), cache, NATS (bật JetStream)**. Cache chọn bằng biến môi trường trong compose (ví dụ `CACHE_IMAGE`): **Redis** mặc định, đổi sang **Dragonfly** không cần sửa gì khác (`backend-plan.md` §4.4). Service Go chạy native bằng `go run` trên máy, không đóng container khi dev.
**Xong khi**: `docker compose up -d` → kết nối được Postgres bằng `psql`, `redis-cli ping` trả `PONG`, `nats` CLI publish/subscribe được một message.
**Vì sao**: Đóng container mọi service chỉ để dev là tốn RAM và chậm vòng build-sửa-chạy. Chỉ container hoá phần hạ tầng stateful; code Go chạy native thì build/debug nhanh nhất.
**Tìm hiểu sâu**: Volume của Docker — vì sao xoá container không mất dữ liệu Postgres, còn `docker compose down -v` thì mất.

### Bước B0.3 — Lint & định dạng

**Làm gì**: `golangci-lint` với file cấu hình ở root (bật tối thiểu: `errcheck`, `govet`, `staticcheck`, `gosec`, `revive`). Pre-commit chạy `gofmt` + lint cho file `.go` đã stage.
**Xong khi**: Cố ý viết một dòng bỏ qua lỗi (`f.Close()` không kiểm tra err) → lint báo lỗi, commit bị chặn.
**Vì sao**: `errcheck` bắt đúng loại bug Go hay gặp nhất: lỗi trả về bị lờ đi.
**Lưu ý**: `CLAUDE.md` đã ghi pre-commit hiện chỉ nằm trong `apps/storefront/` và "chỉ cân nhắc orchestrator ở root khi `backend/services/*` thật sự cần pre-commit" — **đây chính là lúc đó**. Đọc lại mục "Pre-commit hook" trong `CLAUDE.md` trước khi quyết định cách gộp.
**Đã làm**: hook chung `.githooks/pre-commit` (shell thuần, `git config core.hooksPath .githooks`) chạy lint-staged của storefront rồi `backend/scripts/pre-commit.sh`; bỏ husky. `golangci-lint` v2.14.0 pin qua `go run` (`backend/scripts/lint.sh`), cấu hình `backend/.golangci.yml` — nằm trong `backend/` chứ không ở gốc repo, theo `go.mod`. Chỉ kiểm tra, không tự sửa. Đã thử bằng `git commit` thật: file Go bỏ qua lỗi `f.Close()` → bị chặn (`errcheck`, kèm `gofmt`, `gosec`, `revive`); file `.ts` sai cú pháp → vẫn bị lint-staged chặn qua hook mới.

### Bước B0.4 — Bazel + Gazelle cho Go

**Làm gì**: `MODULE.bazel` (bzlmod), `.bazelversion`, `rules_go`, Gazelle. Chạy Gazelle sinh `BUILD.bazel`.
**Xong khi**: `bazel build //backend/services/...` và `go build ./...` **cùng** chạy được. Đổi một dòng import, chạy lại Gazelle → BUILD file tự cập nhật.
**Vì sao**: Giữ được cả hai đường: học/dev bằng `go` chuẩn, CI/image bằng Bazel.
**Tìm hiểu sâu**: Hermetic build là gì, vì sao Bazel cache được kết quả build giữa các máy. Đọc: tài liệu `rules_go` và Gazelle; phần "visibility" của Bazel.

### Bước B0.5 — Protobuf với `buf`

**Làm gì**: `backend/libs/proto/buf.yaml`, bật `buf lint`. Viết một file proto nhỏ (`health/v1`) để thử luồng sinh code `connect-go`.
**Xong khi**: `buf lint` sạch; cố ý xoá một trường khỏi message rồi chạy `buf breaking` so với nhánh main → bị báo breaking change.
**Vì sao**: Contract đổi âm thầm là nguồn lỗi khó tìm nhất giữa các service. `buf breaking` biến nó thành lỗi CI rõ ràng.
**Tìm hiểu sâu**: Vì sao trong Protobuf **không bao giờ được tái sử dụng số thứ tự trường** (field number) đã xoá — dùng `reserved`.

---

### Bước B0.6 — Vault (làm sớm, trước B1.1)

**Làm gì**: Vault chạy giống production (raft, unseal Shamir 3/5), audit log ra file, database secrets engine cấp user Postgres tạm cho `<svc>-app`/`<svc>-migrator` của cả 7 service, AppRole + Vault Agent cho `catalog` ghi credential ra file (`backend-plan.md` §9.6).
**Xong khi** (`infra/scripts/vault.sh verify`, không in secret nào):

- Agent ghi được file; Postgres có user `v-approle-catalog-...` có hạn 1 giờ, là thành viên `catalog_app`.
- Kết nối `catalog` bằng credential đó được; `CREATE TABLE` → `permission denied`; `\c cart` → `permission denied`.
- Mật khẩu ban đầu của `vault_admin` bị từ chối (Vault đã xoay) — kiểm tra **qua mạng Docker**, không qua `127.0.0.1` trong container Postgres (image mặc định `trust` loopback, kiểm tra mật khẩu ở đó không chứng minh gì).
- Khởi động lại Vault → sealed, nhưng credential đã cấp vẫn kết nối được tới khi hết hạn.

**Vì sao làm trước B1.1**: B1.1 chốt cách service đọc secret (`_FILE`), nên dựng nguồn cấp secret thật trước để hợp đồng đó được kiểm chứng ngay, không phải đoán.
**Tìm hiểu sâu**: Shamir's Secret Sharing; vì sao "secret zero" (thứ dùng để lấy mọi secret khác — ở đây là `secret_id` của AppRole) là bài toán không biến mất, chỉ chuyển chỗ. Đọc: tài liệu Vault về AppRole "pull vs push" và response wrapping.

## Giai đoạn B1 — `backend/libs/go-common` + service mẫu

### Bước B1.1 — Config từ biến môi trường, đặt tên có namespace

**Làm gì**: Struct config có kiểu, đọc từ env, **fail ngay khi khởi động** nếu thiếu biến bắt buộc. Tên biến theo namespace `<SERVICE>_<THÀNH_PHẦN>_<KEY>` (`backend-plan.md` §9.6) — ví dụ `CATALOG_DATABASE_URL_FILE`, `CATALOG_CACHE_TTL_SECONDS`, không phải `DATABASE_URL` trần; ngoại lệ là biến đã có tên chuẩn của thư viện ngoài (`GOMEMLIMIT`, `OTEL_EXPORTER_OTLP_ENDPOINT`) thì giữ nguyên. Secret chỉ qua file (`_FILE`, do Vault Agent ghi — B0.6). Có `.env.example` liệt kê tên biến (không có giá trị thật).
**Xong khi**: Chạy service thiếu `CATALOG_DATABASE_URL_FILE` → thoát ngay với lỗi nêu đúng tên biến, không chạy tiếp rồi chết lúc có request đầu tiên. Đem `.env.example` của `catalog` và của `order` đặt cạnh nhau → không có hai biến cùng tên nhưng khác ý nghĩa.
**Đã làm**: `backend/libs/go-common/config` bọc `caarlos0/env` v11.4.1 (0 dependency). `config.Load[T](service)` đọc struct phẳng, gom mọi biến thiếu/sai vào **một** lỗi nêu tên biến đầy đủ (thư viện chỉ nêu tên field Go — lớp bọc đổi lại). Hai kiểu secret: `config.Secret` (đọc nội dung một lần; `%v`/`%#v`/JSON/`slog` đều ra `[REDACTED]`, lấy giá trị bằng `Reveal()`) và `config.SecretFile` (chỉ giữ đường dẫn, kiểm tra đọc được lúc khởi động, `Read()` đọc nội dung hiện tại — cho credential Vault xoay vòng). Đặt secret thẳng qua env (bản không `_FILE`) → từ chối khởi động. `.env.example` **sinh từ struct** bằng `config.Example[T]` (hook chặn việc tự ghi file `.env*`; service có lệnh in ra từ B1.5, người vận hành ghi file). Không trùng tên giữa các service được bảo đảm bằng tiền tố và có test (`TestVarsOfDifferentServicesNeverCollide`). 13 test, coverage 91%; đã chạy thử một `main` tạm với 4 môi trường (thiếu biến, sai kiểu + file không tồn tại, secret thẳng qua env, hợp lệ).
**Vì sao**: Mô hình 12-factor — cùng một image chạy ở dev/staging/prod, chỉ khác biến môi trường. Namespace theo service là thứ chặn lỗi copy nhầm `.env.example` giữa 8 service — lỗi kiểu này hợp lệ cú pháp nên không có công cụ nào tự bắt được, phải chặn từ cách đặt tên.
**Tìm hiểu sâu**: The Twelve-Factor App (mục Config).

### Bước B1.2 — Logger có cấu trúc, cùng schema cho mọi service

**Làm gì**: Dùng `log/slog` (stdlib), output JSON, theo đúng schema trường ở `backend-plan.md` §8.1 (`timestamp`, `level`, `service`, `env`, `msg`, `trace_id`/`span_id`, `request_id`, `error` khi có, id nghiệp vụ khi liên quan). Viết **một** constructor `logging.New(service string) *slog.Logger` trong `backend/libs/go-common/logging` — gắn sẵn `service`/`env`, và một middleware HTTP + interceptor gRPC tự gắn `request_id`/`trace_id` vào context, không để mỗi handler tự truyền tay. Bộ lọc chặn cứng các tên trường nhạy cảm (số điện thoại, token...) trước khi ghi ra — lưới an toàn, không chỉ dựa vào tự giác của người viết code sau này (`backend-plan.md` §6.3). Không bao giờ log token, mật khẩu, số điện thoại đầy đủ.
**Xong khi**:

- Gọi một request → một dòng log JSON có đủ `service`, `env`, `msg`, `request_id`, `trace_id`, `span_id` (chuỗi rỗng chấp nhận được cho `trace_id` trước khi bật tracing ở B10, nhưng trường phải luôn có mặt).
- Viết thêm một service mẫu thứ hai (hoặc test tự tạo hai logger với `service` khác nhau), so sánh log của cả hai bằng mắt: **tên trường giống hệt nhau**, chỉ giá trị `service` khác — không service nào tự đặt tên trường riêng.
- Cố tình gọi `logger.Info("...", "phone", "0901234567")` → bị bộ lọc chặn/che (`"phone":"[REDACTED]"` hoặc bị từ chối ghi), không lọt ra log thô.

**Vì sao**: Log dạng text không lọc/đếm được khi có hàng triệu dòng. Log JSON thì VictoriaLogs truy vấn được như database — nhưng chỉ khi tên trường nhất quán; nhất quán được vì tất cả **bắt buộc đi qua một constructor dùng chung**, không phải vì mỗi dev nhớ đúng quy ước.
**Đã làm**: `backend/libs/go-common/logging` — `logging.New(w, logging.Config{Service, Env, Level})` (thêm `w io.Writer` để test được, `Env` phải là `dev`/`staging`/`prod`, `Level` mặc định INFO). Đổi khoá `time` của slog thành `timestamp` (UTC). Trường `source` = `"file:dòng"` nơi gọi log, đường dẫn tương đối từ gốc module (slog mặc định ghi đường dẫn tuyệt đối trên máy build; đã kiểm tra cả khi build `-trimpath`); benchmark: +0,44 µs, +380 B mỗi dòng. Handler bọc ngoài tự thêm `request_id`/`trace_id`/`span_id` từ context vào **mọi** dòng (rỗng nếu không có). Bộ lọc che giá trị theo tên trường: khoá (không phân biệt hoa thường, `-` như `_`) bằng hoặc kết thúc bằng `_` + một trong `phone`, `email`, `address`, `password`, `otp`, `token`, `authorization`, `cookie`, `date_of_birth`, `baby_name`… — kể cả trong `slog.Group`; `config.Secret` (B1.1) tự che dưới mọi tên khoá. `logging.Middleware` (net/http): lấy `X-Request-Id` nếu an toàn (`[A-Za-z0-9._-]{1,64}`, chống chèn log) hoặc sinh UUIDv4, trả lại trong response, ghi **một** dòng `http request` mỗi request (`method`, `path` — **không** query string, `status`, `duration_ms`; 5xx là `ERROR`, 4xx là `INFO`). **Không làm interceptor gRPC riêng**: handler của `connect-go` là `http.Handler` nên middleware này phủ luôn gRPC phía server; truyền `request_id` khi *gọi đi* là interceptor phía client — làm ở B2.4 cùng lúc thêm dependency `connect`. Giới hạn đã biết: sau `logger.WithGroup(...)` ba trường id nằm trong group đó — dùng `slog.Group` cho thuộc tính, không `WithGroup` cho logger của request. 16 test, coverage 91%; đã chạy một server HTTP thật và đọc log ra.

### Bước B1.3 — Bộ khởi động server + graceful shutdown

**Làm gì**: Hàm dùng chung khởi động HTTP/gRPC server, bắt `SIGTERM`, ngừng nhận request mới, chờ request đang chạy xong (có timeout), đóng kết nối DB, rồi thoát. Dùng `errgroup` để chạy nhiều goroutine và dừng tất cả khi một cái lỗi.
**Xong khi**: Tạo endpoint giả chậm 5 giây, gọi nó rồi gửi `SIGTERM` ngay → request vẫn trả kết quả đầy đủ trước khi process thoát.
**Vì sao**: Mỗi lần deploy, Docker (`docker stop`, `compose up` tạo lại container) — và sau này k8s — gửi `SIGTERM` cho container cũ. Không có graceful shutdown → mỗi lần deploy làm rơi request đang chạy, người dùng thấy lỗi ngẫu nhiên đúng lúc deploy.
**Tìm hiểu sâu**: `context` trong Go — hủy lan truyền qua cây goroutine. Đọc: Go blog "Go Concurrency Patterns: Context"; tài liệu `golang.org/x/sync/errgroup`.

### Bước B1.4 — `/livez` và `/readyz`

**Làm gì**: `/livez` chỉ trả 200 nếu process còn chạy. `/readyz` kiểm tra Postgres ping được (có timeout ngắn).
**Xong khi**: Tắt Postgres → `/readyz` trả 503, `/livez` vẫn 200.
**Vì sao**: Nếu liveness kiểm tra DB, DB chậm 10 giây sẽ khiến k8s restart **toàn bộ pod cùng lúc** — biến sự cố nhỏ thành sập hoàn toàn. Giai đoạn chạy Docker (B9) dùng `/readyz` cho `healthcheck` của compose; lưu ý Docker **không tự restart container chỉ vì `unhealthy`** — `restart: unless-stopped` chỉ kích hoạt khi process thoát. Vì vậy service phải tự thoát (exit ≠ 0) khi gặp lỗi không tự hồi phục được, thay vì treo ở trạng thái hỏng.

### Bước B1.5 — Service mẫu chạy trọn

**Làm gì**: `backend/services/catalog` với `cmd/server/main.go` chỉ lắp ráp các phần trên + một endpoint `Ping`. Image build bằng `rules_oci` trên nền distroless.
**Xong khi**: `bazel run` ra image, `docker run` image đó → `/readyz` 200. Kiểm tra dung lượng image (thường chỉ khoảng 10–20 MB).
**Vì sao**: Service này là **khuôn** mà 7 service sau copy. Làm kỹ ở đây, tiết kiệm công ở mọi chỗ khác.
**Tìm hiểu sâu**: Vì sao binary Go static + distroless nhỏ và an toàn (không có shell, không có package manager để kẻ tấn công dùng).

### Bước B1.6 — Khoá Clean Architecture bằng CI, không phải bằng lời hứa

**Làm gì**: Theo `backend-plan.md` §10.1 (bắt buộc, không tuỳ chọn) — hai việc, làm cùng lúc để việc sau kiểm chứng việc trước:

1. **Cấu hình `depguard` trong `golangci-lint`** (file cấu hình chung ở root, B0.3) chặn cứng theo package:
   - `internal/model` không được import bất kỳ package nào khác trong module này (vòng trong cùng).
   - `internal/service` không được import `net/http`, `connectrpc.com/connect`, package do `sqlc` sinh (`internal/repository/sqlc` hoặc tương đương), hay driver `pgx` — chỉ được import `internal/model` và interface do chính nó khai báo.
   - `internal/repository` không được import `internal/handler`.
2. Thêm vào `backend/services/catalog` một use case thật đầu tiên (ví dụ `GetProduct`) xuyên đủ 3 lớp: `handler/` (parse request, gọi `service`, map lỗi), `service/` (định nghĩa interface `ProductRepository` nó cần, gọi qua interface đó), `repository/` (implement interface bằng `sqlc`).

**Xong khi**:

- Cố tình thêm `import "net/http"` vào một file trong `internal/service` → `golangci-lint run` **fail ngay**, không phải chờ code review phát hiện. Đây là bài kiểm chứng minh mục (1) thật sự chặn được, không chỉ là cấu hình để đó.
- Viết unit test cho `service.GetProduct` bằng một **mock tay** (struct nhỏ implement `ProductRepository`, trả dữ liệu giả) — chạy được **không cần Postgres, không cần Docker**, dưới 100ms.
- Xoá tạm `repository/product.go` → `go build ./internal/service/...` vẫn qua (chứng minh `service` không phụ thuộc `repository` cụ thể, chỉ phụ thuộc interface).
- CI (khi có ở B9.4) chạy đúng `golangci-lint` này cho mọi PR — vi phạm boundary là build đỏ, không phải warning bị lờ đi.

**Vì sao**: "Bắt buộc Clean Architecture" mà không có gì chặn ở CI chỉ là một câu trong tài liệu — qua vài PR dưới áp lực deadline, ai đó import thẳng `sqlc` vào `service` cho nhanh, và ranh giới vỡ dần không ai nhận ra cho tới khi đã lan ra cả 8 service. `depguard` biến luật kiến trúc thành lỗi build, giống cách `errcheck` (B0.3) biến "quên kiểm tra lỗi" thành lỗi build. 7 service sau copy nguyên khuôn `catalog`, nên làm đúng cơ chế ép buộc ở đây là làm đúng một lần cho cả tám.
**Tìm hiểu sâu**: Dependency Inversion Principle (chữ D trong SOLID) — vì sao "ai định nghĩa interface" quan trọng hơn "interface nằm ở đâu". Đọc: Uncle Bob, "The Clean Architecture" (bài gốc trên blog) và "The Dependency Inversion Principle"; tài liệu `depguard` — cách khai báo rule theo package prefix.

---

## Giai đoạn B2 — `catalog`

### Bước B2.1 — Schema `catalog` (làm trước mọi thứ khác)

**Làm gì**: Migration đầu tiên theo đúng `database-design.md` §2.2 (trừ `reviews` — B7.5) + bảng hạ tầng §1.1: thương hiệu, danh mục (có `path`), sản phẩm + bản dịch + lịch sử slug + `product_stats`, **trục biến thể + SKU + combo**, lịch giá, **kho (một kho mặc định), tồn kho theo (kho, SKU), lô hàng có hạn dùng**, phiếu giữ kho, `lot_allocations`, sổ cái `inventory_movements`. Cột **`promotion_restricted`** trên `products` (sữa công thức cho trẻ dưới 24 tháng không được khuyến mãi — `backend-plan.md` §13). Tiền là `bigint`, ID là UUIDv7. Role runtime bị `REVOKE UPDATE, DELETE` trên các bảng chỉ-ghi-thêm (`database-design.md` §1).
**Công cụ đã có sẵn** (`infra/README.md`, mục "Database tooling"): database `catalog` + role `catalog_migrator`/`catalog_app` đã được tạo lúc init; viết DDL mong muốn vào `backend/services/catalog/schema/*.sql` → `infra/scripts/schema.sh catalog diff <tên>` sinh migration goose → **đọc lại và sửa tay** (REVOKE cho bảng chỉ-ghi-thêm, `EXCLUDE`… công cụ có thể không sinh đủ) → `infra/scripts/migrate.sh catalog up`. Binary `cmd/migrate` của service (nhúng migration, dùng cho deploy) vẫn là việc của bước này.
**Xong khi**:

- Chạy migration lên/xuống (`goose up` rồi `goose down`) không lỗi.
- Chèn cùng một slug cho hai sản phẩm cùng locale → DB từ chối. `UPDATE inventory SET reserved = on_hand + 1` → DB từ chối.
- Gán cho một SKU giá trị "800g" của trục "Dung tích" nhưng khai là trục "Màu" → DB từ chối (FK ghép).
- Hai lịch giá chồng thời gian cho cùng SKU → DB từ chối (`EXCLUDE`).
- Role runtime chạy `UPDATE inventory_movements ...` → `permission denied`.

**Vì sao**: Nút đổi ngôn ngữ cần slug của mọi locale cho cùng một sản phẩm. Kho theo `warehouse_id` và lô theo hạn dùng phải có **trước** khi có dữ liệu thật: thêm sau là đổi khoá chính của bảng nóng nhất hệ thống và backfill lô cho hàng đã bán (`database-design.md` §2.1).
**Tìm hiểu sâu**: So sánh UUIDv4 / UUIDv7 / ID tự tăng về hiệu năng index B-tree. Đọc: tài liệu PostgreSQL về index; sách "Designing Data-Intensive Applications" (Kleppmann), chương 3.

### Bước B2.2 — Seed dữ liệu từ mock của frontend

**Làm gì**: Script seed nạp 12 sản phẩm trong `apps/storefront/lib/mock/products.ts` vào DB, **giữ đúng id** (`p1`… ánh xạ sang UUID cố định), thêm bản dịch tiếng Anh, mỗi sản phẩm ít nhất một SKU, tồn kho ở kho mặc định kèm một lô (sữa/thực phẩm có hạn dùng).
**Xong khi**: Query ra đủ 12 sản phẩm, mỗi cái có 2 dòng bản dịch (vi + en) với slug khác nhau.
**Vì sao**: Frontend đổi từ mock sang API sẽ so được kết quả 1-1 — sai ở đâu thấy ngay.

### Bước B2.3 — Repository bằng `sqlc`

**Làm gì**: Viết SQL trong `queries/*.sql`, `sqlc generate` ra code Go. Query theo slug + locale, danh sách theo danh mục có phân trang **cursor**.
**Xong khi**: Integration test (testcontainers, Postgres thật) cho từng query đều xanh; chạy `go test -race`.
**Vì sao**: Viết SQL tay nghĩa là biết chính xác DB chạy gì — điều kiện để đọc được `EXPLAIN` sau này.
**Tìm hiểu sâu**: Vì sao phân trang `OFFSET 100000` chậm còn cursor (`WHERE id > $last ORDER BY id LIMIT 20`) thì không. Chạy `EXPLAIN ANALYZE` cả hai để tự thấy.

### Bước B2.4 — Service layer + gRPC API

**Làm gì**: `backend/libs/proto/catalog/v1/catalog.proto`: `GetProduct`, `ListProducts`, `ListCategories`, `GetPrices` (dùng cho `cart`/`order` sau này), và bản **batch** `GetProducts(ids)`, `GetCategories(ids)` cho DataLoader của gateway (B3.3). Implement bằng `connect-go`.
**Xong khi**: Gọi được bằng `buf curl` (hoặc `grpcurl`) và nhận dữ liệu đúng cho cả `vi` và `en`.
**Vì sao**: `GetPrices` phải có ngay từ đầu vì cơ chế bảo vệ giá (`backend-plan.md` §5.5) phụ thuộc vào nó.

### Bước B2.5 — Tìm kiếm tiếng Việt không dấu

**Làm gì**: Bật extension `unaccent` + `pg_trgm`. `unaccent()` không dùng thẳng trong index được (nó là `STABLE`, không phải `IMMUTABLE`) → bọc trong hàm `IMMUTABLE` tự khai báo hoặc lưu tên đã bỏ dấu vào cột riêng, rồi đặt index GIN lên đó. Thêm `SearchProducts`.
**Xong khi**:

- Gõ "sua cong thuc" ra "Sữa công thức…".
- Gõ **sai chính tả thật** ("sua cong thuk", "sưa công thứ") vẫn ra đúng sản phẩm — đây mới là thứ kiểm tra `pg_trgm`. (Gõ thiếu dấu thì `unaccent` đã lo, không chứng minh được khả năng chịu lỗi gõ.)
- Seed thêm **~50.000 sản phẩm giả** rồi mới chạy `EXPLAIN ANALYZE`: thấy dùng index. Với 12 dòng, Postgres luôn chọn quét toàn bảng vì nhanh hơn — `EXPLAIN` trên bảng nhỏ không nói lên gì.
  **Tìm hiểu sâu**: Trigram là gì và vì sao nó chịu được lỗi gõ sai. Đọc: tài liệu PostgreSQL `pg_trgm`.

### Bước B2.6 — Cache-aside

**Làm gì**: Cache chi tiết sản phẩm theo `(id, locale)`, TTL vài phút; **không cache giá và tồn kho** (hoặc TTL vài giây). Dùng `singleflight` chống stampede. Service tự xoá key khi ghi, **sau khi commit**. Client cache có timeout kết nối/đọc ngắn (~50–100 ms).
**Xong khi**:

1. **Stampede**: xoá key của một sản phẩm khỏi cache, reset `pg_stat_statements`, rồi bắn **1.000 request đồng thời** (không phải tuần tự) vào sản phẩm đó → Postgres chỉ nhận ~1 query. (Gọi tuần tự 1.000 lần thì chỉ kiểm tra được cache, không kiểm tra được `singleflight` — vì từ lần thứ 2 đã có cache.)
2. **Tắt cache** → API vẫn trả đúng, chỉ chậm hơn.
3. **Làm cache chậm** (ví dụ `tc netem` thêm 2 giây trễ, hoặc tạm dừng container cache bằng `docker pause`) → request vẫn trả trong khoảng timeout của cache cộng thời gian đọc DB, không treo 2 giây. Cache _chậm_ nguy hiểm hơn cache _chết_, vì không ai kêu lỗi.

**Vì sao**: Kiểm tra (2) quan trọng hơn (1). Cache làm hệ thống sập theo khi cache chết là cache sai thiết kế.
**Tìm hiểu sâu**: Các chiến lược cache (cache-aside, write-through, write-behind) và khi nào dùng cái nào.

### Bước B2.7 — Tồn kho nguyên tử

**Làm gì**: `Reserve`, `Commit`, `Release`, `Restock` và sweeper **đúng theo các câu SQL ở `database-design.md` §2.4** (lý do ở `backend-plan.md` §5.1–§5.2): khoá dòng tồn kho theo thứ tự `sku_id` trước; ghi phiếu trước rồi mới trừ kho; **"hồi sinh" phiếu đã bị nhả** khi giữ lại; trả về `touched` + `reserved`. `Commit` phân bổ lô theo FEFO và ghi `lot_allocations`; `Commit` trên phiếu đã nhả trả `RESERVATION_EXPIRED`. Combo được tách thành SKU thành phần (cộng dồn dòng trùng) trước khi giữ kho. Sweeper nhả phiếu HELD quá `expires_at + 40 phút`. Job đối chiếu kiểm hai bất biến: `reserved = SUM(phiếu HELD)` và `on_hand = SUM(on_hand của các lô)`.
**Xong khi**:

- Bắn **200 goroutine cùng reserve** (mỗi goroutine một `order_id`) một SKU tồn kho 50 → đúng 50 thành công, 150 bị từ chối, `reserved` không bao giờ vượt `on_hand`. Chạy test 20 lần liền đều đúng.
- Gọi `Reserve` cùng một `order_id` **3 lần** (mô phỏng timeout rồi retry) → `reserved` chỉ tăng **đúng 1 lần**, cả 3 lần đều trả **thành công**. Thử viết phiên bản "trừ kho trước, ghi phiếu sau" để thấy test fail.
- **Giữ lại sau khi bị nhả**: Reserve → Release (mô phỏng sweeper) → Reserve lại cùng `order_id` → `reserved` **tăng lại** và phiếu về HELD. Thử viết phiên bản `ON CONFLICT DO NOTHING` để thấy test fail: lần giữ lại báo "thành công" mà không giữ gì — chính là lỗi "đã trả tiền mà không có hàng".
- Một đơn khác đặt vượt tồn kho → `OUT_OF_STOCK` **và không còn phiếu nào của đơn đó trong DB** sau khi rollback.
- Gọi `Release` **3 lần** → kho chỉ được nhả 1 lần. `Release` rồi `Commit` → `RESERVATION_EXPIRED`, không phải "thành công" lặng lẽ.
- Hai đơn cùng chứa SKU A và B, một đơn liệt kê A trước, đơn kia B trước, reserve song song 100 lần → không có deadlock.
- **FEFO**: một SKU có lô hết hạn 03/2027 và lô hết hạn 12/2026 → `Commit` lấy lô 12/2026 trước; lô đã quá hạn không bao giờ được xuất. Truy vấn "đơn nào đã nhận lô X" trả đúng.
- **Combo**: combo gồm 2×A + 1×B, đặt 3 combo → giữ 6×A và 3×B; hết B thì cả combo `OUT_OF_STOCK`.
- `Restock` cùng một đơn 3 lần → `on_hand` của đúng lô đã xuất chỉ cộng 1 lần.
- Sửa tay `inventory.reserved` hoặc `on_hand` của một lô → job đối chiếu báo lệch.
- Tạo phiếu với `expires_at` đã qua 40 phút → sweeper tự nhả.

**Vì sao**: Đây là bug mất tiền thật. Test đồng thời là cách duy nhất phát hiện race condition — test tuần tự luôn xanh.
**Tìm hiểu sâu**: Isolation level của Postgres (Read Committed vs Serializable), row-level lock, `ON CONFLICT ... DO UPDATE ... WHERE`. Thử viết phiên bản sai (đọc rồi mới trừ ở Go) để tự thấy test fail.

### Bước B2.8 — Đổi được cache giữa Redis và Dragonfly

**Làm gì**: Mọi truy cập cache đi qua `backend/libs/go-common/cache` (**Adapter pattern** — `backend-plan.md` §10.2: code nghiệp vụ gọi `cache.Get`/`cache.Set`, không biết bên dưới là Redis hay Dragonfly), theo 5 quy tắc tương thích ở `backend-plan.md` §4.4 (chỉ lệnh cốt lõi, không module, Lua script khai báo đủ `KEYS[]`, không cluster). Test tích hợp của package này chạy **hai lượt**: một lượt trên Redis, một lượt trên Dragonfly (testcontainers). Các script Lua của rate limit (B3.6) và cổng lọc flash sale cũng nằm trong bộ test này khi được viết.
**Xong khi**:

- Test của package cache xanh trên **cả Redis lẫn Dragonfly**.
- Đổi `CACHE_IMAGE` trong compose sang Dragonfly, khởi động lại → toàn bộ test B2.6 (stampede, tắt cache) vẫn đạt, không sửa dòng code nào.
- Cố ý viết một script Lua tự ghép tên key bên trong (không qua `KEYS[]`) → chạy được trên Redis nhưng **bị Dragonfly từ chối** — tự thấy vì sao quy tắc số 3 tồn tại, rồi sửa lại cho đúng.

**Vì sao**: "Có thể đổi server" chỉ đúng khi có test chạy trên cả hai. Không có test, lần đầu thử đổi (thường là đúng lúc flash sale, khi đang cần nhất) sẽ là lần phát hiện ra một lệnh không tương thích.
**Tìm hiểu sâu**: Giao thức RESP của Redis; mô hình một luồng của Redis và vì sao nó vẫn nhanh; kiến trúc shared-nothing nhiều luồng của Dragonfly. Đọc: tài liệu Dragonfly phần "Redis compatibility".

### Bước B2.9 — Feature flag / kill switch bằng Unleash

**Làm gì**: Theo `backend-plan.md` §9.6 — **không tự viết cơ chế flag**, dùng **Unleash** (self-hosted, Apache-2.0) ngay từ bước này:

- Thêm container `unleash` vào compose (dev ở B0.2, sẽ mang sang production ở B9.1), cấu hình Postgres backend trỏ vào **một database riêng** trên cùng cụm Postgres đã có (`unleash`, theo đúng quy tắc mỗi service một database + một role, §4.1 — Unleash được coi như một "service" hạ tầng dùng chung, không phải service nghiệp vụ).
- `backend/libs/go-common/flags`: lớp bọc mỏng quanh `unleash-client-go` (SDK chính thức) — expose đúng một hàm `flags.Enabled(ctx, "checkout_enabled")` (**Adapter pattern**, §10.2), cấu hình SDK dùng cache cục bộ trong process + interval polling mặc định (không tự viết lại phần đồng bộ), và **giá trị mặc định khi Unleash không kết nối được** truyền tường minh ở nơi gọi (ví dụ `flags.Enabled(ctx, "checkout_enabled", true)` — mặc định `true` để không tự làm sập checkout chỉ vì Unleash chết).
- Tạo một cờ mẫu (`checkout_enabled`) qua UI của Unleash để kiểm.

**Xong khi**:

- Bật/tắt `checkout_enabled` từ UI của Unleash → gọi `flags.Enabled` từ một service **đang chạy, không restart** → thấy giá trị mới trong vài giây (theo interval polling của SDK), không phải sau khi deploy lại.
- **Tắt hẳn container Unleash** trong lúc service đang chạy → `flags.Enabled` vẫn trả về được (SDK dùng cache cục bộ trong process, rồi fallback về giá trị mặc định truyền vào) — không có request nào bị lỗi hay treo vì Unleash chết.
- Hai instance của cùng một service đọc cùng một cờ → cùng thấy cùng giá trị trong cùng khoảng thời gian polling (không lệch nhau lâu).
- UI của Unleash **không lộ ra Internet công khai** — chỉ vào được qua Tailscale/Cloudflare Access, cùng cách với Grafana (§9.1).

**Vì sao**: Một bảng Postgres tự chế + cache TTL cho flag _nhìn_ đơn giản, nhưng là tự viết lại — bằng tay, không có ai từng chạy production kiểm chứng — đúng phần khó nhất của bài toán này: đồng bộ nhiều instance, không lệch, không tự thành điểm hỏng khi phần lưu trữ chết. Unleash đã giải xong bài đó, có UI, có audit "ai đổi cờ nào lúc nào" sẵn — dùng lại rẻ hơn và ít rủi ro hơn tự build, kể cả phải trả thêm một container.
**Tìm hiểu sâu**: Tài liệu Unleash — mô hình client-side evaluation (SDK tự tải toàn bộ cấu hình flag về rồi đánh giá tại chỗ, không hỏi server mỗi lần check — vì sao cách này nhanh và chịu được server chết tạm thời).

### Bước B2.10 — Trang danh sách: giá hiển thị và "bán chạy"

**Làm gì**: Job cập nhật `products.listing_price` (giá thấp nhất của các SKU đang bán, tính cả lịch giá đang hiệu lực) khi giá SKU đổi và mỗi lúc một lịch giá bắt đầu/kết thúc. Job mỗi phút làm mới `product_stats` (`sold_count` từ `inventory_movements` SALE/RETURN_RESTOCK; `rating_sum`/`rating_count` từ review — tới B7.5 thì có dữ liệu). `ListProducts` lọc theo danh mục (danh mục cha qua `category_path`), độ tuổi, thương hiệu, khoảng giá; sắp theo giá hoặc bán chạy; đếm facet khoảng giá bằng `COUNT(*) FILTER`.
**Xong khi**:

- Seed ~50.000 sản phẩm giả rồi `EXPLAIN ANALYZE`: lọc danh mục + sắp theo giá dùng `products_category_price_idx`; "bán chạy trong danh mục" dùng `product_stats_category_bestseller_idx` — không quét toàn bảng.
- Lọc "0–6 tháng" ra cả sản phẩm "không giới hạn tuổi".
- Một lịch giá flash sale bắt đầu → trong 1 phút `listing_price` đổi; kết thúc → trở lại giá thường.
- Mô phỏng 1.000 lần `Commit` liên tục → `pg_stat_user_tables.n_tup_hot_upd` của `products` không đổi (không còn cập nhật `products` trong `Commit`).

**Vì sao**: Giá bán nằm ở SKU và lịch giá — tính tối thiểu cho từng sản phẩm lúc truy vấn thì không sắp xếp bằng index được. Đưa bộ đếm "đã bán" vào `products` thì mỗi đơn khoá một dòng mà mọi trang danh sách đều đọc (`database-design.md` §2.3).
**Tìm hiểu sâu**: HOT update và vì sao cập nhật một cột có index thì không HOT được; "denormalization có kiểm soát" — lưu bản sao để đọc nhanh, kèm job làm mới và nguồn sự thật rõ ràng.

---

## Giai đoạn B3 — `gateway` (mở khoá frontend Giai đoạn 3)

### Bước B3.1 — GraphQL schema-first

**Làm gì**: `backend/services/gateway/graph/schema/*.graphqls` cho phần catalog công khai: `product(slug, locale)`, `products(first, after, categoryId)` theo chuẩn Connection, `categories`, `search`. Lỗi nghiệp vụ nằm trong kiểu trả về (`userErrors`), không nhét vào `errors` (`backend-plan.md` §3.3). Sinh code server bằng `gqlgen`; sinh type TS vào `packages/api-client` bằng GraphQL Code Generator. Thêm kiểm tra breaking change của schema vào CI.
**Xong khi**: Frontend import được type `Product` từ `packages/api-client` và `tsc` sạch — đúng tiêu chí "Xong khi" của frontend bước 3.1. Xoá một field khỏi schema → CI báo breaking change.
**Vì sao**: Một file schema sinh ra cả hai phía → không thể lệch nhau. Kiểm tra breaking change quan trọng hơn ở GraphQL so với REST, vì app mobile bản cũ vẫn chạy trên máy người dùng nhiều tháng sau khi bạn đổi schema.
**Tìm hiểu sâu**: Thiết kế schema GraphQL — Connection pattern (Relay), vì sao mutation nên nhận một `input` và trả một `payload`. Đọc: tài liệu `gqlgen`; GraphQL spec phần Validation.

### Bước B3.2 — Resolver gọi `catalog`

**Làm gì**: Resolver gọi gRPC `catalog`. Mọi lời gọi có **timeout** (ví dụ 800 ms). Lỗi gRPC → `errors[].extensions.code` (`SERVICE_UNAVAILABLE`, `NOT_FOUND`...).
**Xong khi**: Gửi query `product(slug, locale: EN)` tới `/api/graphql` → nhận đúng dữ liệu tiếng Anh. Làm `catalog` chậm 2 giây (sleep giả) → gateway trả lỗi sau 800 ms, không treo.

### Bước B3.3 — DataLoader chống N+1

**Làm gì**: Mỗi quan hệ giữa các kiểu (sản phẩm → danh mục, sau này dòng giỏ → sản phẩm, đơn → sản phẩm) lấy qua **DataLoader**: gom mọi lần lấy cùng loại trong một request thành **một** lời gọi gRPC batch. `catalog` cung cấp RPC dạng batch tương ứng (`GetCategories(ids)`, `GetProducts(ids)`).
**Xong khi**: Query danh sách 20 sản phẩm, mỗi sản phẩm kèm `category { name }` → đếm (qua log/metric của `catalog`) chỉ có **2** lời gọi gRPC, không phải 21.
**Vì sao**: Đây là lỗi hiệu năng số một của GraphQL — code nhìn rất gọn nhưng một trang có thể sinh ra hàng trăm lời gọi. Không đo thì không thấy.
**Tìm hiểu sâu**: Cơ chế DataLoader — gom request trong cùng một "tick" rồi gọi batch, và cache theo từng request (không cache giữa các request).

### Bước B3.4 — Bảo vệ query

**Làm gì**: Giới hạn **độ sâu** và **độ phức tạp** của query (gqlgen có sẵn cơ chế tính complexity), giới hạn `first` tối đa 100. Ở production: **trusted documents** — gateway chỉ chạy các query đã đăng ký lúc build web/mobile, query lạ bị từ chối; tắt introspection. Ở dev thì cho chạy query tuỳ ý để phát triển.
**Xong khi**:

- Gửi một query lồng 15 tầng → bị từ chối trước khi chạm bất kỳ service nào.
- `products(first: 100000)` → bị từ chối.
- Ở chế độ production, gửi một query hợp lệ nhưng **chưa đăng ký** → bị từ chối; query introspection → bị từ chối.
  **Vì sao**: GraphQL cho client tự viết query, nên phải chặn trước những query mà một mình nó đủ làm quá tải hệ thống (`backend-plan.md` §3.4). Trusted documents là biện pháp mạnh nhất vì nó biến GraphQL công khai thành "chỉ những query mình đã viết".

### Bước B3.5 — Circuit breaker

**Làm gì**: Bọc client gọi mỗi service bằng circuit breaker (ví dụ `sony/gobreaker`).
**Xong khi**: Tắt `catalog` → sau vài lỗi, breaker mở, gateway trả lỗi **ngay lập tức** thay vì chờ timeout từng request. Bật lại `catalog` → breaker tự đóng lại sau khoảng thử.
**Vì sao**: Không có breaker, một service chết làm mọi request tới nó treo đủ timeout → goroutine và kết nối dồn lại → gateway chết theo. Đó là **lỗi dây chuyền (cascading failure)**.
**Tìm hiểu sâu**: Sách "Release It!" (Michael Nygard) — chương về Circuit Breaker và Bulkhead.

### Bước B3.6 — Rate limiting

**Làm gì**: Đây là tầng rate limit **hiểu nghiệp vụ** (`backend-plan.md` §6.2) — rate limit thô theo IP đặt ở Envoy, làm ở bước B9.3, không viết lại ở đây. Token bucket trong cache (qua `backend/libs/go-common/cache`), theo **user** khi đã đăng nhập và **theo tên operation GraphQL** (`createOrder` chặt hơn `product`) — có được nhờ trusted documents ở B3.4. Vượt giới hạn → `429` + header `Retry-After`. Giới hạn nào ở gateway cần IP thì **lấy IP thật từ `CF-Connecting-IP`, và chỉ tin header này khi request mang kèm header bí mật dùng chung** do Envoy và storefront đặt (bí mật lấy từ SOPS) — storefront chuyển tiếp IP của người dùng khi SSR gọi gateway. Không nhận diện nguồn tin cậy bằng IP container (IP đổi mỗi lần tạo lại container).
**Xong khi**:

- Một user gọi `createOrder` dồn dập → bị 429 sau ngưỡng của operation đó, trong khi vẫn xem sản phẩm (`product`) bình thường.
- 50 "người dùng" khác IP cùng truy cập qua SSR của storefront → **không ai bị 429** (chứng minh không gộp cả site thành IP của container storefront).
- Tự gửi header `CF-Connecting-IP` giả mà không có header bí mật → gateway bỏ qua header đó.
- Tạo lại container storefront (IP mới) → IP thật vẫn được nhận đúng.
- Tắt cache → rate limiter chung **fail-open** (cho qua) và ghi log cảnh báo, không chặn toàn bộ site.
  **Tìm hiểu sâu**: Token bucket vs sliding window; vì sao thao tác phải nguyên tử (Lua script hoặc lệnh atomic).

### Bước B3.7 — Gateway không bao giờ bị CDN cache

**Làm gì**: Mọi response của gateway gắn `Cache-Control: no-store`. Envoy route `/api/*` → gateway trên cùng domain site (B9.3).
**Xong khi**: `curl -I` mọi endpoint đều thấy `no-store`; gọi `/api/...` qua Cloudflare hai lần liền → header `cf-cache-status` không bao giờ là `HIT`.
**Vì sao**: Theo `frontend-plan.md` §2.1 và `backend-plan.md` §3, **CDN chỉ cache HTML** do storefront render; SSR gọi gateway trong cụm, không qua CDN. Để CDN cache cả response API sẽ tạo ra tầng cache thứ ba — đúng loại bài toán invalidation mà thiết kế 2 tầng đã tránh. Header `Cache-Control` cho HTML là việc của storefront ở frontend Giai đoạn 4.

👉 **Đến đây frontend có thể bắt đầu Giai đoạn 3 (bước 3.1–3.3) với dữ liệu thật.**

---

## Giai đoạn B4 — `user` (xác thực)

### Bước B4.1 — Đăng ký/đăng nhập bằng OTP

**Làm gì**: REST `/api/v1/auth/otp/request` và `/api/v1/auth/otp/verify` (xác thực đi bằng REST, không qua GraphQL — `backend-plan.md` §3.1). Gửi OTP (bản dev: in ra log), OTP 6 số, hết hạn 5 phút, tối đa 5 lần thử. Giới hạn ba lớp: theo số điện thoại, theo IP, và **ngân sách gửi toàn hệ thống mỗi giờ**. Có CAPTCHA (Cloudflare Turnstile) trước khi gửi. Rate limit OTP **fail-closed**: cache chết thì từ chối gửi. Lưu **HMAC có khoá bí mật** của OTP (theo số điện thoại + mã yêu cầu), không lưu OTP gốc và không dùng hash thường — mã 6 số chỉ có 10⁶ khả năng, hash thường bị dò ngược ngay. Mã OTP nằm ở Redis dạng hash `{phone_hash, code_hmac, attempts, purpose}` — **không lưu số điện thoại dạng rõ**, lúc xác minh client gửi lại số điện thoại để so `phone_hash`; ngân sách toàn hệ thống nằm ở Postgres `otp_send_budget` (upsert có điều kiện, `database-design.md` §3.2, §7.2). Kênh gửi qua interface `Sender` (**Strategy pattern** — `backend-plan.md` §10.2) có hai implementation theo thứ tự: Zalo ZNS → SMS brandname (dự phòng khi số không có Zalo hoặc ZNS lỗi).
**Xong khi**: Nhập sai 5 lần → khoá; yêu cầu OTP lần 4 trong 1 phút → bị chặn; dùng 100 số điện thoại khác nhau để xin OTP → chạm ngân sách toàn hệ thống và bị chặn; **sang giờ mới vẫn gửi được bình thường** (bản đầu dùng `UPDATE` thuần → giờ mới chưa có dòng nào → báo hết ngân sách); `redis-cli HGETALL otp:<id>` không thấy số điện thoại; tắt cache → không gửi được OTP nào; `Sender` ZNS trả lỗi "không có tài khoản Zalo" → OTP đi qua SMS.
**Làm song song ngay từ bây giờ, ngoài code**: xin duyệt template ZNS và đăng ký SMS brandname — mất vài tuần (`backend-plan.md` §13).
**Vì sao**: Endpoint gửi OTP là nơi bị lạm dụng nhiều nhất: kẻ gian dùng nó để spam SMS vào số của nạn nhân, hoặc tệ hơn là _SMS pumping_ — gửi hàng loạt tới số trả phí của chính chúng để ăn chia cước. Giới hạn theo số điện thoại không chặn được kiểu sau (mỗi số chỉ gửi một lần), nên mới cần ngân sách toàn hệ thống. Bạn là người trả tiền SMS.

### Bước B4.2 — JWT + JWKS

**Làm gì**: Ký access token bằng Ed25519, sống 15 phút. Endpoint `/.well-known/jwks.json`. Gateway tải JWKS (cache lại) và tự kiểm tra token — nhận token từ **cookie** (web) hoặc từ header **`Authorization: Bearer`** (app mobile sau này, `backend-plan.md` §3.4).
**Xong khi**: Cùng một token gửi qua cookie hay qua header `Authorization` đều được chấp nhận. Sửa một ký tự trong token → gateway từ chối. Token hết hạn → từ chối. **Tắt hẳn service `user`** → gateway vẫn chấp nhận token hợp lệ (chứng minh kiểm tra token không cần gọi mạng tới `user`).
**Token giữa các service** (`backend-plan.md` §6.1): interceptor gRPC trong `backend/libs/go-common` — gateway truyền JWT người dùng xuống, kèm token service ngắn hạn (ký bằng khoá riêng của từng service gọi); service nhận kiểm cả hai. JWT admin có `aud` riêng, gateway công khai từ chối.
**Xong khi (phần giữa service)**: Gọi thẳng `catalog.Reserve` từ một container không có token service → bị từ chối. JWT admin gửi tới gateway công khai → bị từ chối.
**Tìm hiểu sâu**: Ký đối xứng (HS256) vs bất đối xứng (EdDSA/RS256) — vì sao bất đối xứng cho phép nhiều service kiểm tra mà không service nào giả mạo được. Cách xoay vòng khoá (key rotation) bằng `kid`.

### Bước B4.3 — Refresh token xoay vòng

**Làm gì**: Refresh token ngẫu nhiên, lưu hash, mỗi lần dùng cấp token mới và vô hiệu token cũ. Dùng lại token đã vô hiệu **bất kể sau bao lâu** → thu hồi cả chuỗi (không có cửa sổ ân hạn — lý do ở `backend-plan.md` §6.1). Cookie refresh tên `__Secure-...`, có `Path=/api/v1/auth/refresh`. Phía client (việc của frontend Giai đoạn 3): **chỉ một lần refresh chạy tại một thời điểm cho cả trình duyệt** (Web Locks API + `BroadcastChannel`), chỉ trình duyệt gọi refresh; SSR gặp access token hết hạn thì render phần khung, không cố refresh.
**Xong khi**:

- Mô phỏng kẻ trộm dùng refresh token cũ, **kể cả chỉ 1 giây sau** khi chủ thật đã refresh → mọi refresh tiếp theo của **cả hai bên** đều bị từ chối. (Kiểm tra refresh bị từ chối, không phải "bị đăng xuất ngay" — access token đã cấp vẫn còn hạn tới 15 phút, đó là đánh đổi có chủ đích của access token ngắn hạn.)
- Mở 3 tab cùng lúc khi access token vừa hết hạn → Network chỉ thấy **một** request tới `/api/v1/auth/refresh`, cả 3 tab vẫn dùng tiếp bình thường, người dùng không bị đăng xuất.
- Mở trang tài khoản bằng SSR khi access token đã hết hạn nhưng refresh token còn → trang hiện khung, rồi dữ liệu cá nhân tải xong phía client; không có lỗi 500, không bị đẩy ra trang đăng nhập.
- **Dọn token hết hạn**: một họ có token cha đã hết hạn và token con còn sống → job dọn chạy không lỗi và không xoá token con; job dọn theo họ (`database-design.md` §3) trên 200.000 dòng xong trong vài giây nhờ index `expires_at`.

**Vì sao**: Cửa sổ ân hạn ("dùng lại token cũ trong 10–30 giây thì trả về token mới") vừa không làm được khi chỉ lưu hash, vừa trao token mới cho kẻ trộm. Giải bài toán nhiều tab ở phía client thì backend giữ được luật đơn giản và an toàn: token cũ dùng lại = bị trộm.
**Tìm hiểu sâu**: OWASP — JWT Security Cheat Sheet và Session Management Cheat Sheet; MDN — Web Locks API.

### Bước B4.4 — Cookie + CSRF

**Làm gì**: Token nằm trong cookie `httpOnly; Secure; SameSite=Lax`. Tên cookie có tiền tố `__Host-` (access, CSRF) / `__Secure-` (refresh). Mọi mutation GraphQL và mọi endpoint REST ghi dữ liệu, khi xác thực bằng cookie, qua **ba lớp CSRF** (`backend-plan.md` §6.1): token CSRF **có chữ ký** `HMAC(khoá, session_id + nonce)` gửi qua header, cookie CSRF `__Host-`, và kiểm `Origin`/`Sec-Fetch-Site` = same-origin. GraphQL chỉ nhận mutation qua `POST` với `Content-Type: application/json`. (Request dùng header `Authorization: Bearer` của app mobile không cần CSRF token — trình duyệt không tự gắn header đó vào request từ site khác.)
**Xong khi**:

- `document.cookie` trong console trình duyệt không thấy token.
- Gửi mutation qua `GET` (`/api/graphql?query=mutation...`) → bị từ chối.
- Gửi POST **có cookie hợp lệ nhưng thiếu hoặc sai CSRF token** → `403`. (Đừng chỉ thử POST từ site khác: `SameSite=Lax` đã tự chặn cookie trong trường hợp đó, nên test sẽ xanh kể cả khi chưa hề có CSRF — không chứng minh được gì.)
- Gửi POST từ một subdomain khác của cùng domain (cùng _site_ nên `SameSite` không chặn), **subdomain đó tự đặt sẵn một cookie CSRF và gửi header khớp với cookie đó** (cookie tossing) → vẫn `403`, vì token không có chữ ký hợp lệ cho phiên này. Đây là test phân biệt double-submit có ký với double-submit thường — bản thường sẽ cho qua.
- Token CSRF lấy từ phiên của user A gửi kèm cookie phiên của user B → `403`.

### Bước B4.5 — Hồ sơ bé, sổ địa chỉ, tuỳ chọn thông báo, quyền dữ liệu

**Làm gì**: Query/mutation GraphQL cho hồ sơ bé, địa chỉ và tuỳ chọn nhận thông báo (dữ liệu mà trang tài khoản frontend đang mock). **Sổ địa chỉ theo địa giới mới từ 1/7/2025: hai cấp tỉnh/thành → xã/phường** (`backend-plan.md` §13), danh mục `admin_divisions` nạp từ nguồn chính thức; DB bảo đảm phường thuộc đúng tỉnh (FK ghép, `database-design.md` §3.1). Lưu consent kèm thời điểm (có riêng consent cho cá nhân hoá/gợi ý — `backend-plan.md` §5.8), phát `consent.changed` và `user.deleted` qua outbox. **Xoá tài khoản làm đúng theo bảng quy tắc duy nhất ở `database-design.md` §10** — mỗi service xử lý phần của mình khi nhận `user.deleted`. Xoá dữ liệu của chính mình bằng mutation; **xuất dữ liệu** bằng REST `/api/v1/me/export` (trả về file — `backend-plan.md` §3.1).
**Xong khi**:

- Lưu địa chỉ có phường của TP.HCM nhưng tỉnh là Hà Nội → DB từ chối.
- **Xoá tài khoản**, rồi kiểm từng dòng của bảng ở `database-design.md` §10: `users` không còn trường cá nhân nào (DB chặn nếu sót — `users_deleted_scrubbed_check`); hồ sơ bé, địa chỉ, giỏ, yêu thích, voucher được phát, điểm thưởng biến mất; đơn hàng cũ **vẫn còn** nhưng `user_id` rỗng và không còn ghi chú của khách; thông tin người nhận trên đơn **còn** (nghĩa vụ lưu chứng từ) cho tới khi job ẩn danh hoá chạy lúc hết thời hạn; đánh giá hiện "Khách hàng".
- **Không nối lại được danh tính**: sau khi xoá, tìm `user_id` cũ trong mọi bảng của mọi database (script quét toàn bộ cột `user_id`) → 0 kết quả, trừ `admin_audit_log` và các bảng được bảng §10 ghi rõ là giữ.
- User A không đọc/sửa được dữ liệu của user B — kể cả khi **lấy qua một đường vòng trong graph** (ví dụ `order(id) { customer { addresses } }` với đơn của người khác). Đây là lỗi bảo mật phổ biến nhất ở API (IDOR), và GraphQL làm nó dễ xảy ra hơn vì một đối tượng có thể tới được từ nhiều hướng.

**Tìm hiểu sâu**: OWASP API Security Top 10 — mục Broken Object Level Authorization.

### Bước B4.6 — Tài khoản quản trị: vai trò, passkey, nhật ký thao tác

**Làm gì**: `user_roles` (ADMIN, CONTENT_EDITOR, SUPPORT); đăng nhập quản trị **bắt buộc passkey/WebAuthn** (`webauthn_credentials`) sau OTP; JWT quản trị có `aud` riêng, chỉ hostname quản trị (sau Cloudflare Access) nhận (`backend-plan.md` §2). Package ghi `admin_audit_log` trong `backend/libs/go-common` (`database-design.md` §1.1): mọi thao tác ghi của API quản trị tự ghi một dòng (ai, làm gì, trước/sau, `request_id`) trong **cùng transaction** với thay đổi.
**Xong khi**:

- Tài khoản có vai trò ADMIN nhưng chưa đăng ký passkey → không lấy được JWT quản trị.
- Thu hồi vai trò của một người → lịch sử cấp/thu hồi vẫn còn trong `admin_audit_log`.
- Role runtime chạy `UPDATE admin_audit_log ...` hoặc `DELETE` → `permission denied`.

**Vì sao**: Một JWT quản trị bị lộ là toàn quyền sửa giá và tồn kho. Nhật ký thao tác là thứ trả lời "ai đã đổi giá sản phẩm này lúc 2 giờ sáng" khi có khiếu nại — và phải không sửa được, kể cả bởi chính service.
**Tìm hiểu sâu**: WebAuthn/passkey — vì sao chống được lừa đảo (phishing) còn OTP thì không.

### Bước B4.7 — API quản trị cho catalog

**Làm gì**: API quản trị (hostname riêng, JWT `aud` quản trị — B4.6) để tạo/sửa sản phẩm, trục biến thể, SKU, combo, giá, lịch giá; **nhập kho theo lô** (phiếu nhập → `inventory_lots` + `inventory_movements PURCHASE_RECEIPT`); kiểm kê (`ADJUSTMENT`); huỷ hàng hết hạn (`EXPIRED_WRITE_OFF`). Đổi giá ghi `sku_price_history` + outbox `catalog.price_changed`. Mọi thao tác ghi `admin_audit_log`.
**Xong khi**:

- Tạo một sản phẩm 2 trục (dung tích × màu) → sinh đủ SKU theo tổ hợp; tạo trùng tổ hợp → bị từ chối.
- Nhập một lô sữa có hạn dùng → `on_hand` tăng đúng, job đối chiếu (B2.7) không báo lệch.
- Đổi giá SKU → có dòng `sku_price_history`, có event `catalog.price_changed`, `listing_price` cập nhật (B2.10), có dòng `admin_audit_log`.
- Gọi API quản trị bằng JWT của khách thường → bị từ chối.

**Vì sao**: Không có luồng ghi này thì `catalog` chỉ có dữ liệu seed (`backend-plan.md` §2), và mọi thay đổi giá/tồn kho phải sửa tay trong DB — đúng thứ các bước trước đã cố tránh.

---

## Giai đoạn B5 — `cart`

### Bước B5.1 — Giỏ hàng server-side

**Làm gì**: Thêm/sửa/xoá dòng giỏ; mỗi lần thêm gọi `catalog.GetPrices` kiểm giá và tồn kho.
**Xong khi**: Thêm sản phẩm đã hết hàng → `OUT_OF_STOCK`; giá client gửi khác giá thật → `PRICE_CHANGED` kèm giá mới.

### Bước B5.2 — Gộp guest cart

**Làm gì**: mutation `mergeCart` như `backend-plan.md` §5.7, nhận kèm `guestCartId`; `cart` ghi các `guestCartId` đã gộp trong cùng transaction với việc gộp.
**Xong khi**: Giỏ khách có A×2, giỏ server có A×1 và B×1 → sau merge: A×3, B×1. Gọi merge hai lần (mạng lỗi, frontend gửi lại) → **vẫn** A×3, không phải A×5.
**Vì sao**: Phần "gọi hai lần" chính là idempotency — merge phải an toàn khi bị gửi lại. "Cộng số lượng" tự nó không idempotent, nên cần một khoá (`guestCartId`) để biết lần gộp này đã làm chưa.

### Bước B5.3 — Danh sách yêu thích

**Làm gì**: Mutation thêm/bỏ yêu thích theo `product_id` (`wishlist_items`), query danh sách kèm tên/ảnh/giá hiện tại lấy qua DataLoader từ `catalog` (không lưu bản sao). Nghe `user.deleted` → xoá giỏ, yêu thích, lịch sử gộp giỏ (`database-design.md` §10).
**Xong khi**: Thêm cùng sản phẩm hai lần → vẫn một dòng. Danh sách 20 món yêu thích → đúng **1** lời gọi batch sang `catalog` (B3.3). Xoá tài khoản → không còn dòng nào của user đó trong database `cart`.

---

## Giai đoạn B6 — `order` + event (phần khó nhất)

### Bước B6.1 — NATS JetStream cơ bản

**Làm gì**: Tạo stream `ORDERS`, consumer bền (durable). Viết publisher và consumer mẫu trong `backend/libs/go-common`.
**Xong khi**: Tắt consumer, publish 100 event, bật lại consumer → nhận đủ 100.
**Tìm hiểu sâu**: Push vs pull consumer, ack/nak, `MaxDeliver`. Đọc: tài liệu NATS JetStream.

### Bước B6.2 — Transactional outbox

**Làm gì**: Bảng `outbox`; ghi đơn và event trong cùng transaction. **Một** relay (bầu leader bằng Postgres advisory lock **giữ trên một kết nối riêng, ngoài pool** — chạy nhiều bản `order` thì chỉ một bản làm relay) đọc outbox theo `WHERE sent_at IS NULL ORDER BY id` (không theo mốc id đã gửi) → publish với header `Nats-Msg-Id = event_id` → đánh dấu đã gửi. Job dọn dòng đã gửi quá vài ngày. Outbox + relay viết thành package dùng chung trong `backend/libs/go-common` — mọi service có phát event đều dùng nó (`backend-plan.md` §2). Thêm **điểm tiêm lỗi** chỉ bật ở môi trường test (ví dụ biến môi trường `FAULT_EXIT_AFTER_COMMIT=1` làm process thoát ngay sau commit, trước khi publish).
**Xong khi**:

- Bật `FAULT_EXIT_AFTER_COMMIT` → đặt đơn → process thoát → tắt cờ, khởi động lại → event vẫn được publish. (Không có điểm tiêm lỗi thì không thể "kill đúng khoảnh khắc" bằng tay được.)
- Chạy 2 bản `order` → chỉ một bản đang giữ vai relay; tắt bản đó → bản còn lại nhận vai trong vài giây.
- Mở transaction A ghi outbox nhưng **chưa commit**, transaction B (id lớn hơn) ghi và commit, rồi mới commit A → relay vẫn gửi **cả hai** (bắt được lỗi đọc theo mốc id).
- Rút kết nối giữ advisory lock ra khỏi pool rồi trả lại (mô phỏng lỗi thiết kế) → thấy hai relay cùng chạy; sửa lại dùng kết nối riêng → chỉ một.
  **Vì sao**: Không có outbox, bug này chỉ xảy ra khi process chết đúng khoảnh khắc đó — hiếm, nên không ai phát hiện, cho tới khi có đơn "ma" không ai xử lý. Và outbox chỉ bảo đảm gửi **ít nhất một lần** — bản trùng do bước B6.3 chặn.
  **Tìm hiểu sâu**: Advisory lock của Postgres; vì sao hai relay song song (`FOR UPDATE SKIP LOCKED`) nhanh hơn nhưng làm mất thứ tự event của cùng một đơn.

### Bước B6.3 — Consumer chống trùng

**Làm gì**: Mỗi consumer lưu `event_id` đã xử lý (bảng `processed_events`) trong cùng transaction với tác dụng của event.
Consumer xử lý theo state machine: event không hợp lệ với trạng thái hiện tại thì để lại xử lý sau (nak có trễ), không làm hỏng trạng thái — không giả định event tới đúng thứ tự (`backend-plan.md` §5.4).
Event xử lý lỗi quá `max_deliver` (10) lần → ghi vào `failed_events` của chính service rồi ack (JetStream không có dead-letter queue sẵn — `database-design.md` §8); có cảnh báo khi `failed_events` có dòng chưa xử lý.
**Xong khi**: Publish cùng một event 3 lần → tác dụng chỉ xảy ra 1 lần. Publish `order.cancelled` **trước** `order.created` của cùng một đơn → trạng thái cuối cùng vẫn đúng (đơn huỷ), không lỗi, không mất event. Cho handler luôn lỗi với một event → sau 10 lần event nằm trong `failed_events`, các event sau vẫn được xử lý bình thường, cảnh báo bật.

### Bước B6.4 — Idempotency-Key cho tạo đơn

**Làm gì**: mutation `createOrder` bắt buộc header HTTP `Idempotency-Key`; ghi khoá `(user_id, key)` với trạng thái `IN_PROGRESS` (ràng buộc UNIQUE), **`order_id` sinh ra và lưu vào khoá ngay lúc này**, kèm hạn `locked_until` (~30 giây); xử lý xong lưu response 24h. Quá hạn thì request sau tiếp quản và làm tiếp với **đúng `order_id` cũ** — quy ước đầy đủ ở `backend-plan.md` §5.3.
**Xong khi**:

- Gửi lại cùng request + cùng key 5 lần **tuần tự** → đúng 1 đơn, cả 5 lần nhận cùng response.
- Gửi 5 lần **song song** → đúng 1 đơn; request đầu nhận đơn, các request đụng lúc đang xử lý nhận `userErrors: [{ code: IDEMPOTENCY_IN_PROGRESS }]`; thử lại sau đó thì nhận đúng response của đơn đã tạo.
- Cùng key nhưng nội dung khác → `IDEMPOTENCY_KEY_REUSED`.
- **Process chết giữa chừng** (điểm tiêm lỗi sau `Reserve`, trước khi ghi đơn) → thử lại ngay nhận `IDEMPOTENCY_IN_PROGRESS`; thử lại sau khi quá `locked_until` → tạo được đơn, và cuối cùng có **đúng 1 đơn và đúng 1 phiếu giữ kho** (cùng `order_id`), không phải 2.
- User B dùng đúng key của user A → không đụng nhau.
- **Fencing**: request A giành khoá rồi "treo" quá `locked_until` (điểm tiêm lỗi làm chậm), request B tiếp quản và hoàn tất; sau đó A tỉnh lại và cố ghi kết quả → bị từ chối nhờ `lock_version` (`backend-plan.md` §5.3), response đã lưu vẫn là của B.
  **Vì sao**: Trường hợp song song khó hơn tuần tự nhiều — hai request cùng lúc đều thấy "chưa có key". Cần ràng buộc UNIQUE ở DB, không chỉ kiểm tra bằng code.

### Bước B6.5 — Saga checkout

**Cần trước**: B7.1 chưa làm, nên bước này dùng **`payment` giả** — một implementation của cùng interface gRPC `CreatePayment` (COD + một "cổng online giả" có endpoint để tự bắn callback thành công/thất bại). B7 thay nó bằng `payment` thật mà không sửa `order`.
**Làm gì**: Luồng ở `backend-plan.md` §5.1: giành khoá idempotency + `order_id` → kiểm giá → `catalog.Reserve` (hạn 20 phút; combo tách thành SKU thành phần) → **một transaction** ghi đơn `PENDING_PAYMENT` + dòng hàng (tiền theo công thức `database-design.md` §5.1, kiểm `Σ dòng = tổng đơn` trước khi ghi) + outbox → tổng 0 đồng thì `ZERO_TOTAL` xác nhận thẳng, còn lại gọi đồng bộ `payment.CreatePayment` (hạn thanh toán 10 phút) → nghe `payment.*` → `catalog.Commit` rồi `CONFIRMED`, hoặc `CANCELLED` (`catalog.Release`). `Commit` trả `RESERVATION_EXPIRED` → gọi `Reserve` lại (phiếu được "hồi sinh" — B2.7), giữ được thì `Commit`, hết hàng thì chuyển sang hoàn tiền. Voucher, flash sale, điểm thưởng thêm vào transaction này ở B6.6–B6.8. Job của `order` huỷ đơn quá hạn thanh toán — **`order` là bên nhả kho trong luồng bình thường**, sweeper của `catalog` chỉ là lưới an toàn ở mốc 60 phút. Vòng đời đơn là **state machine** với các chuyển trạng thái hợp lệ được định nghĩa rõ (phần giao hàng/trả hàng thêm ở B7.4).
**Xong khi**: Test cả 6 kịch bản:

1. Thanh toán thành công.
2. Thanh toán thất bại → kho được nhả.
3. Hết hạn thanh toán → đơn huỷ, kho được nhả **bởi `order`** (không phải chờ sweeper).
4. **Process `order` chết ngay sau `Reserve`, trước khi ghi đơn** (dùng điểm tiêm lỗi như B6.2) → không có đơn nào, và sweeper của `catalog` tự nhả phiếu giữ kho (ngưỡng rút ngắn cho test).
5. **Event `payment.succeeded` tới sau khi đơn đã bị huỷ vì hết hạn** → phải xử lý có chủ đích (hoàn tiền tự động), không được im lặng bỏ qua.
6. **Callback thành công tới khi phiếu giữ kho đã bị nhả nhưng đơn chưa bị huỷ** (cho sweeper chạy trước với ngưỡng rút ngắn) → `Commit` trả `RESERVATION_EXPIRED`; còn hàng → giữ lại **thật** (`inventory.reserved` tăng, phiếu về HELD) rồi `CONFIRMED`; hết hàng → hoàn tiền. **Trong mọi trường hợp: không có đơn nào đã trả tiền mà không có hàng** (kiểm bằng bất biến tồn kho). Chạy kịch bản này với phiên bản `Reserve` dùng `ON CONFLICT DO NOTHING` để thấy nó fail.
7. **Đơn 0 đồng** (giá trị giảm bằng tổng tiền hàng) → `ZERO_TOTAL`, `CONFIRMED` ngay, không có giao dịch thanh toán; ghi `COD` cho đơn 0 đồng → DB từ chối.

**Vì sao kịch bản 6 quan trọng nhất**: đây là cách bán quá tồn kho khi ba đồng hồ (hạn cổng, hạn phiếu, sweeper) không được xếp đúng thứ tự (`backend-plan.md` §5.1) — và nó chỉ xảy ra khi callback về trễ, tức là không bao giờ gặp khi test tay.
**Tìm hiểu sâu**: Saga pattern (orchestration vs choreography). Đọc: microservices.io mục Saga (Chris Richardson), sách "Microservices Patterns".

### Bước B6.6 — Voucher và quà tặng kèm

**Làm gì**: Áp voucher (`FIXED`, `PERCENT`, `FREE_SHIPPING`) theo `database-design.md` §5.3: lượt dùng mỗi người bằng **upsert có điều kiện** trên `voucher_user_usage`; tổng lượt bằng `UPDATE vouchers SET used_count = used_count + 1 WHERE used_count < usage_limit`; **phân bổ khoản giảm xuống từng dòng hàng** (theo tỉ lệ giá trị dòng, bỏ qua dòng `promotion_restricted`; phần lẻ dồn vào dòng lớn nhất). Quà tặng kèm theo `gift_rules`: thêm dòng `is_gift` giá 0; giỏ có sản phẩm hạn chế khuyến mãi thì không áp quà. Đơn huỷ → trả lượt (`REVERSED`, `used - 1`).
**Xong khi**:

- Hai lần checkout **song song** của cùng một người với voucher `per_user_limit = 1` → đúng một lần được giảm.
- Voucher tiền cố định trên giỏ **chỉ có** sữa công thức → không giảm được đồng nào (`VOUCHER_NOT_APPLICABLE`); ghi thẳng một dòng sữa có `line_voucher_discount > 0` → DB từ chối.
- Giỏ có sữa + đồ chơi → voucher chỉ phân bổ vào dòng đồ chơi; tổng các dòng khớp `voucher_discount` của đơn.
- Tạo voucher mã chữ thường hoặc giảm 150% → DB từ chối. Huỷ đơn 2 lần → lượt dùng chỉ trả 1 lần, không âm.

**Vì sao**: Kiểm giới hạn bằng "đếm rồi so" ở code thì hai request cùng lúc cùng thấy "chưa dùng". Và luật hạn chế khuyến mãi sữa công thức (`backend-plan.md` §13) chỉ kiểm được ở từng dòng — kiểm ở tổng đơn thì một voucher trên giỏ toàn sữa vẫn lọt.

### Bước B6.7 — Flash sale

**Làm gì**: Theo `database-design.md` §5.3 và §7.2: giá sale nằm ở `catalog.sku_price_schedules` (B2.1); **suất nằm ở Postgres** `flash_sale_items.sold ≤ quota`, giành bằng `UPDATE` có điều kiện trong transaction đặt hàng — hết suất thì dòng đó tính giá thường; giới hạn mỗi người bằng `flash_sale_purchases`. Cổng lọc Redis (script Lua, key `order:flash:*`) chỉ để bớt tải: key mất thì script trả `SEED`, app nạp lại từ `quota - sold`. Đơn huỷ → trả suất.
**Xong khi**:

- Suất 100, `on_hand` 2.000, **flush Redis giữa đợt sale** → vẫn bán đúng 100 cái ở giá sale, cái thứ 101 trở đi tính giá thường; không ai bị báo "hết suất" oan trong lúc còn suất.
- Một tài khoản bắn 10 request song song mua 1 cái với giới hạn 2 → đúng 2 thành công.
- Sản phẩm `promotion_restricted` đưa vào flash sale → bị từ chối ở API quản trị; ghi thẳng dòng đơn có `flash_sale_id` cho sản phẩm đó → DB từ chối.

**Vì sao**: Bản thiết kế đầu giữ suất chỉ trong Redis — mất key là hoặc bán vượt suất ở giá lỗ, hoặc báo hết suất cho mọi người đúng giờ vàng. Nguồn sự thật cho tiền và suất phải là thứ không được phép mất.

### Bước B6.8 — Điểm thưởng

**Làm gì**: Theo `database-design.md` §5.4: tích điểm khi đơn `DELIVERED` (một lô có hạn dùng); tiêu điểm lúc đặt đơn (trừ lô hết hạn sớm nhất trước, phân bổ `line_points_discount` xuống dòng như voucher — không vào dòng hạn chế khuyến mãi); đơn huỷ → hoàn về đúng các lô; trả hàng → thu hồi điểm đã tích, **khách đã tiêu thì hạ về 0 và ghi `ADJUST`**; job hằng ngày cho lô quá hạn về 0.
**Xong khi**:

- Tích 100 → tiêu 100 → trả hàng đơn đã tích → số dư 0 (không âm), có một dòng `ADJUST` ghi phần thiếu, consumer không lỗi.
- Tích điểm cho cùng một đơn 3 lần (event trùng) → chỉ một lô.
- Job đối chiếu: `balance = SUM(points_remaining)` đúng cho mọi tài khoản.

**Vì sao**: Điểm thưởng là thứ giống tiền: số dư đọc nhanh, sổ cái chứng minh số dư đúng. Không có chính sách cho trường hợp "đã tiêu rồi mới trả hàng" thì consumer lỗi mãi và event nằm ở `failed_events`.

---

## Giai đoạn B7 — `payment`

### Bước B7.1 — Interface cổng thanh toán + COD

**Làm gì**: gRPC `CreatePayment(order_id, method)` — `order` gọi đồng bộ lúc checkout (`backend-plan.md` §5.1). Interface `Provider` chung (**Strategy pattern** — `backend-plan.md` §10.2); implement COD trước. `CreatePayment` idempotent theo `order_id` (gọi lại không tạo giao dịch thứ hai).
COD tạo giao dịch ở trạng thái `PENDING_COD` (chưa có tiền), không phát `payment.succeeded`. Đơn `ZERO_TOTAL` không gọi tới `payment`. Thay `payment` giả của B6.5 bằng service này.
**Xong khi**: Đặt đơn COD đi hết saga tới `CONFIRMED`, giao dịch ở `PENDING_COD`. Gọi `CreatePayment` hai lần cùng `order_id` → một giao dịch. Chạy lại toàn bộ 7 kịch bản của B6.5 với `payment` thật → vẫn xanh.

### Bước B7.2 — Một cổng online (sandbox)

**Làm gì**: Tích hợp sandbox của cổng đã chọn (`backend-plan.md` §13): `CreatePayment` trả URL thanh toán cho frontend redirect; hạn thanh toán ở cổng = 10 phút; xử lý **IPN callback** tại endpoint REST `/api/v1/webhooks/{provider}` — kiểm tra chữ ký, **kiểm số tiền và mã đơn** (`vnp_Amount` = tổng đơn × 100), idempotent, cập nhật giao dịch + ghi outbox trong một transaction **rồi mới** trả lời cổng đúng định dạng của họ; hỏi lại cổng (`querydr`) khi trạng thái đáng ngờ; frontend quay về từ cổng thì hỏi trạng thái đơn (polling), không tin tham số trên URL quay về.
**Xong khi**: Gửi callback giả mạo (sai chữ ký) → bị từ chối. Gửi callback thật 3 lần → đơn chỉ được xác nhận 1 lần. Sửa tay tham số "thành công" trên URL quay về → đơn **không** được xác nhận. Callback **chữ ký đúng nhưng số tiền nhỏ hơn tổng đơn** (mô phỏng bằng khoá sandbox) → bị từ chối, đơn không được xác nhận. Bắn **50 callback liên tiếp từ một IP** qua Envoy → không cái nào bị rate limit chặn (đường dẫn webhook được miễn — `backend-plan.md` §6.2).

- **Callback giả tới trước callback thật** cùng mã giao dịch → callback thật vẫn được xử lý (chống trùng chỉ tính callback có chữ ký hợp lệ — `database-design.md` §6.1).
- **Tiền về cho lần thử cũ**: lần thử 1 hết hạn, khách mở lần thử 2 và trả tiền, rồi callback thành công của lần thử 1 tới trễ → lần thử 1 thành `SUCCEEDED_ORPHAN` và được hoàn tự động; đơn chỉ có đúng một giao dịch được tính là tiền của đơn.

### Bước B7.3 — Đối soát

**Làm gì**: Job hằng ngày so giao dịch nội bộ với dữ liệu của cổng (`reconciliation_mismatches`); lệch thì ghi cảnh báo. Hoàn tiền là bản ghi `refunds` cộng dồn vào `payments.refunded_total` trong cùng transaction (`database-design.md` §6.1).
**Xong khi**: Xoá tay một callback đã nhận khỏi DB (mô phỏng mất callback) → job đối soát phát hiện ra. Tạo hai yêu cầu hoàn tiền song song mà tổng vượt số đã trả → yêu cầu thứ hai bị DB từ chối.

### Bước B7.4 — Vòng đời đơn đầy đủ: giao hàng, bom hàng, trả hàng, hoàn tiền

**Làm gì**: Theo `backend-plan.md` §5.9. Webhook trạng thái của nhà vận chuyển (bản dev: nhà vận chuyển giả) tại `/api/v1/webhooks/{carrier}` — chữ ký + idempotent như IPN — đẩy đơn qua `SHIPPED` → `DELIVERED` / `DELIVERY_FAILED` → `RETURNED`. Webhook tới sai thứ tự không được đè trạng thái mới (`shipments.last_event_at`). `catalog.Restock(order_id)` idempotent, nhập lại **đúng lô đã xuất** (đọc `lot_allocations`). Thu hồi điểm đã tích (B6.8). `payment`: `PENDING_COD` → `COD_COLLECTED` (từ file/API đối soát tiền thu hộ) hoặc `COD_FAILED`; hoàn tiền online qua `refunds`. Job đối soát COD. Job xoá payload webhook vận chuyển sau 90 ngày (`shipment_events.raw` chứa thông tin người nhận — `database-design.md` §10).
**Xong khi**:

- Đơn COD bị bom hàng: `DELIVERY_FAILED` → `RETURNED` → `on_hand` của đúng lô đã xuất tăng lại đúng số lượng; gửi lại webhook `RETURNED` 3 lần → kho chỉ cộng 1 lần. Trả hàng sau 3 tháng (phiếu giữ kho đã bị dọn) → vẫn nhập lại đúng lô.
- Webhook `DELIVERED` lúc 10:00 tới trước, `IN_TRANSIT` lúc 09:00 tới sau → trạng thái vẫn là `DELIVERED`.
- Đơn COD đã `DELIVERED` nhưng quá N ngày chưa có trong file đối soát → job cảnh báo.
- Đơn online đã trả tiền rồi bị huỷ → có bản ghi `refunds` `SUCCEEDED` (sandbox), `refunded_total = amount`, đơn `CANCELLED`.
- Chuyển trạng thái không hợp lệ (ví dụ `DELIVERED` → `PENDING_PAYMENT`) → bị từ chối.

**Vì sao**: Ở Việt Nam, bom hàng và giao thất bại là việc hằng ngày. Thiếu bước này thì hàng trả về không bao giờ quay lại kho (kho "ảo" hụt dần) và tiền COD không ai đối soát — đây là chỗ tiền thật bị thất thoát âm thầm.

### Bước B7.5 — Đánh giá sản phẩm

**Làm gì**: Bảng `catalog.reviews` (`database-design.md` §2.2). Chỉ viết được đánh giá cho sản phẩm trong đơn đã `DELIVERED` của chính mình (gRPC sang `order` xác minh); mỗi đơn một đánh giá cho mỗi sản phẩm. Hàng đợi duyệt cho vai trò quản trị (B4.6) — duyệt/từ chối ghi `admin_audit_log`. Job `product_stats` (B2.10) cộng `rating_sum`/`rating_count` từ đánh giá đã duyệt. Nghe `user.deleted` → `user_id` rỗng, tên hiển thị "Khách hàng".
**Xong khi**: Đánh giá sản phẩm chưa mua → bị từ chối. Đánh giá hai lần cho cùng đơn → bị từ chối. 3.000 đánh giá trung bình 4,33 → hiển thị 4,3 (không lệch như khi lưu sẵn số trung bình). Huỷ duyệt một đánh giá → điểm trung bình tính lại đúng.
**Vì sao**: Đánh giá chỉ đáng tin khi từ người đã mua thật — đó là thứ `order_id` + `UNIQUE (order_id, product_id)` bảo đảm.

---

## Giai đoạn B8 — `content`, `notification`, `tracking` (thu thập hành vi cho AI)

### Bước B8.1 — `content`

**Làm gì**: Bài cẩm nang + bản dịch, cùng khuôn đa ngôn ngữ như catalog.
**Xong khi**: Frontend trang bài viết đọc nội dung từ API thay cho mock.

### Bước B8.2 — `notification`

**Làm gì**: Nghe `order.*`, `payment.*` → gửi email/Zalo ZNS qua interface chung (bản dev: in ra log), tôn trọng tuỳ chọn nhận thông báo của người dùng (`user.notification_preferences`, đọc qua gRPC — tin khuyến mãi chỉ gửi khi bật `PROMO` và có consent `MARKETING`). Event chỉ mang id (`backend-plan.md` §2) — số điện thoại/email lấy bằng gRPC từ `user` lúc gửi, không đọc từ payload event. Retry có backoff, sau N lần đưa vào **dead-letter** để xem xét tay.
**Xong khi**: Cho nhà cung cấp (giả) lỗi liên tục → message vào dead-letter, không retry vô hạn, **và luồng đặt hàng không bị ảnh hưởng gì**.
**Vì sao**: Đây là minh hoạ rõ nhất cho lợi ích của event: gửi thông báo hỏng không làm hỏng việc bán hàng.

### Bước B8.3 — Kafka chạy local + helper trong `go-common`

**Làm gì**: Thêm Kafka (image chính thức, chế độ KRaft, một broker kiêm controller, heap giới hạn ~512 MB) vào compose dev — **chỉ từ bước này**, trước đó không chạy để tiết kiệm RAM. Helper producer/consumer trong `backend/libs/go-common` dùng `franz-go`: idempotent producer, `acks=all`, nén `zstd`; consumer theo group, commit offset thủ công.
**Xong khi**:

- Produce 1.000 message với khoá `anonymous_id` ngẫu nhiên, consume đủ 1.000.
- Tắt consumer, produce thêm 1.000, bật lại → consumer đọc tiếp từ **offset đã commit**, không đọc lại từ đầu, không bỏ sót.
- Mọi message cùng một `anonymous_id` nằm trên **cùng một partition và đúng thứ tự gửi**.

**Vì sao**: Ba kiểm tra này là ba khái niệm cốt lõi của Kafka — consumer group, offset, partition key. Hiểu sai một trong ba là nguồn của mọi lỗi mất event hoặc sai thứ tự sau này.
**Tìm hiểu sâu**: Kafka là một log phân tán chỉ ghi thêm; consumer group và cách chia partition giữa các consumer (rebalance); vì sao thứ tự chỉ được bảo đảm **trong một partition**. KRaft thay ZooKeeper như thế nào. Đọc: tài liệu Apache Kafka (phần Design); sách "Kafka: The Definitive Guide".

### Bước B8.4 — Contract event với bên AI

**Làm gì**: Chốt với bên AI các mục ở `backend-plan.md` §13 (event nào, thuộc tính nào, định dạng, cách giao). Viết schema ở `backend/libs/events/analytics/v1/` với phần bọc chung (`event_id`, `event_type`, `schema_version`, `occurred_at`, `received_at`, `anonymous_id`, `user_id` đã ẩn danh, `session_id`, `locale`, `platform`, `app_version`) và `properties` theo loại. Gửi bên AI **file event mẫu** cho từng loại.
**Xong khi**: Bên AI xác nhận đọc được file mẫu. Xoá một trường khỏi schema → `buf breaking` báo lỗi ở CI.
**Vì sao**: Bên AI là hệ thống của người khác — đổi contract không báo trước thì pipeline của họ hỏng âm thầm, và mình không thấy lỗi ở phía mình.

### Bước B8.5 — `backend/services/tracking`: nhận event

**Làm gì**: REST `POST /api/v1/events` (Envoy route thẳng tới `tracking`, không qua `gateway`): validate theo schema, lô tối đa 50 event / 64 KB, gắn `received_at`, loại event sai và đếm lại, rate limit theo `anonymous_id`, loại bot hiển nhiên, **bỏ lô không có cờ consent cá nhân hoá**, trả `202` ngay. Produce vào `user-behavior.v1` với khoá `anonymous_id`. Kafka lỗi → bộ đệm có giới hạn, đầy thì bỏ và tăng metric `events_dropped`. **Van xả khi quá tải**: bộ đệm vượt ngưỡng → lấy mẫu `product_impression` (ghi tỉ lệ lấy mẫu vào event) trước khi bỏ bất kỳ loại event nào khác.
**Xong khi**:

- Chịu được **10.000 event/giây** liên tục (mức flash sale ước lượng ở `backend-plan.md` §5.8) — đo cả **CPU** `tracking` dùng ở mức này, vì CPU mới là tài nguyên khan hiếm của máy.
- Vượt mức đó (ví dụ 15.000/giây) → metric cho thấy `product_impression` bị lấy mẫu, `add_to_cart`/`search` không mất event nào.
- **Tắt Kafka** trong lúc đang bắn event **và** đang chạy `createOrder` song song → endpoint vẫn trả `202` nhanh, `events_dropped` tăng, **đặt hàng không chậm đi và không lỗi**.
- Lô có 1 event sai trong 50 → 49 event hợp lệ vẫn vào Kafka, metric event bị loại tăng 1. Lô 200 event → bị từ chối cả lô.

**Vì sao**: Kiểm tra thứ hai là quan trọng nhất: chứng minh bằng số rằng việc phụ (thu thập) không bao giờ làm hỏng việc chính (bán hàng).

### Bước B8.6 — Event mua hàng từ server

**Làm gì**: `tracking` nghe NATS (`order.confirmed`, `order.cancelled`) và produce vào `commerce-events.v1`. `event_id` của event Kafka **lấy lại đúng `event_id` gốc** của event NATS — không sinh mới.
**Xong khi**: Đặt 1 đơn → đúng 1 `order_confirmed` trong Kafka với đủ sản phẩm, số lượng, giá. Cho NATS gửi lại cùng event 3 lần → Kafka có thể có bản trùng, nhưng **cùng một `event_id`**, nên bên AI lọc trùng được.
**Vì sao**: Lấy lại `event_id` gốc là thứ làm cho "ít nhất một lần" an toàn xuyên qua hai hệ thống. Sinh `event_id` mới mỗi lần nhận thì một đơn có thể thành ba lượt mua trong mắt mô hình gợi ý.

### Bước B8.7 — Dữ liệu cá nhân

**Làm gì**: Theo `backend-plan.md` §5.8: kiểm consent cá nhân hoá trước khi cho event ra ngoài; ẩn danh hoá `user_id` bằng HMAC (khoá trong secret, không trong code); không có trường định danh nào trong schema; tháng tuổi của bé chỉ gửi dạng khoảng thô và chỉ khi đã đồng ý; `user.deleted` / `consent.changed` từ NATS → `user-privacy.v1`. Trạng thái consent hiện tại lưu ở topic **compacted** `user-consent.v1` (nguồn: `consent.changed` của `user` + cờ consent trong lô của khách vãng lai); forwarder nạp topic này vào bảng trong RAM lúc khởi động và **tra bảng trước mỗi lần gửi**. `identify` (từ `user.logged_in`) cũng chỉ gửi khi có consent.
**Xong khi**:

- User chưa đồng ý cá nhân hoá → **không event nào của họ tới được bên AI** (kiểm ở đầu ra của forwarder, không chỉ ở đầu vào).
- **Rút consent trong lúc event cũ còn nằm chờ** (tắt bên AI giả để lag > 0, user rút consent, rồi bật lại bên AI) → các event đang chờ của user đó **không** được giao.
- Khởi động lại forwarder → bảng consent được dựng lại đúng từ `user-consent.v1` trước khi gửi event đầu tiên.
- Quét toàn bộ message trong các topic tìm mẫu số điện thoại/email → **0 kết quả**.
- Cùng một user luôn ra cùng một mã ẩn danh; mã đó khác `user_id` thật và không tính ngược được nếu không có khoá.
- Xoá tài khoản → event `user_deleted` được giao tới bên AI.

**Tìm hiểu sâu**: Ẩn danh hoá (pseudonymization) khác ẩn danh hoàn toàn (anonymization) thế nào về mặt pháp lý; vì sao HMAC có khoá chứ không phải hash thường (hash thường của số ID tuần tự bị dò ngược dễ dàng).

### Bước B8.8 — Forwarder giao cho bên AI

**Làm gì**: Consumer group trong `tracking` đọc các topic và giao cho bên AI qua interface `Sink` (**Strategy pattern** — `backend-plan.md` §10.2; implementation theo cách giao đã chốt ở B8.4 — API HTTPS của họ, Kafka của họ, hoặc file lên object storage). Luôn là **kết nối đi ra**. Commit offset **chỉ sau khi bên AI xác nhận**. Retry có backoff; lỗi vĩnh viễn → `user-behavior.dlq`. Metric **consumer lag** và cảnh báo khi lag vượt ngưỡng. **Ở production, `Sink` là bản giả (chỉ đếm, không gửi ra ngoài) cho tới khi ký hợp đồng xử lý dữ liệu với bên AI** (`backend-plan.md` §13) — chọn `Sink` bằng cấu hình, mặc định là bản giả.
**Xong khi** (dùng một bên AI giả lập):

- Tắt bên AI 30 phút trong lúc vẫn có event → lag tăng dần; bật lại → lag về 0, **đếm theo `event_id` thấy đủ, không mất event nào**.
- Kill forwarder giữa chừng một lô → chạy lại thì lô đó được gửi lại (có thể trùng, cùng `event_id`), không mất.
- Một message sai định dạng bị bên AI từ chối → vào dead-letter, các message sau vẫn được giao bình thường.

**Vì sao**: "Giao thành công cho bên AI" là ranh giới trách nhiệm của hệ thống này (`backend-plan.md` §5.8). Commit offset trước khi được xác nhận là cách mất dữ liệu phổ biến nhất khi làm consumer Kafka.

---

## Giai đoạn B9 — Chạy production bằng Docker Compose trên một máy

Trước mắt **không dùng Kubernetes**: toàn bộ hệ thống chạy thành các container trên **một máy**, quản lý bằng Docker Compose (`backend-plan.md` §9.1). Kubernetes để ở giai đoạn B12, bàn sau. Mọi thứ làm ở đây (image, health check, graceful shutdown, biến môi trường, backup) đều dùng lại nguyên vẹn khi chuyển sang k8s — chỉ phần _điều phối_ container là thay đổi.

⚠️ **Xong B9 là có môi trường production, chưa phải launch.** Chỉ mở cho khách thật sau B11 và khi các việc pháp lý ở `backend-plan.md` §13 đã xong (`backend-plan.md` §11).

### Bước B9.0 — Giám sát tối thiểu (làm trước mọi bước khác của B9)

**Làm gì**: Trước khi bất kỳ ai ngoài mình dùng hệ thống: VictoriaMetrics + vmalert + Grafana chạy trong compose; metric RED cơ bản cho mỗi service (bộ đếm request/lỗi/độ trễ — chưa cần tracing); cảnh báo cho **ổ đĩa > 80%**, **WAL archive trễ / base backup quá 26 giờ**, **chứng chỉ/tunnel lỗi**, **container restart liên tục**; kiểm tra uptime **từ bên ngoài** (một dịch vụ ping miễn phí gọi trang chủ và `/api/graphql` qua Internet) gửi về Telegram/Zalo/email.
**Xong khi**: Tạo một file lớn làm ổ đầy quá 80% → nhận cảnh báo. Chặn đường mạng tới object storage → nhận cảnh báo backup trễ. Tắt `cloudflared` → dịch vụ uptime bên ngoài báo site chết trong vài phút.
**Vì sao**: Ba sự cố làm mất dữ liệu hay mất bán hàng hay gặp nhất trên một máy — đầy ổ, backup âm thầm ngừng, site chết lúc nửa đêm — đều **không có triệu chứng** cho tới khi quá muộn. Tracing và SLO đầy đủ để B10; ba cảnh báo này thì không được đợi.

### Bước B9.1 — Compose chạy toàn bộ hệ thống

**Làm gì**: File compose cho production (ví dụ `infra/compose/docker-compose.prod.yml`, tách với file chỉ-hạ-tầng dùng khi dev ở B0.2). Mỗi service Go dùng image do Bazel build (B1.5), có:

- `mem_limit` + `cpus` + biến `GOMEMLIMIT` (~90% `mem_limit`).
- `restart: unless-stopped`, `stop_grace_period: 30s` (mặc định Docker chỉ chờ 10 giây rồi giết hẳn — ngắn hơn thời gian graceful shutdown ở B1.3).
- `healthcheck`: image distroless **không có `curl` hay shell** → binary của service tự có lệnh con `healthcheck` gọi `/readyz` của chính nó; compose chạy `["/server", "healthcheck"]`.
- `depends_on` với `condition: service_healthy` — service chỉ khởi động khi Postgres/NATS đã sẵn sàng.
- Mạng Docker **chia theo tầng** như `backend-plan.md` §9.1: `edge` (cloudflared, Envoy), `front` (Envoy, storefront, gateway, tracking), `svc` (storefront, gateway, tracking, các service, NATS, cache, Kafka), `data` (các service Go có DB, Postgres), `obs`. Mạng nội bộ đặt `internal: true` (không ra Internet).
- Volume riêng cho Postgres, Kafka, log — không để chung một volume không giới hạn.

**Xong khi**: `docker compose up -d` → `docker compose ps` thấy mọi container `healthy`. `docker stop` gateway trong lúc có request chậm đang chạy → request vẫn trả đủ kết quả. Kiểm tra `docker inspect` → Postgres không nằm trên mạng `edge`. **Từ trong container storefront**, thử kết nối tới cổng Postgres và cổng gRPC của `payment` → **không kết nối được** (storefront không ở mạng `data`; gọi `payment` thì bị interceptor từ chối vì không có token service).
**Vì sao**: Đây là "hợp đồng" giữa ứng dụng và nền tảng chạy nó: tín hiệu dừng, health check, giới hạn tài nguyên. Làm đúng ở Compose thì lúc chuyển sang k8s chỉ là dịch sang YAML khác.
**Tìm hiểu sâu**: Docker networking (bridge network, DNS nội bộ theo tên service); cgroup — cơ chế Linux đứng sau `mem_limit`/`cpus`.

### Bước B9.2 — Postgres: một container, backup ra ngoài máy

**Làm gì**: Một container Postgres. Script khởi tạo tạo **mỗi service một database + một role** chỉ có quyền trên database đó (`backend-plan.md` §4.1). Backup **liên tục** (WAL archive) + base backup hằng ngày bằng công cụ như pgBackRest hoặc WAL-G, đẩy lên object storage **ngoài máy và ngoài nhà** (B2/R2). Cứng hoá theo `backend-plan.md` §4.1: `REVOKE CONNECT ... FROM PUBLIC`, `CONNECTION LIMIT` theo role, `statement_timeout` + `idle_in_transaction_session_timeout` theo role, autovacuum riêng cho bảng ghi/xoá liên tục. Container Postgres `mem_limit` ~4 GB (`shared_buffers` ~1 GB, `effective_cache_size` ~3 GB — lý do ở §9.2). Backup **mã hoá phía mình** trước khi đẩy lên. PgBouncer chưa bắt buộc ở giai đoạn này (~80–85 kết nối kể cả relay, sweeper, backup, exporter — dưới mức 100 mặc định) — thêm khi số kết nối tiến gần giới hạn.
**Đã làm sớm ở môi trường dev** (`infra/README.md`): database + role theo service, `REVOKE CONNECT ... FROM PUBLIC`, pgBackRest + WAL archive + PITR, restore thành instance riêng (cổng 5433) — mục (1) và (4) của "Xong khi" đã chạy thử được trên dev. **Còn lại cho bước này**: repo thứ hai ngoài máy (B2/R2) + `repo-cipher-type` với passphrase lấy từ Vault, `CONNECTION LIMIT`/timeout theo role, autovacuum, `mem_limit`, **siết `pg_hba.conf`** (image mặc định `trust` mọi kết nối loopback/socket trong container — ai chạy được lệnh trong container Postgres là vào được bằng bất kỳ role nào, kể cả superuser), và chạy lại toàn bộ "Xong khi" trên máy production.
**Xong khi**:

1. Role của `cart` **không `CONNECT` được** vào database của `catalog` (không chỉ là không đọc được bảng — mặc định Postgres cho mọi role kết nối vào mọi database).
2. Mở một transaction trong `psql` bằng role của `cart` rồi để đó → bị cắt sau `idle_in_transaction_session_timeout`. Mở quá `CONNECTION LIMIT` kết nối bằng role `cart` → kết nối thừa bị từ chối, các role khác không bị ảnh hưởng.
3. Mở một file backup trên object storage → không đọc được nội dung (đã mã hoá).
4. **Restore thử**: dựng một container Postgres mới hoàn toàn trống, khôi phục từ backup về một thời điểm cụ thể (PITR, ví dụ "5 phút trước"), đếm dữ liệu khớp. Ghi lại mất bao lâu — so với RPO ≤ 5 phút (`backend-plan.md` §7).

**Vì sao**: Một máy, một Postgres = **điểm hỏng duy nhất**, và đó là đánh đổi chấp nhận có ý thức ở giai đoạn này (`backend-plan.md` §9.1). Thứ bù lại là backup ra ngoài + đã diễn tập restore. Mục (4) là mục quan trọng nhất của cả giai đoạn B9.
**Tìm hiểu sâu**: WAL (Write-Ahead Log) và PITR — vì sao Postgres khôi phục được về đúng một giây bất kỳ. RPO/RTO: mất tối đa bao nhiêu dữ liệu / mất bao lâu để chạy lại.

### Bước B9.3 — Envoy làm proxy biên + Cloudflare Tunnel

**Làm gì**: Container Envoy với file cấu hình `infra/compose/envoy/envoy.yaml`:

- **Route**: `/api/v1/events` → cluster `tracking`, `/api/*` → cluster `gateway`, còn lại → cluster `storefront`. Hostname `admin.<domain>` → gateway admin, chỉ đi qua Cloudflare Access (`backend-plan.md` §2). Mỗi cluster kiểu `STRICT_DNS` trỏ tới **tên container**, có **kiểm tra sức khoẻ chủ động** gọi `/readyz`.
- **Cứng hoá biên** đủ 12 mục ở `backend-plan.md` §6.4 (thêm **chuẩn hoá đường dẫn** và **giới hạn HTTP/2** so với danh sách dưới): IP thật từ `CF-Connecting-IP`, timeout đọc header / nhàn rỗi / cả request, giới hạn kích thước header, từ chối header có dấu gạch dưới, giới hạn bộ đệm mỗi kết nối, overload manager, circuit breaker tới upstream, admin chỉ nghe `127.0.0.1`, và **`local_ratelimit` theo IP thật** (tầng rate limit thô của §6.2) — ngưỡng rộng vì CGNAT, miễn cho `/api/v1/webhooks/*`, có đường tắt cho load test bằng header bí mật. Trước khi viết, **kiểm tra bản Envoy đang pin có đếm riêng được theo từng IP không**; không được thì dùng rate limit của Cloudflare cho tầng này.
- Container `cloudflared` nối tunnel tới Cloudflare và chỉ chuyển traffic tới Envoy — máy chủ **không mở port nào** ra Internet. Tạo **Cache Rule** trên Cloudflare cho các đường dẫn trang công khai (gói Free không tự cache HTML). Quản trị (SSH, Grafana) qua Tailscale hoặc Cloudflare Access.

Nên làm cấu hình Envoy **theo từng mục một** và chạy bài kiểm tra tương ứng ngay sau mỗi mục, thay vì viết cả file rồi mới thử — cấu hình Envoy dài, lỗi ở giữa rất khó tìm.

**Xong khi** — định tuyến và Cloudflare:

- Truy cập được site từ Internet; quét port IP công khai của máy → không port nào mở.
- Gọi một trang sản phẩm hai lần → lần hai có `cf-cache-status: HIT`, **và** response không có header `Set-Cookie` (có `Set-Cookie` là Cloudflare không cache — ví dụ cookie locale của next-intl).
- Gọi `/api/...` hai lần → không bao giờ `HIT` (B3.7).
- (Tạm chạy 2 bản `gateway` để kiểm) làm một bản trả `503` ở `/readyz` → Envoy rút bản đó ra, **mọi request vẫn thành công** qua bản còn lại. Tạo lại container `gateway` (IP đổi) → Envoy tự nhận IP mới, không có lỗi `503`/`502` kéo dài.

**Xong khi** — cứng hoá (mỗi dòng chứng minh một mục của §6.4 thật sự hoạt động):

- **Rate limit thô**: bắn 1.000 request/giây từ một IP → phần vượt nhận `429` từ Envoy, và **log của gateway/storefront không thấy các request bị chặn** (bị chặn trước khi tới code Go); IP khác không bị ảnh hưởng.
- **IP thật**: log truy cập của Envoy ghi IP của người dùng, không phải IP của container `cloudflared`.
- **Slowloris**: mở một kết nối, gửi header mỗi byte một lần thật chậm → Envoy cắt kết nối sau đúng timeout đọc header.
- **Header quá lớn** (vượt `max_request_headers_kb`) → bị từ chối; header `X_Forwarded_For` (gạch dưới) → bị từ chối.
- **Admin**: từ một container khác trên cùng mạng, gọi cổng admin của Envoy → không kết nối được; chỉ gọi được từ bên trong chính container Envoy.
- **Chuẩn hoá đường dẫn**: `GET /api//v1/webhooks/../graphql` và `/api/v1%2Fwebhooks/x` → không lọt vào route được miễn rate limit, không tới nhầm service.
- **Webhook**: 50 request liên tiếp tới `/api/v1/webhooks/vnpay` từ một IP → không cái nào bị `429`.
- **Admin API**: gọi `/api/admin/...` hoặc hostname admin mà không qua Cloudflare Access → không tới được gateway; dùng JWT của user thường (sai `aud`) → bị từ chối.
- **Overload manager**: cho Envoy chạy với giới hạn RAM thấp rồi bắn tải lớn với body lớn → Envoy bắt đầu từ chối request mới (`503`) thay vì bị giết vì OOM; hết tải thì tự nhận lại.

**Tìm hiểu sâu**: Kiến trúc Envoy — listener → filter chain → HTTP connection manager → route → cluster; vì sao Envoy tách cấu hình thành các phần có thể nạp động (xDS: LDS/RDS/CDS/EDS) và vì sao đó là nền của service mesh. Đọc: tài liệu Envoy, đặc biệt mục "Configuring Envoy as an edge proxy". Thêm: vì sao tunnel đi _ra_ (outbound) an toàn hơn mở port đi _vào_.

### Bước B9.4 — Quy trình deploy (kiểu pull) + chuỗi cung ứng

**Làm gì**:

- **CI**: build image, gắn tag theo git commit, `govulncheck`, quét lỗ hổng image (Trivy/Grype), sinh SBOM, **ký image bằng `cosign`** (keyless qua OIDC của CI), đẩy lên registry (ví dụ GHCR). Base image pin theo digest. Bật Renovate/Dependabot.
- **Máy chủ — deploy kiểu pull** (`backend-plan.md` §9.4): một agent nhỏ định kỳ đọc "phiên bản mong muốn" (tag mới nhất đã ký, hoặc một file trong git) → **kiểm chữ ký `cosign`** → kéo image → chạy container migration một lần (`docker compose run --rm <service>-migrate`, kết nối thẳng Postgres) → `docker compose up -d` các service đổi image → kiểm `/readyz`, không đạt thì tự quay về tag cũ. Token registry trên máy chỉ có quyền đọc. CI **không** kết nối vào máy chủ.
- **Rollback** = một lệnh chạy lại tag trước. Migration theo checklist ở `backend-plan.md` §4.3 (`lock_timeout`, `CREATE INDEX CONCURRENTLY` với `NO TRANSACTION`, luôn tương thích với bản trước).

**Xong khi**:

- Merge một thay đổi → vài phút sau máy chủ tự chạy bản mới, không ai đăng nhập vào máy.
- Đẩy một image **không được ký** (hoặc ký bằng khoá khác) lên registry với tag mới → agent **từ chối** deploy và cảnh báo.
- Deploy một bản có migration mới, rồi **rollback về tag trước** → site vẫn chạy đúng (bản cũ chạy được trên schema mới).
- Một migration cố ý chờ khoá (giữ một transaction mở trên bảng đó) → migration thất bại sau `lock_timeout`, các query khác của bảng **không bị treo**.
- Trong lúc deploy, chạy một vòng lặp gọi API liên tục và **đo số request lỗi, ghi lại con số**.

**Vì sao — và giới hạn phải nói thẳng**: Compose tạo lại container theo kiểu dừng cũ → chạy mới, nên mỗi service có **vài giây không phục vụ được** khi deploy — và thời gian đó tính vào ngân sách lỗi của SLO 99,5%. Chấp nhận được lúc còn ít người dùng. Nếu con số đo được không chấp nhận được: chạy 2 bản `gateway` sau Envoy và deploy lần lượt từng bản — kiểm tra sức khoẻ chủ động của Envoy (B9.3) rút bản đang tắt ra trước khi nó ngừng hẳn. Deploy không gián đoạn thật sự (rolling update) là một trong các lý do chính để chuyển sang k8s ở B12.
**Tìm hiểu sâu**: Supply-chain security — SLSA, Sigstore/cosign (ký keyless bằng OIDC là gì), SBOM. Pull-based deploy và GitOps — vì sao máy chủ tự kéo an toàn hơn để CI đẩy vào.
**Lưu ý**: theo quy định chung, deploy phải đi qua CI/CD và migration cần được duyệt — không gõ lệnh deploy tay tuỳ hứng.

### Bước B9.5 — Secret + diễn tập "mất máy"

**Làm gì**: File `.env` từng service không nằm trong git; bản mã hoá bằng SOPS + age nằm trong git, giải mã trên máy chủ lúc deploy. Có `.env.example` liệt kê đủ tên biến. Khoá `age` giữ bản sao offline (`backend-plan.md` §9.1).
**Xong khi**:

- `git grep` toàn repo không thấy secret dạng rõ.
- **Diễn tập mất máy**: lấy một máy trống (hoặc VM), chỉ từ **git + khoá age + backup ở B9.2**, dựng lại toàn bộ site chạy được. Ghi lại từng bước và tổng thời gian — **đây là RTO thật**, so với mục tiêu ≤ 4 giờ (`backend-plan.md` §7).

**Vì sao**: Với một máy, "máy chết" không phải chuyện _nếu_ mà là chuyện _khi nào_ (ổ cứng, nguồn điện, bản cập nhật hỏng). Diễn tập này biến nỗi lo thành một quy trình có thời gian đo được — và thường lộ ra vài thứ chỉ nằm trong đầu, chưa ghi ở đâu.

---

## Giai đoạn B10 — Observability & SLO

### Bước B10.1 — OpenTelemetry trong `go-common`

**Làm gì**: Tự động đo metric RED cho mọi handler HTTP/gRPC, truyền trace context qua gRPC và qua event NATS (đặt trong header message).
**Xong khi**: Một request đặt hàng hiện thành **một trace** đi qua gateway → order → catalog → (event) → payment.

### Bước B10.2 — Lưu trữ + dashboard

**Làm gì**: Service đẩy OTLP thẳng vào VictoriaMetrics (metrics) + VictoriaLogs (logs) + Grafana Tempo (traces, lấy mẫu 5–10%) — chưa cần OTel Collector (`backend-plan.md` §8). Grafana dashboard RED cho từng service.
**Xong khi**: Từ một dòng log lỗi, bấm sang được đúng trace của request đó.

### Bước B10.3 — SLO + cảnh báo

**Làm gì**: SLO **99,5%** cho API đọc và API đặt hàng (`backend-plan.md` §7 — không đặt 99,9% khi chỉ có một máy); thời gian gián đoạn khi deploy tính vào ngân sách lỗi; cảnh báo theo **tốc độ đốt error budget** (burn rate), gửi về Telegram/Zalo/email.
**Xong khi**: Cố ý làm `catalog` trả lỗi 5% → nhận cảnh báo trong vài phút; lỗi 0,05% thoáng qua → **không** bị cảnh báo làm phiền.
**Tìm hiểu sâu**: Sách "Site Reliability Engineering" (Google), chương về SLO và Alerting on SLOs.

---

## Giai đoạn B11 — Kiểm chứng "hàng triệu user"

### Bước B11.1 — Load test bằng k6

**Làm gì**: Kịch bản mô phỏng hành vi thật (xem → tìm → thêm giỏ → đặt) ở mức cao điểm ước lượng tại `backend-plan.md` §0, **trải trên nhiều URL** (đuôi dài của danh mục, cả hai locale — không chỉ vài trang nóng). k6 chạy từ một máy nên dùng đường tắt rate limit có kiểm soát (header bí mật, B9.3), không tắt rate limit.
**Xong khi**:

- Đạt SLO ở mức tải đó; ghi lại số liệu CPU/RAM từng service vào tài liệu dung lượng.
- **Đo tỉ lệ trúng cache CDN thật** (analytics của Cloudflare) và **CPU cho mỗi lần SSR** của storefront — thay con số "~90%" giả định ở `backend-plan.md` §0 bằng số đo. Nếu thấp: tăng `s-maxage`/`stale-while-revalidate`, bật Tiered Cache, đo lại.
- Trong lúc load, luồng event của `tracking` chạy cùng lúc — đo tổng CPU của cả máy, không đo riêng từng phần.
  **Vì sao**: Đây là bước biến "chịu được hàng triệu user" từ lời hứa thành con số đo được.

### Bước B11.2 — Giả lập flash sale

**Làm gì**: 5.000 người dùng ảo cùng mua 1 sản phẩm tồn kho 100 trong 60 giây.
**Xong khi**: Đúng 100 đơn thành công, không bán quá — **kể cả khi khởi động lại container Redis giữa đợt** (suất nằm ở Postgres, B6.7); **không tài khoản nào mua quá giới hạn mỗi người** (`backend-plan.md` §5.2) kể cả khi một tài khoản bắn nhiều request song song; các request còn lại nhận lỗi rõ ràng (hết hàng / 429) trong thời gian ngắn, không timeout; các trang khác của site vẫn chạy bình thường trong lúc đó.
**Vì sao**: Nếu hot row thành vấn đề, đây là lúc áp dụng các nâng cấp ở `backend-plan.md` §5.2 — theo số đo, không theo đoán.

### Bước B11.3 — Diễn tập sự cố

**Làm gì**: Lần lượt, trong khi đang chạy load: `docker kill` ngẫu nhiên từng container service, tắt cache, tắt NATS, restart Postgres, và **khởi động lại cả máy**.
**Xong khi**: Mỗi kịch bản có ghi chép: người dùng thấy gì, hệ thống tự hồi phục sau bao lâu, có mất dữ liệu không. Kịch bản nào mất dữ liệu → sửa trước khi launch (launch = sau B11, `backend-plan.md` §11). Riêng kịch bản "restart cả máy": mọi container tự lên lại theo đúng thứ tự phụ thuộc, không cần gõ lệnh nào.

### Bước B11.4 — Kế hoạch dung lượng

**Làm gì**: Từ số đo B11.1–B11.2, viết `docs/capacity.md`: mỗi 100k MAU thêm cần bao nhiêu CPU/RAM, thành phần nào đầy trước, **khi nào một máy không còn đủ** (đó là điểm bắt đầu B12).
**Xong khi**: Trả lời được bằng số: "nếu user tăng gấp 5 thì phải làm gì, tốn thêm bao nhiêu".

---

## Giai đoạn B12 — Chuyển lên Kubernetes (bàn sau)

**Chưa chốt chi tiết — sẽ bàn lại khi tới.** Chuyển khi có lý do đo được (`backend-plan.md` §12): một máy không còn đủ tài nguyên theo B11.4, cần chịu được mất một máy mà site vẫn chạy, hoặc số request lỗi mỗi lần deploy đo ở B9.4 không còn chấp nhận được.

Hướng đi dự kiến (bản nháp ở `backend-plan.md` §9.5): **Kubernetes chuẩn (upstream, không phải k3s)**, dựng bằng `kubeadm`, 3 node × 16 GB, tự chọn CNI và storage, CloudNativePG (primary + replica, replication đồng bộ), NATS 3 bản, **Envoy Gateway** theo Gateway API (dùng lại cấu hình cứng hoá của B9.3), Flux + Kustomize, PriorityClass để luồng mua hàng được ưu tiên khi thiếu tài nguyên. Những điều đã biết trước sẽ cần kiểm chứng ở giai đoạn này, ghi lại để không phải phát hiện lại:

- **Rolling deploy không rơi request** cần cả graceful shutdown (đã có từ B1.3) **và** `preStop` sleep 5–10 giây (action `sleep` có sẵn của k8s — image distroless không có lệnh `sleep`).
- **Tắt một node**: k8s mặc định chờ ~5 phút mới đuổi pod khỏi node chết; volume cục bộ (local PV) không tự đi theo pod sang node khác — cần tính trước thời gian hồi phục thực tế, không mong đợi "ngay lập tức".
- **Postgres failover**: kill pod primary → replica lên thay; với replication đồng bộ thì không mất đơn đã báo thành công.
- **gRPC khi scale service nội bộ lên nhiều bản**: load balancer lớp 4 chỉ chia _kết nối_, mà gRPC gửi mọi request qua một kết nối HTTP/2 lâu dài → một bản gánh gần hết tải. Cần giới hạn tuổi kết nối phía server hoặc proxy lớp 7 (`backend-plan.md` §3.5). Kiểm chứng: chạy 3 bản `catalog` dưới tải, cả 3 phải nhận lượng request gần bằng nhau.

---

## Bẫy phổ biến

| Bẫy                                     | Hậu quả                                                  | Cách tránh                                              |
| --------------------------------------- | -------------------------------------------------------- | ------------------------------------------------------- |
| Goroutine không có điều kiện dừng       | Rò rỉ bộ nhớ dần, container chết vì OOM sau vài ngày     | Mọi goroutine nhận `ctx`, và luôn có đường thoát        |
| Quên đóng `rows` sau query              | Cạn connection pool, mọi request treo                    | `defer rows.Close()`; sqlc lo phần lớn việc này         |
| Gọi service khác trong transaction DB   | Giữ khoá DB trong lúc chờ mạng → tắc nghẽn toàn DB       | Gọi mạng trước hoặc sau transaction, không ở giữa       |
| Retry thao tác không idempotent         | Đơn trùng, trừ tiền hai lần                              | Chỉ retry thứ idempotent, hoặc dùng Idempotency-Key     |
| Log dữ liệu cá nhân                     | Vi phạm pháp luật dữ liệu cá nhân, lộ khi log bị đọc     | Middleware lọc trường nhạy cảm, review log thường xuyên |
| Liveness probe kiểm tra DB              | DB chậm → k8s restart toàn bộ pod cùng lúc (khi lên k8s) | Liveness chỉ kiểm process; DB để ở readiness            |
| Không đặt resource limit / `GOMEMLIMIT` | Một service ăn hết RAM node, kéo sập service khác        | Đặt requests/limits cho mọi Deployment                  |
| Backup không bao giờ restore thử        | Phát hiện backup hỏng đúng lúc cần nó nhất               | Diễn tập restore định kỳ (bước B9.2)                    |
