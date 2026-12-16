# @nhabe/api-client

TypeScript types, typed documents and `request()` for the gateway's GraphQL API. The types are generated from its schema (`backend/services/gateway/graph/schema/*.graphqls`) — the same file gqlgen generates the Go server from, so the two sides cannot drift (`docs/backend-plan.html` §3.2).

A standalone pnpm package, **not** a workspace member: no root `package.json`, its own lockfile. `apps/storefront` depends on it with `link:` and uses it on the server only (`lib/api/gateway.ts` is `server-only`).

```bash
cd packages/api-client
pnpm install          # once per clone (the pre-commit hook needs it)
pnpm generate         # schema + apps/storefront/lib/api/queries.ts → src/generated/ and the gateway's documents.json
pnpm check:generated  # fails if either is stale
pnpm check:schema     # fails on a breaking schema change vs HEAD (SCHEMA_BASE=<rev> to compare elsewhere)
pnpm test             # request() (node --test)
```

## Queries and trusted documents

Queries are written in the app (`apps/storefront/lib/api/queries.ts`, one operation each) and typed from the schema: `graphql(...)` gives a document whose result and variables are inferred. Only its SHA-256 goes over the wire (`request()`); the gateway runs outside dev only the documents registered in `backend/services/gateway/cmd/server/documents.json`, which `pnpm generate` writes. So a changed query needs `pnpm generate` and a **gateway deploy before the storefront**. A new app adds its glob to `codegen.ts`. `request()` throws `GatewayError` with the gateway's `extensions.code` (`RATE_LIMITED` + `retryAfter`, `SERVICE_UNAVAILABLE`, ...), or `UNREACHABLE` / `TIMEOUT` / `BAD_RESPONSE`.

`.githooks/pre-commit` runs `check:schema` and `backend/scripts/gqlgen.sh diff` when the schema is staged, and `check:generated` when the schema or the queries are. There is no CI yet (B9.4), so `git commit --no-verify` skips them; when CI exists, run the same commands there with `SCHEMA_BASE=origin/main`.

## Changing the schema

Add fields freely. To remove or retype one a released client may use: mark it `@deprecated(reason: "...")` first and remove it only once no client uses it — the breaking-change check exists to make that deliberate.
