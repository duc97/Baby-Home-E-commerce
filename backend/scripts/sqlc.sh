#!/usr/bin/env bash
# Generate a service's typed query code: backend/scripts/sqlc.sh <service> [generate|diff|vet]
#   diff  fails if the generated code is stale (for CI once it exists, B9.4)
# sqlc's CLI needs cgo (it embeds Postgres' C parser), so it runs from its official image,
# pinned by digest like every other pinned tool here.
set -euo pipefail

BACKEND="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SQLC_IMAGE="sqlc/sqlc:1.31.1@sha256:70f53171d27b2424e9358869975455a6e955a5aa8e58a998a270a6e34e525537"

svc="${1:?usage: $0 <service> [generate|diff|vet]}"
cmd="${2:-generate}"
[[ "$svc" =~ ^[a-z]+$ && -f "${BACKEND}/services/${svc}/sqlc.yaml" ]] || { echo "no sqlc.yaml for service ${svc}" >&2; exit 2; }

exec docker run --rm --user "$(id -u):$(id -g)" \
  -v "${BACKEND}/services/${svc}:/src" -w /src "$SQLC_IMAGE" "$cmd"
