# libs

Shared Go code used across `backend/services/*` (not implemented yet). Part of the **single `go.mod` in `backend/`** — no `go.work`, no per-library module (see `docs/backend-plan.md` §1 and `backend/services/README.md`). Local changes are visible to every service immediately because it's all one module.

- `proto/` — gRPC service contracts shared between services (e.g. `catalog/v1/catalog.proto`, `order/v1/order.proto`), managed with `buf` (lint + breaking-change checks)
- `go-common/` — `cache` package (the only place that talks to the Redis-protocol cache, so Redis and Dragonfly stay swappable), `flags` package (thin wrapper around the official `unleash-client-go` SDK — feature flags/kill switches, not hand-rolled — `docs/backend-plan.md` §9.6), `config` package (**built, B1.1**: typed flat struct from `<SERVICE>_*` env vars, fail-fast with every bad variable named, secrets only via `_FILE` as `Secret`/`SecretFile`, `.env.example` generated from the struct), `logging` package (**built, B1.2**: `log/slog` JSON with the §8.1 field schema, request/trace ids from context on every line, sensitive-key redaction, HTTP middleware for request ids + one access line per request), OpenTelemetry setup, server bootstrap with graceful shutdown + `/livez` `/readyz`, JWT auth middleware, shared error types, NATS publish/consume helpers
- `events/` — message schemas for the async event bus (e.g. `order.created`, `payment.succeeded`), each with `event_id`, `occurred_at`, `version`
  - `events/analytics/v1/` — user-behavior event schemas sent via Kafka to the external AI recommendation service; a contract with **another party**, so `buf breaking` applies just as strictly (`docs/backend-plan.md` §5.8)

Build order and exact contents: `docs/backend-steps.md` Giai đoạn B0–B1.
