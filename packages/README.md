# packages

Shared frontend code used across `apps/*` (mostly not populated yet — `apps/storefront` is a self-contained Next.js + pnpm app; code moves here once a second app, `apps/admin`, needs it). Only `api-client/` exists so far.

- `ui/` — shared design system/components (should absorb the tokens and component classes currently in `apps/storefront/assets/css/styles.css`)
- `api-client/` — **built (B3.1)**, see its `README.md`: TypeScript types generated from `backend/services/gateway`'s GraphQL schema (GraphQL Code Generator), plus a thin `fetch` wrapper; the few REST endpoints (auth, uploads, file downloads) get small typed helpers here too
- `config/` — shared eslint/tsconfig/tailwind config

This only becomes a real npm/pnpm workspace once `apps/storefront` (and `apps/admin`) move to a Node-based toolchain (planned: Next.js).
