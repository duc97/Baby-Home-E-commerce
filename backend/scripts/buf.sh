#!/usr/bin/env bash
# buf for backend/libs/proto, pinned: backend/scripts/buf.sh <lint|generate|breaking|...> [args]
#   breaking against the last commit:  buf.sh breaking --against '../../../.git#subdir=backend/libs/proto'
set -euo pipefail

PROTO="$(cd "$(dirname "${BASH_SOURCE[0]}")/../libs/proto" && pwd)"
BUF="github.com/bufbuild/buf/cmd/buf@v1.73.0"

cd "$PROTO"
exec go run "$BUF" "$@"
