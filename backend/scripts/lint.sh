#!/usr/bin/env bash
# golangci-lint for the backend module: backend/scripts/lint.sh [run|fmt] [args...]
# Pinned via go run (not a `tool` in go.mod) to keep its deps out of the module graph.
set -euo pipefail

BACKEND="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GOLANGCI_LINT="github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.14.0"

cd "$BACKEND"
exec go run "$GOLANGCI_LINT" "${@:-run}"
