# Health Contract

What every Go service in this repo promises about its probe endpoints, and what callers may rely on.
Implemented once in `backend/libs/go-common/health` and served by `backend/libs/go-common/admin`.

## 1. Where

| Rule | Note |
|---|---|
| Probes are served on the **ops listener** (`<SVC>_ADMIN_ADDR`, default `:9090`). | Never on the public/API listener, so an edge proxy cannot expose them by accident. |
| The ops listener is **never routed by Envoy** and is published on loopback only in Compose. | It also carries `/admin/log-level`, which is unauthenticated. |
| Method is `GET` (`HEAD` follows from it). Other methods are `405`. | Go's `ServeMux` method patterns. |

## 2. Endpoints

### `GET /livez` — "is the process alive?"

| | |
|---|---|
| Success | `200` `{"status":"ok"}` |
| Failure | None by design: if the process can answer, it is live. |
| Dependencies | **Never checked.** |

> Why: if liveness looked at the database, a slow database would make the orchestrator restart every
> instance at once and turn a small incident into an outage.

### `GET /readyz` — "should traffic be sent here?"

| State | Status | Body |
|---|---|---|
| All checks pass | `200` | `{"status":"ok","checks":{"postgres":"ok"}}` |
| Any check fails or times out | `503` | `{"status":"fail","checks":{"postgres":"fail"}}` |
| Shutting down (draining) | `503` | `{"status":"draining"}` |

Guarantees:

- Checks run **concurrently**, each bounded by `<SVC>_READY_TIMEOUT` (default `2s`). A check that ignores
  its context is still cut off at the timeout.
- The body names a failing check but **never its error**. Errors go to the log (once per state change),
  not to whoever can reach the probe.
- Check names are stable identifiers (today: `postgres`). Adding a check is compatible; renaming one is not.
- `gateway` registers **no** dependency checks: it must start and serve with its backends down
  (it degrades per request instead), so its `/readyz` only reflects process state and draining.
- Only **hard** dependencies belong in a check. Optional ones (cache, feature flags, JWKS) must not,
  otherwise their outage removes every instance from rotation.

## 3. Response format

| Header | Value |
|---|---|
| `Content-Type` | `application/json` |
| `Cache-Control` | `no-store` |

Bodies contain only the fields above. No version, hostname, config or error text.

## 4. Shutdown sequence

1. Signal received → `/readyz` starts returning `503 draining` **first**.
2. The service keeps serving for `<SVC>_DRAIN_DELAY` (default `0s`) so the load balancer's checks
   notice and stop routing.
3. Listeners then close, bounded by `<SVC>_SHUTDOWN_TIMEOUT` (default `20s`).

`DRAIN_DELAY + SHUTDOWN_TIMEOUT` must stay below the container's stop grace period.

## 5. Consumers

| Consumer | Uses | Notes |
|---|---|---|
| Docker `HEALTHCHECK` | `/app/server -healthcheck` → `/readyz` on the container's own ops port | Needs no secrets to run. Docker does **not** restart an `unhealthy` container; the service must exit on unrecoverable failure itself. |
| Envoy (from B9) | `/readyz` per instance | Removes a non-ready instance from rotation. |
| Kubernetes (future) | `/livez` → liveness, `/readyz` → readiness | Do not point liveness at `/readyz`. |

## 6. Changing this contract

- Compatible: new check names, new optional fields in `checks`.
- Breaking (needs a note in `docs/backend-steps.md` and an Envoy/Compose review): changing status
  codes, paths, the ops port convention, or making `/livez` depend on anything.
