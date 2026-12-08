#!/usr/bin/env bash
# GraphQL part of .githooks/pre-commit. When the gateway's schema is staged: fail on a breaking
# change (vs HEAD). When the schema or the storefront's queries are staged: fail on generated code
# that no longer matches, the TypeScript types and the gateway's trusted-document manifest.
# Needs `pnpm install` once in this package. Checks only: regenerate with
# backend/scripts/gqlgen.sh and `pnpm generate`, then stage the result.
set -euo pipefail

ROOT="$(git rev-parse --show-toplevel)"
staged() { ! git -C "$ROOT" diff --cached --quiet -- "$@"; }

SCHEMA=backend/services/gateway/graph/schema/
staged "$SCHEMA" apps/storefront/lib/api/queries.ts packages/api-client/codegen.ts || exit 0

echo "graphql: schema or queries changed — checking generated code"
cd "${ROOT}/packages/api-client"
[[ -d node_modules ]] || { echo "run once: cd packages/api-client && pnpm install" >&2; exit 1; }
if staged "$SCHEMA"; then
  pnpm check:schema
  "${ROOT}/backend/scripts/gqlgen.sh" diff
fi
pnpm check:generated
