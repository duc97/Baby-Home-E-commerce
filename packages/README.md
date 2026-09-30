# packages

Shared frontend code used across `apps/*` (not populated yet — today `apps/storefront` is self-contained with no build step or package manager).

- `ui/` — shared design system/components (should absorb the tokens and component classes currently in `apps/storefront/assets/css/styles.css`)
- `api-client/` — TypeScript types generated from `backend/services/gateway`'s GraphQL schema (GraphQL Code Generator), plus a thin `fetch` wrapper; the few REST endpoints (auth, uploads, file downloads) get small typed helpers here too
- `config/` — shared eslint/tsconfig/tailwind config

This only becomes a real npm/pnpm workspace once `apps/storefront` (and `apps/admin`) move to a Node-based toolchain (planned: Next.js).
