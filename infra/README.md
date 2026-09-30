# infra

Deployment and local-orchestration infrastructure (not populated yet — nothing to orchestrate until `backend/services/*` exist). Everything is **self-hosted**; there is no cloud provider and no managed database. Decisions and reasoning: `docs/backend-plan.md` §9.

**Current target: Docker containers on a single machine, orchestrated with Docker Compose.** Kubernetes comes later and is not designed in detail yet (`docs/backend-plan.md` §9.5).

- `docker-compose.yml` — **local dev infra only**: Postgres, a Redis-protocol cache (Redis by default, switchable to Dragonfly via `CACHE_IMAGE` — `docs/backend-plan.md` §4.4), NATS JetStream, Unleash (feature flags/kill switches, own database on the shared Postgres — `docs/backend-plan.md` §9.6, `docs/backend-steps.md` B2.9), and — **only from Giai đoạn B8** — Kafka (KRaft, single broker) for the user-behavior stream (`docs/backend-plan.md` §5.8). Go services run natively with `go run` during development (`docs/backend-steps.md` B0.2). Currently only the B0.2 trio (Postgres, cache, NATS) is defined; Unleash and Kafka get added in their own step, not now.
  - Overridable via environment or a local `infra/.env` (gitignored, not committed — no `.env.example` here since a repo-wide hook blocks any `.env*` write, even placeholder-only): `POSTGRES_USER` (default `nhabe`), `POSTGRES_PASSWORD` (default `nhabe_dev_only` — dev-only, never used beyond a local container), `DEV_DB_PASSWORD` (default `dev_only`, every `<svc>_migrator`/`<svc>_app` role), `CACHE_IMAGE` (default `redis:7-alpine`, swap to `docker.dragonflydb.io/dragonflydb/dragonfly` per §4.4), `POSTGRES_DATA_SOURCE` + `COMPOSE_FILE` (ZFS machines only — see "One-time ZFS setup" below; default is a named volume).
  - All ports bind to `127.0.0.1` only — the dev roles use well-known passwords.
  - Postgres init (`postgres/init/`, runs only on an empty data dir): `pg_stat_statements`, then per service in `catalog user cart order payment content notification` a database + `<svc>_migrator` (owns the schema, runs migrations) + `<svc>_app` (runtime, no DDL, gets DML on new tables via `ALTER DEFAULT PRIVILEGES`); `CONNECT` revoked from `PUBLIC` (`docs/database-design.md` §1, `docs/backend-plan.md` §4.1). Connection limits and role timeouts are still B9.2.

## Database tooling (`scripts/`) — dev equivalents of Django migrations and RDS backups/snapshots

| Script | Django / RDS equivalent | What it does |
| --- | --- | --- |
| `schema.sh <svc> diff <name>` | `makemigrations` | Diffs `backend/services/<svc>/schema/*.sql` (desired state, hand-written) against what the existing migrations produce, writes `migrations/<UTC timestamp>_<name>.sql` in goose format. Uses [stripe/pg-schema-diff](https://github.com/stripe/pg-schema-diff) v1.0.9 on a throwaway tmpfs Postgres (`schema-dev`, port 5434). Output sets `lock_timeout`/`statement_timeout` per statement, uses `CONCURRENTLY` for indexes and marks hazards (`DELETES_DATA`, `INDEX_BUILD`) as comments — **review before committing**. |
| `migrate.sh <svc> up\|down\|status…` | `migrate` | goose v3.28.0 as `<svc>_migrator` against `127.0.0.1:5432/<svc>`; override the DSN with `<SVC>_MIGRATE_DB_URL`. Production uses each service's `cmd/migrate` binary instead (`docs/backend-plan.md` §4.3). |
| `backup.sh [full\|diff\|incr\|info]` | automated backups | pgBackRest into the `pgbackrest_repo` volume, plus continuous WAL archive (`archive_timeout=60`) — any second since the oldest backup is restorable. **Local and unencrypted**: off-site + encrypted repo is B9.2. |
| `restore.sh new <target>` | restore to point in time → new instance | Restores into `postgres-restore` on port **5433**; main cluster untouched. The copy runs with `archive_mode=off` so it can never write WAL into the repo. `restore.sh discard` removes it. |
| `restore.sh in-place <target>` | — (RDS never does this) | Overwrites the main cluster; asks for confirmation. `<target>`: `latest` or `"YYYY-MM-DD HH:MM:SS+00"` (UTC). |
| `snapshot.sh save\|list\|delete <name>` | manual snapshot | `zfs snapshot` of the data dataset — instant, online, crash-consistent (same guarantee as an EBS snapshot). Needs ZFS, see below. |
| `snapshot.sh restore-new <name>` | restore snapshot → new instance | Copies the snapshot into `postgres-restore` on port 5433. |
| `snapshot.sh rollback <name>` | — | PITR of the main cluster to the snapshot's creation time (±1 s), via `restore.sh in-place`. Not `zfs rollback`: rewinding the data files alone makes Postgres rewrite WAL segments pgBackRest already archived, and archiving jams. |

Why no ORM-style auto-migration or Atlas: see the reasoning recorded in `docs/backend-plan.md` §1 (Migration row).

### Vault (`scripts/vault.sh`) — secrets, production-like

Raft storage on `vault_data`, starts **sealed**, Shamir unseal (3 of 5 keys), audit log in `vault_logs`, UI at http://127.0.0.1:8200. Services never talk to Vault: a Vault Agent next to each service logs in with AppRole and keeps secrets rendered to files (`vault-agent-catalog` → volume `catalog_secrets`, file `database_url`), read via `<SVC>_<KEY>_FILE`. Design and reasoning: `docs/backend-plan.md` §9.6.

| Command | Who | |
| --- | --- | --- |
| `vault.sh init` | **you, own terminal, once** | prints 5 unseal keys + root token — store them (password manager), never paste them into a chat/AI session |
| `vault.sh unseal` | **you, after every Vault restart** | paste 3 different keys, one per prompt (hidden input) |
| `vault.sh setup` | **you** (asks for the root token) | idempotent: audit device, database engine (connects as `vault_admin`, then rotates its password so only Vault knows it), `<svc>-app`/`<svc>-migrator` roles + policies for all 7 services, AppRole for catalog, writes `role_id`/`secret_id` into the agent's auth volume |
| `vault.sh status`, `vault.sh verify` | anyone | no secrets printed; verify checks agent → file → short-lived Postgres user → permissions |

- Short-lived users: `default_ttl=1h`, `max_ttl=24h` (migrator 4h). A sealed Vault does not break running services until their credential expires.
- Dev shortcuts (not production): listener without TLS (ports on 127.0.0.1 only), AppRole `secret_id` never expires and stays on disk for agent restarts (production: short TTL + response wrapping), single node without auto-unseal.
- `postgres/init/03-vault-admin.sh` creates `vault_admin` (`CREATEROLE`, holds each `<svc>_app`/`<svc>_migrator` WITH ADMIN OPTION, as PG16+ requires).

### One-time ZFS setup (needs sudo, only on a ZFS machine)

```bash
sudo zfs create -o mountpoint=/srv/nhabe-pg rpool/nhabe-pg
sudo zfs allow -u "$USER" snapshot,destroy,mount rpool/nhabe-pg   # mount: required by destroy's permission check
echo 'POSTGRES_DATA_SOURCE=/srv/nhabe-pg' >> infra/.env
echo 'COMPOSE_FILE=docker-compose.yml:docker-compose.zfs.yml' >> infra/.env
cd infra && docker compose down -v   # new data dir = new cluster, so the old backup repo must go too
docker compose up -d --wait && scripts/backup.sh full
```

The dataset sits outside `rpool/ROOT` so Ubuntu's system snapshots don't include it. Run `docker compose` **from `infra/` without `-f`** (the scripts do) — `-f docker-compose.yml` skips the ZFS override and silently starts an empty cluster on the named volume. `docker-compose.zfs.yml` binds the dataset with `recursive: disabled`: Docker's default recursive bind would copy a snapshot that happens to be automounted (`.zfs/snapshot/<name>`, e.g. right after `restore-new`) into the container at start, pinning it so `snapshot.sh delete` fails with "dataset is busy" until the container restarts.
- Non-ZFS machine: skip all of this; everything except `snapshot.sh` works on the default named volume.
- `compose/` — **production on one machine**: every service + Postgres + cache (Redis/Dragonfly) + NATS + Unleash + Kafka + Envoy (edge proxy) + `cloudflared` + observability, with resource limits, health checks and a deploy script (`docs/backend-steps.md` Giai đoạn B9).
- `k8s/` — later (Giai đoạn B12, to be discussed): Kustomize `base/` + `overlays/{staging,prod}/`, standard upstream Kubernetes (kubeadm — not k3s), CloudNativePG, Envoy Gateway, Flux.
