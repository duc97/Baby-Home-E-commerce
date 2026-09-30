# services

Planned Go microservices (not implemented yet). Frontend apps never call a service directly — only through `gateway`. Full architecture and reasoning: `docs/backend-plan.md`; build order and step-by-step guide: `docs/backend-steps.md`.

**Database per service = a separate database + a separate Postgres role on one shared Postgres**, not one Postgres server per service. The boundary is enforced by Postgres permissions (a service's role can only access its own database), so no service can query another service's data; moving a busy service to its own Postgres later is just a connection-string change (`docs/backend-plan.md` §4.1).

**Go modules**: a single `go.mod` in `backend/` covers all services — not one module per service, and not at the repo root (the rest of the repo, `apps/storefront`, isn't Go code). The repo builds with Bazel (`rules_go` + Gazelle), and Gazelle's `go_deps` works cleanest with one module. Service boundaries are enforced by Bazel `visibility` in each `BUILD.bazel` instead, which is stricter than separate modules: a build fails outright if `order` imports `catalog`'s `internal/`. Plain `go build ./...` / `go test ./...` keep working alongside Bazel.

Planned services, one directory each when scaffolded (built in the order in `docs/backend-plan.md` §11, not all at once):

- `gateway` — API Gateway / BFF, the only entry point frontend apps call; served under `/api/*` on the site's own domain — GraphQL at `/api/graphql`, plus REST for auth, webhooks, uploads and downloads
- `catalog` — products, per-locale translations and slugs, categories, prices, **and inventory + stock reservations** (as its own `internal/inventory` module, splittable into a separate service later)
- `cart` — server-side cart for logged-in users, and merging the guest `localStorage` cart from `apps/storefront` on login
- `order` — checkout saga, order lifecycle; initially also hosts shipping and promotions/vouchers as internal modules
- `payment` — payment processing (COD, VNPay/MoMo/ZaloPay), gateway callbacks, reconciliation
- `user` — auth (phone OTP, JWT), accounts, baby/child profiles, address book
- `content` — cẩm nang / blog articles and their translations
- `notification` — email/Zalo ZNS notifications, driven by events
- `tracking` — collects user-behavior events (REST `POST /api/v1/events`, routed by Envoy straight here, not via `gateway`) plus server-side purchase events from NATS, writes them to Kafka, and forwards them to an **external** AI recommendation service. Collection and delivery only — the AI itself is another party's system (`docs/backend-plan.md` §5.8)

Each service, once scaffolded, follows: `cmd/server/main.go`, `cmd/migrate/main.go`, `internal/{handler,service,repository,model}/`, `migrations/`, `queries/` (sqlc), `BUILD.bazel` (container image built by `rules_oci`, so no per-service Dockerfile). **This layout is a mandatory Clean Architecture (Robert C. Martin), not just a naming convention**: dependencies point inward only (`handler` → `service` → `repository`, `model` depends on nothing), `service` owns the repository interfaces it needs rather than importing `repository`'s concrete types, and the boundary is enforced by `depguard` in CI, not by code review alone — see `docs/backend-plan.md` §10.1 and `docs/backend-steps.md` B1.6. Service-to-service calls use gRPC via `connect-go` (contracts in `backend/libs/proto`); cross-service async events go through NATS JetStream with a transactional outbox, not direct DB access.

Runs as Docker containers on one machine for now (`infra/README.md`); Kubernetes later.
