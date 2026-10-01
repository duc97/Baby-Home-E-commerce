#!/usr/bin/env bash
# Vault (production-like: raft storage, Shamir unseal) for the dev stack.
#   vault.sh status   sealed/unsealed, storage, version — no secrets
#   vault.sh init     ONE TIME: prints unseal keys + root token. Run in your own terminal
#                     (not through an AI session) and store the output somewhere safe.
#   vault.sh unseal   after every Vault restart: asks for unseal keys (hidden input)
#   vault.sh setup    asks for the root token (or uses VAULT_TOKEN); idempotent
#   vault.sh verify   checks the whole chain Vault → Agent → file → Postgres; prints no secrets
set -euo pipefail

INFRA="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SERVICES=(catalog user cart order payment content notification)
AGENT_AUTH_VOLUME="nhabe-vault-agent-catalog-auth"
VAULT_IMAGE="hashicorp/vault:2.1.1"

# Run from infra/ (no -f) so COMPOSE_FILE in infra/.env can add docker-compose.zfs.yml.
compose() { (cd "$INFRA" && docker compose "$@"); }
v() { compose exec -T -e VAULT_TOKEN vault vault "$@"; }

write_agent_auth() { # <file name> — value on stdin, never on the command line
  # The image runs as `vault` by default; the fresh volume is root-owned, so write as root.
  docker run --rm -i --user 0:0 -v "${AGENT_AUTH_VOLUME}:/auth" --entrypoint sh "$VAULT_IMAGE" -c \
    "cat > /auth/$1 && chown 100:1000 /auth/$1 && chmod 0400 /auth/$1"
}

setup() {
  if [[ -z "${VAULT_TOKEN:-}" ]]; then
    [[ -t 0 ]] || { echo "VAULT_TOKEN is not set and there is no terminal to ask for it" >&2; exit 1; }
    read -rsp "Root token (input hidden): " VAULT_TOKEN
    echo
    export VAULT_TOKEN
  fi

  v audit list 2>/dev/null | grep -q '^file/' || v audit enable file file_path=/vault/logs/audit.log

  v secrets list | grep -q '^database/' || v secrets enable database
  allowed=""
  for svc in "${SERVICES[@]}"; do allowed+="${svc}-app,${svc}-migrator,"; done
  if ! v read database/config/postgres >/dev/null 2>&1; then
    v write database/config/postgres \
      plugin_name=postgresql-database-plugin \
      allowed_roles="${allowed%,}" \
      connection_url='postgresql://{{username}}:{{password}}@postgres:5432/postgres?sslmode=disable' \
      username=vault_admin password="${DEV_DB_PASSWORD:-dev_only}" \
      password_authentication=scram-sha-256
    # From here on only Vault knows vault_admin's password.
    v write -f database/rotate-root/postgres
  fi

  for svc in "${SERVICES[@]}"; do
    v write "database/roles/${svc}-app" db_name=postgres default_ttl=1h max_ttl=24h \
      creation_statements="CREATE ROLE \"{{name}}\" WITH LOGIN PASSWORD '{{password}}' VALID UNTIL '{{expiration}}' IN ROLE ${svc}_app;"
    # SET role makes every object a migration creates belong to <svc>_migrator, not to the
    # short-lived user — otherwise revoking the lease would fail or orphan the tables.
    v write "database/roles/${svc}-migrator" db_name=postgres default_ttl=1h max_ttl=4h \
      creation_statements="CREATE ROLE \"{{name}}\" WITH LOGIN PASSWORD '{{password}}' VALID UNTIL '{{expiration}}' IN ROLE ${svc}_migrator; ALTER ROLE \"{{name}}\" SET role TO ${svc}_migrator;"
    for kind in app migrator; do
      printf 'path "database/creds/%s-%s" {\n  capabilities = ["read"]\n}\n' "$svc" "$kind" \
        | v policy write "${svc}-${kind}" -
    done
  done

  v auth list | grep -q '^approle/' || v auth enable approle
  # Dev: secret_id never expires. Production: short secret_id_ttl + response wrapping.
  v write auth/approle/role/catalog token_policies=catalog-app token_ttl=1h token_max_ttl=24h secret_id_ttl=0
  v read -field=role_id auth/approle/role/catalog/role-id | write_agent_auth role_id
  v write -f -field=secret_id auth/approle/role/catalog/secret-id | write_agent_auth secret_id
  compose restart vault-agent-catalog

  echo "setup done. Production practice: revoke the root token now (vault token revoke -self)"
  echo "and regenerate one from the unseal keys only when needed (vault operator generate-root)."
}

verify() {
  local pg=(compose exec -T postgres psql -U "${POSTGRES_USER:-nhabe}" -d postgres -tA)
  status
  echo "--- agent"
  compose logs --since 2h vault-agent-catalog 2>&1 | grep -iE "rendered|error" | tail -3
  echo "--- short-lived Postgres users issued by Vault (name, expires, member of)"
  "${pg[@]}" -c "SELECT r.rolname, r.rolvaliduntil, string_agg(g.rolname, ',')
                 FROM pg_roles r JOIN pg_auth_members m ON m.member = r.oid JOIN pg_roles g ON g.oid = m.roleid
                 WHERE r.rolname LIKE 'v-%' GROUP BY 1, 2 ORDER BY 2"
  local as_catalog=(compose --profile tools run --rm -T vault-verify-catalog -tAc)
  echo "--- catalog connects with the rendered credential"
  "${as_catalog[@]}" "SELECT current_user, current_database()" 2>&1 | grep -v Container
  echo "--- runtime credential has no DDL (expect: permission denied)"
  "${as_catalog[@]}" "CREATE TABLE ddl_probe (id int)" 2>&1 | grep -E "ERROR|FATAL" || true
  echo "--- and cannot reach another service's database (expect: permission denied)"
  "${as_catalog[@]}" '\c cart' 2>&1 | grep -E "ERROR|FATAL" || true
  # Over the Docker network on purpose: inside the postgres container, 127.0.0.1 is `trust`
  # (image default pg_hba), so a password check there proves nothing.
  echo "--- vault_admin's initial password no longer works (expect: authentication failed)"
  docker run --rm --network nhabe-dev -e PGPASSWORD="${DEV_DB_PASSWORD:-dev_only}" postgres:17 \
    psql -h postgres -U vault_admin -d postgres -tAc "SELECT 1" 2>&1 | grep -E "FATAL|^1$" || true
}

status() {
  compose exec -T vault vault status 2>&1 | grep -E "Initialized|Sealed|Storage Type|Version" || true
}

case "${1:-}" in
  status) status ;;
  init) compose exec vault vault operator init ;;
  unseal)
    until compose exec -T vault vault status >/dev/null 2>&1; do
      compose exec vault vault operator unseal
    done
    echo "unsealed"
    ;;
  setup) setup ;;
  verify) verify ;;
  *) echo "usage: $0 status | init | unseal | setup | verify" >&2; exit 2 ;;
esac
