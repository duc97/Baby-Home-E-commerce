#!/usr/bin/env bash
# Builds the images docker-compose.yml runs (nhabe/<name>:${NHABE_TAG}): the ten Go services through Bazel
# (rules_oci, distroless, no Dockerfile) and storefront/admin through their Dockerfiles (BuildKit caches).
#   scripts/build-images.sh                    # every image
#   scripts/build-images.sh catalog storefront # some
#   NHABE_TAG=... REGISTRY=registry.example:5000/nhabe scripts/build-images.sh   # also push
# The tag defaults to the commit the Go binaries log as `version` (12 chars, "-dirty" with local changes);
# a -dirty tag is never pushed.
set -euo pipefail
cd "$(dirname "$0")/../.."
BAZEL="${BAZEL:-$(command -v bazelisk || echo "$HOME/go/bin/bazelisk")}"
GO_IMAGES="cart catalog config content gateway notification order payment tracking user"
WEB_IMAGES="storefront admin"
TAG="${NHABE_TAG:-$(tools/bazel/workspace_status.sh | awk '{print $2}')}"
REGISTRY="${REGISTRY:-}"

go=() web=()
for n in ${*:-$GO_IMAGES $WEB_IMAGES}; do
  if [[ " $GO_IMAGES " == *" $n "* ]]; then go+=("$n")
  elif [[ " $WEB_IMAGES " == *" $n "* ]]; then web+=("$n")
  else echo "unknown image: $n (one of: $GO_IMAGES $WEB_IMAGES)" >&2; exit 2; fi
done
if [[ -n "$REGISTRY" && "$TAG" == *-dirty ]]; then echo "refusing to push the -dirty tag $TAG: commit first" >&2; exit 2; fi

# The web builds run beside Bazel: Next's build leaves cores idle that Bazel's link actions use.
LOGS="$(mktemp -d)"
trap 'rm -rf "$LOGS"' EXIT
declare -A pid
for n in "${web[@]}"; do
  docker build -f "apps/$n/Dockerfile" -t "nhabe/$n:$TAG" -t "nhabe/$n:dev" . >"$LOGS/$n" 2>&1 & pid[$n]=$!
done

if ((${#go[@]})); then
  targets=()
  for n in "${go[@]}"; do targets+=("//backend/services/$n/cmd/server:load"); done
  "$BAZEL" build --config=release "${targets[@]}" # one invocation: shared analysis, actions in parallel
  for n in "${go[@]}"; do
    "$BAZEL" run --config=release "//backend/services/$n/cmd/server:load" >/dev/null 2>&1 # cached: only loads
    [[ "$TAG" == dev ]] || docker tag "nhabe/$n:dev" "nhabe/$n:$TAG"
  done
fi

failed=0
for n in "${web[@]}"; do
  wait "${pid[$n]}" || { echo "--- $n failed:" >&2; tail -30 "$LOGS/$n" >&2; failed=1; }
done
((failed == 0)) || exit 1

for n in "${go[@]}" "${web[@]}"; do
  echo "nhabe/$n:$TAG $(docker image inspect -f '{{.Size}}' "nhabe/$n:$TAG" | numfmt --to=si)"
  if [[ -n "$REGISTRY" ]]; then
    docker tag "nhabe/$n:$TAG" "$REGISTRY/$n:$TAG" && docker push -q "$REGISTRY/$n:$TAG" >/dev/null
  fi
done
