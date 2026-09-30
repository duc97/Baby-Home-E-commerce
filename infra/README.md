# infra

Deployment and local-orchestration infrastructure (not populated yet — nothing to orchestrate until `backend/services/*` exist). Everything is **self-hosted**; there is no cloud provider and no managed database. Decisions and reasoning: `docs/backend-plan.md` §9.

**Current target: Docker containers on a single machine, orchestrated with Docker Compose.** Kubernetes comes later and is not designed in detail yet (`docs/backend-plan.md` §9.5).

- `docker-compose.yml` — **local dev infra only**: Postgres, a Redis-protocol cache (Redis by default, switchable to Dragonfly via `CACHE_IMAGE` — `docs/backend-plan.md` §4.4), NATS JetStream, Unleash (feature flags/kill switches, own database on the shared Postgres — `docs/backend-plan.md` §9.6, `docs/backend-steps.md` B2.9), and — **only from Giai đoạn B8** — Kafka (KRaft, single broker) for the user-behavior stream (`docs/backend-plan.md` §5.8). Go services run natively with `go run` during development (`docs/backend-steps.md` B0.2).
- `compose/` — **production on one machine**: every service + Postgres + cache (Redis/Dragonfly) + NATS + Unleash + Kafka + Envoy (edge proxy) + `cloudflared` + observability, with resource limits, health checks and a deploy script (`docs/backend-steps.md` Giai đoạn B9).
- `k8s/` — later (Giai đoạn B12, to be discussed): Kustomize `base/` + `overlays/{staging,prod}/`, standard upstream Kubernetes (kubeadm — not k3s), CloudNativePG, Envoy Gateway, Flux.
