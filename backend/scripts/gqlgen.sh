#!/usr/bin/env bash
# gqlgen for backend/services/gateway: backend/scripts/gqlgen.sh [generate|diff]
#   diff   regenerates, then fails if that changed or added anything versus the git index
#          (for CI once it exists, B9.4); the regenerated files stay in place — stage them
# The version is the runtime library's in go.mod, so the generator and the code it generates
# against cannot drift. Not a `tool` in go.mod: the module graph only needs the library.
set -euo pipefail

cd "$(cd "$(dirname "${BASH_SOURCE[0]}")/../services/gateway" && pwd)"
GQLGEN="github.com/99designs/gqlgen@$(go list -m -f '{{.Version}}' github.com/99designs/gqlgen)"

case "${1:-generate}" in
  generate) exec go run "$GQLGEN" generate ;;
  diff)
    go run "$GQLGEN" generate
    if ! git diff --quiet -- graph || [[ -n "$(git ls-files --others --exclude-standard -- graph)" ]]; then
      echo "generated code is stale: run backend/scripts/gqlgen.sh and stage the result" >&2
      exit 1
    fi
    ;;
  *) echo "usage: $0 [generate|diff]" >&2; exit 2 ;;
esac
