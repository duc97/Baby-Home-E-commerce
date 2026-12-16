#!/usr/bin/env bash
# Brings the whole dev stack up, from images to sample data, once Vault is ready.
#
# Before it, in your own terminal (they handle unseal keys and the root token):
#   infra/scripts/vault.sh init      # first time on a fresh stack only
#   infra/scripts/vault.sh unseal    # after every Vault restart
#   infra/scripts/vault.sh setup     # idempotent; first time and after a change to it
#
# Then: infra/scripts/dev-up.sh [--no-build] [--no-seed]
#   builds the 8 service images (Bazel) and the storefront image, starts the `apps` profile, checks
#   the Vault chain, and loads the dev seeds (catalog, provinces + sample shoppers, articles). Every
#   step is safe to repeat.
set -euo pipefail

INFRA="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ROOT="$(dirname "$INFRA")"
SERVICES=(catalog gateway user cart order payment content notification config)
DB_PASSWORD="${DEV_DB_PASSWORD:-dev_only}"
BAZELISK="$(command -v bazelisk || echo "$HOME/go/bin/bazelisk")"
build=1 seed=1
for a in "$@"; do
  case "$a" in
    --no-build) build=0 ;;
    --no-seed) seed=0 ;;
    *) echo "usage: $0 [--no-build] [--no-seed]" >&2; exit 2 ;;
  esac
done

compose() { (cd "$INFRA" && docker compose "$@"); }

if ! compose exec -T vault vault status >/dev/null 2>&1; then # exit 2 = sealed, 1 = not reachable
  echo "Vault is sealed or not running: run infra/scripts/vault.sh unseal (and setup) first." >&2
  exit 1
fi

if ((build)); then
  for s in "${SERVICES[@]}"; do
    echo "== image $s"
    (cd "$ROOT" && "$BAZELISK" run --config=release "//backend/services/$s/cmd/server:load")
  done
  if [[ -f "$ROOT/apps/storefront/Dockerfile" ]]; then
    echo "== image storefront"
    # Cloudflare's public always-pass test site key: pairs with the dev turnstile_secret in Vault.
    docker build --build-arg NEXT_PUBLIC_TURNSTILE_SITE_KEY=1x00000000000000000000AA -t nhabe/storefront:dev -f "$ROOT/apps/storefront/Dockerfile" "$ROOT"
  fi
  if [[ -f "$ROOT/apps/admin/Dockerfile" ]]; then
    echo "== image admin"
    docker build -t nhabe/admin:dev -f "$ROOT/apps/admin/Dockerfile" "$ROOT"
  fi
fi

echo "== start"
compose --profile apps up -d
"$INFRA/scripts/vault.sh" verify || echo "vault.sh verify reported a problem (see above)" >&2

if ((seed)); then
  echo "== seed"
  url() { echo "postgres://$1_app:$DB_PASSWORD@127.0.0.1:5432/$1?sslmode=disable"; }
  cd "$ROOT/backend"
  CATALOG_SEED_DATABASE_URL="$(url catalog)" go run ./tools/catalogseed
  USER_SEED_DATABASE_URL="$(url user)" go run ./tools/userseed -count 20
  CONTENT_SEED_DATABASE_URL="$(url content)" go run ./tools/contentseed
fi

echo "== done"
compose --profile apps ps --format '{{.Service}}\t{{.Status}}'
