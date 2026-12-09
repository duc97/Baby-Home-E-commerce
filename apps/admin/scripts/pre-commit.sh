#!/usr/bin/env bash
# apps/admin part of .githooks/pre-commit. When an admin .proto, the generated types or the views checked against them
# are staged: fail on lib/gen that no longer matches the protos, then type-check (lib/wire.ts is the wire contract).
# Needs `pnpm install` once in apps/admin (the protoc-gen-es plugin runs from its node_modules). Checks only:
# regenerate with `cd apps/admin && pnpm generate`, then stage the result.
set -euo pipefail

ROOT="$(git rev-parse --show-toplevel)"
staged() { ! git -C "$ROOT" diff --cached --quiet -- "$@"; }

staged backend/libs/proto/catalog/v1/admin.proto backend/libs/proto/content/v1/ backend/libs/proto/order/v1/admin.proto \
  backend/libs/proto/buf.gen.admin.yaml apps/admin/lib/ || exit 0

echo "admin: staff API protos or views changed — checking generated types and the wire contract"
cd "${ROOT}/apps/admin"
[[ -d node_modules ]] || { echo "run once: cd apps/admin && pnpm install" >&2; exit 1; }
pnpm -s check:generated
npx tsc --noEmit
