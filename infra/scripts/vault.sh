#!/usr/bin/env bash
# Vault (production-like: raft storage, Shamir unseal) for the dev stack.
#   vault.sh status   sealed/unsealed, storage, version — no secrets
#   vault.sh init     ONE TIME: prints unseal keys + root token. Run in your own terminal
#                     (not through an AI session) and store the output somewhere safe.
#   vault.sh unseal   after every Vault restart: asks for unseal keys (hidden input)
#   vault.sh setup    asks for the root token (or uses VAULT_TOKEN); idempotent
#   vault.sh copy-kv  K7 only, before prod's first setup: Compose's secret/* into prod's Vault (SRC_VAULT_TOKEN, VAULT_TOKEN)
#   vault.sh verify   checks the whole chain Vault → Agent → file → service; prints no secrets
set -euo pipefail

INFRA="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SERVICES=(catalog user cart order payment content notification config)
VAULT_IMAGE="hashicorp/vault:2.1.1"

# Run from infra/ (no -f) so COMPOSE_FILE in infra/.env can add docker-compose.zfs.yml.
compose() { (cd "$INFRA" && docker compose "$@"); }
v() { compose exec -T -e VAULT_TOKEN vault vault "$@"; }
# Superuser psql, SQL on stdin.
psql_super() { compose exec -T --user postgres postgres sh -c 'psql -v ON_ERROR_STOP=1 -q -U "$POSTGRES_USER" -d postgres'; }
PG_HOST=postgres
# Kubernetes (infra/k8s/lab.sh): VAULT_K8S_NS names the app namespace; Vault is reached on 127.0.0.1:8200 (a port-forward) and the
# services log in with Kubernetes auth instead of AppRole. The token goes to the container by name, never on a command line.
k8s() { [[ -n "${VAULT_K8S_NS:-}" ]]; }
if k8s; then
  v() { docker run --rm -i --network host -e VAULT_ADDR=http://127.0.0.1:8200 -e VAULT_TOKEN "$VAULT_IMAGE" vault "$@"; }
  psql_super() { kubectl exec -i -n "$VAULT_K8S_NS" "$(kubectl get pod -n "$VAULT_K8S_NS" -o name -l cnpg.io/cluster=pg,cnpg.io/instanceRole=primary)" -c postgres -- psql -v ON_ERROR_STOP=1 -q -d postgres; }
  PG_HOST="postgres.$VAULT_K8S_NS.svc"
fi

write_agent_auth() { # <service> <file name> — value on stdin, never on the command line
  # The image runs as `vault` by default; the fresh volume is root-owned, so write as root.
  docker run --rm -i --user 0:0 -v "nhabe-vault-agent-$1-auth:/auth" --entrypoint sh "$VAULT_IMAGE" -c \
    "cat > /auth/$2 && chown 100:1000 /auth/$2 && chmod 0400 /auth/$2"
}

k8s_role() { # <role = service account> <policies>: what the injector's agent in that pod logs in as (projected token, audience vault)
  v write "auth/kubernetes/role/$1" bound_service_account_names="$1" bound_service_account_namespaces="$VAULT_K8S_NS" audience=vault \
    token_policies="$2" token_ttl=1h token_max_ttl=24h >/dev/null
}

approle() { # <service> <policy>: the AppRole the service's Vault Agent logs in with
  if k8s; then # on Kubernetes the migrate Job has its own account (infra/k8s/apps/base/migrations)
    [[ $1 != envoy && $1 != postgres ]] || return 0 # no such pods there yet (edge K4, backups K5)
    local app="${2//,$1-migrator/}"
    k8s_role "$1" "$app"
    [[ "$app" == "$2" ]] || k8s_role "$1-migrate" "$1-migrator"
    return
  fi
  # Dev: secret_id never expires. Production: short secret_id_ttl + response wrapping.
  v write "auth/approle/role/$1" token_policies="$2" token_ttl=1h token_max_ttl=24h secret_id_ttl=0
  v read -field=role_id "auth/approle/role/$1/role-id" | write_agent_auth "$1" role_id
  v write -f -field=secret_id "auth/approle/role/$1/secret-id" | write_agent_auth "$1" secret_id
  compose up -d --force-recreate "vault-agent-$1" # also creates an agent that never ran
}

unleash_setup() { # creates Unleash's database + role if missing (also on a cluster older than 04-unleash.sh), then
  # hands it its password and token. Idempotent; values come from Vault KV and only ever travel on stdin.
  compose exec -T --user postgres postgres bash /docker-entrypoint-initdb.d/04-unleash.sh
  # The SETs keep the statement out of pg_stat_statements and, if it fails, out of the server log.
  { printf "SET pg_stat_statements.track_utility = off; SET log_min_error_statement = panic;\nALTER ROLE unleash PASSWORD '"; v kv get -field=db_password secret/unleash | tr -d '\n'; printf "';\n"; } |
    compose exec -T --user postgres postgres sh -c 'psql -v ON_ERROR_STOP=1 -q -U "$POSTGRES_USER" -d postgres'
  { printf 'postgres://unleash:'; v kv get -field=db_password secret/unleash | tr -d '\n'; printf '@postgres:5432/unleash?sslmode=disable'; } |
    write_unleash_file database_url
  v kv get -field=client_token secret/unleash-client | tr -d '\n' | write_unleash_file client_token
  v kv get -field=admin_password secret/unleash | tr -d '\n' | write_unleash_file admin_password
}

write_unleash_file() { # <file name> — value on stdin; Unleash reads both files once at start, so restart it after a change
  docker run --rm -i --user 0:0 -v nhabe-unleash-secrets:/s --entrypoint sh "$VAULT_IMAGE" -c "cat > /s/$1 && chmod 0444 /s/$1"
}

setup() {
  if [[ -z "${VAULT_TOKEN:-}" ]]; then
    [[ -t 0 ]] || { echo "VAULT_TOKEN is not set and there is no terminal to ask for it" >&2; exit 1; }
    read -rsp "Root token (input hidden): " VAULT_TOKEN
    echo
    export VAULT_TOKEN
  fi

  k8s || v audit list 2>/dev/null | grep -q '^file/' || v audit enable file file_path=/vault/logs/audit.log # k8s: K4

  v secrets list | grep -q '^database/' || v secrets enable database
  allowed=""
  for svc in "${SERVICES[@]}"; do allowed+="${svc}-app,${svc}-migrator,"; done
  if ! v read database/config/postgres >/dev/null 2>&1; then
    # vault_admin is created without a login (03-vault-admin.sh): give it a random password, on stdin only, hand the same one to Vault
    # and rotate it at once, so that nothing but Vault ever knows it.
    pw=$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')
    printf "SET pg_stat_statements.track_utility = off; SET log_min_error_statement = panic;\nALTER ROLE vault_admin LOGIN PASSWORD '%s';\n" "$pw" |
      psql_super
    printf %s "$pw" | v write database/config/postgres \
      plugin_name=postgresql-database-plugin \
      allowed_roles="${allowed%,}" \
      connection_url="postgresql://{{username}}:{{password}}@$PG_HOST:5432/postgres?sslmode=disable" \
      username=vault_admin password=- \
      password_authentication=scram-sha-256
    v write -f database/rotate-root/postgres
  else
    # A service added after the first setup: the connection exists, so its allowed_roles must follow SERVICES.
    v write database/config/postgres allowed_roles="${allowed%,}" >/dev/null
  fi

  for svc in "${SERVICES[@]}"; do
    v write "database/roles/${svc}-app" db_name=postgres default_ttl=1h max_ttl=24h \
      creation_statements="CREATE ROLE \"{{name}}\" WITH LOGIN PASSWORD '{{password}}' VALID UNTIL '{{expiration}}' IN ROLE ${svc}_app;"
    # SET role makes every object a migration creates belong to <svc>_migrator, not to the
    # short-lived user — otherwise revoking the lease would fail or orphan the tables.
    v write "database/roles/${svc}-migrator" db_name=postgres default_ttl=1h max_ttl=4h \
      creation_statements="CREATE ROLE \"{{name}}\" WITH LOGIN PASSWORD '{{password}}' VALID UNTIL '{{expiration}}' IN ROLE ${svc}_migrator; ALTER ROLE \"{{name}}\" SET role TO ${svc}_migrator; ALTER ROLE \"{{name}}\" SET statement_timeout = 0;"
    for kind in app migrator; do
      printf 'path "database/creds/%s-%s" {\n  capabilities = ["read"]\n}\n' "$svc" "$kind" \
        | v policy write "${svc}-${kind}" -
    done
  done

  # Static secrets (KV v2), written once: running setup again never changes them.
  v secrets list | grep -q '^secret/' || v secrets enable -path=secret kv-v2
  v kv metadata get secret/gateway >/dev/null 2>&1 || v kv put secret/gateway cache_url=redis://cache:6379/0 >/dev/null
  v kv metadata get secret/catalog >/dev/null 2>&1 || v kv put secret/catalog cache_url=redis://cache:6379/0 >/dev/null
  # X-Edge-Secret (B3.6), shared by gateway, storefront and Envoy: 32 random bytes as hex,
  # generated here and passed on stdin so it is never on a command line.
  v kv metadata get secret/edge >/dev/null 2>&1 ||
    head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' | v kv put secret/edge secret=- >/dev/null
  # Unleash (B2.9): its Postgres password and the client token the gateway polls with, generated
  # once. Two paths so that gateway's policy can read the token and not the database password.
  hex() { head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n'; }
  v kv metadata get secret/unleash >/dev/null 2>&1 || printf '{"db_password":"%s","admin_password":"%s"}' "$(hex)" "$(hex)" | v kv put secret/unleash - >/dev/null
  v kv metadata get secret/unleash-client >/dev/null 2>&1 ||
    printf 'default:development.%s' "$(hex)" | v kv put secret/unleash-client client_token=- >/dev/null
  # user (B4.1): the cache URL, the HMAC key of OTP hashes (32 random bytes as hex, on stdin like the
  # edge secret) and the Turnstile secret. Dev holds Cloudflare's public always-pass test value, which
  # user refuses outside dev; production puts the real one here by hand (`vault kv patch secret/user ...`).
  v kv metadata get secret/user >/dev/null 2>&1 ||
    printf '{"cache_url":"redis://cache:6379/0","otp_key":"%s","turnstile_secret":"1x0000000000000000000000000000000AA"}' "$(hex)" | v kv put secret/user - >/dev/null
  # B4.2 keys, each generated once (a field that exists is never touched): the seed that signs access
  # tokens (secret/user, jwt_keys: one hex seed per line, the first signs) and the gateway's own seed
  # for its service tokens (secret/gateway, service_key). Seeds travel on stdin only. The callees get the
  # gateway's PUBLIC key, derived by tools/ed25519pub from the seed on stdin, so they never read a seed.
  kv_has() { v kv get -field="$2" "$1" >/dev/null 2>&1; } # <path> <field>
  kv_has secret/user jwt_keys || hex | v kv patch secret/user jwt_keys=- >/dev/null
  # B4.6b2: the staff tokens' own signing seeds (never the shoppers' ones), same shape, generated once.
  kv_has secret/user admin_jwt_keys || hex | v kv patch secret/user admin_jwt_keys=- >/dev/null
  kv_has secret/gateway service_key || hex | v kv patch secret/gateway service_key=- >/dev/null
  # B4.4: the key of the gateway's CSRF tokens (one hex 32-byte key per line, the first signs), also generated once.
  kv_has secret/gateway csrf_key || hex | v kv patch secret/gateway csrf_key=- >/dev/null
  # cart (B5): its own seed, which signs its service tokens to catalog, generated once.
  kv_has secret/cart service_key || hex | v kv put secret/cart service_key=- >/dev/null
  # order (B6.4): the same, and its public key goes to the services it calls (catalog, user, payment).
  kv_has secret/order service_key || hex | v kv put secret/order service_key=- >/dev/null
  # catalog (B7.5): its own seed, which signs its call to order (CheckPurchase); order trusts its public key.
  kv_has secret/catalog service_key || hex | v kv patch secret/catalog service_key=- >/dev/null
  # The cache's password (backend-plan.html §4.4), generated once. Its agent renders it into redis.conf; the users of the cache carry it in
  # their URL (setup also moves a cluster whose URLs had none). The services read the URL at start: restart them after a first run.
  kv_has secret/cache password || hex | v kv put secret/cache password=- >/dev/null
  cache_url="redis://:$(v kv get -field=password secret/cache)@cache:6379/0"
  for svc in gateway catalog user; do
    [ "$(v kv get -field=cache_url "secret/$svc")" = "$cache_url" ] || printf %s "$cache_url" | v kv patch "secret/$svc" cache_url=- >/dev/null
  done
  gateway_pub="$(v kv get -field=service_key secret/gateway | (cd "$INFRA/../backend" && go run ./tools/ed25519pub))"
  [[ "$gateway_pub" =~ ^[0-9a-f]{64}$ ]] || { echo "could not derive the gateway's public key (is Go installed?)" >&2; exit 1; }
  cart_pub="$(v kv get -field=service_key secret/cart | (cd "$INFRA/../backend" && go run ./tools/ed25519pub))"
  [[ "$cart_pub" =~ ^[0-9a-f]{64}$ ]] || { echo "could not derive cart's public key (is Go installed?)" >&2; exit 1; }
  order_pub="$(v kv get -field=service_key secret/order | (cd "$INFRA/../backend" && go run ./tools/ed25519pub))"
  [[ "$order_pub" =~ ^[0-9a-f]{64}$ ]] || { echo "could not derive order's public key (is Go installed?)" >&2; exit 1; }
  catalog_pub="$(v kv get -field=service_key secret/catalog | (cd "$INFRA/../backend" && go run ./tools/ed25519pub))"
  [[ "$catalog_pub" =~ ^[0-9a-f]{64}$ ]] || { echo "could not derive catalog's public key (is Go installed?)" >&2; exit 1; }
  if [[ "$(v kv get -field=catalog_public_key secret/order 2>/dev/null)" != "$catalog_pub" ]]; then
    printf '%s' "$catalog_pub" | v kv patch secret/order catalog_public_key=- >/dev/null
    echo "order reads its trusted callers once at start: restart it (docker compose restart order) so catalog may call it" >&2
  fi
  v kv metadata get secret/content >/dev/null 2>&1 || printf '%s' "$gateway_pub" | v kv put secret/content gateway_public_key=- >/dev/null
  v kv metadata get secret/config >/dev/null 2>&1 || printf '%s' "$gateway_pub" | v kv put secret/config gateway_public_key=- >/dev/null
  for svc in catalog user cart order content config; do
    [[ "$(v kv get -field=gateway_public_key "secret/$svc" 2>/dev/null)" == "$gateway_pub" ]] ||
      printf '%s' "$gateway_pub" | v kv patch "secret/$svc" gateway_public_key=- >/dev/null
  done
  if [[ "$(v kv get -field=cart_public_key secret/catalog 2>/dev/null)" != "$cart_pub" ]]; then
    printf '%s' "$cart_pub" | v kv patch secret/catalog cart_public_key=- >/dev/null
    echo "catalog reads its trusted callers once at start: restart it (docker compose restart catalog) so cart may call it" >&2
  fi
  # notification (B8.2): its own seed, which signs its service tokens to order and user; they trust its public key.
  kv_has secret/notification service_key || hex | v kv put secret/notification service_key=- >/dev/null
  notification_pub="$(v kv get -field=service_key secret/notification | (cd "$INFRA/../backend" && go run ./tools/ed25519pub))"
  [[ "$notification_pub" =~ ^[0-9a-f]{64}$ ]] || { echo "could not derive notification's public key (is Go installed?)" >&2; exit 1; }
  for svc in order user; do
    if [[ "$(v kv get -field=notification_public_key "secret/$svc" 2>/dev/null)" != "$notification_pub" ]]; then
      printf '%s' "$notification_pub" | v kv patch "secret/$svc" notification_public_key=- >/dev/null
      echo "$svc reads its trusted callers once at start: restart it (docker compose restart $svc) so notification may call it" >&2
    fi
  done
  # pgBackRest repo2 (B9.2): the passphrase of the encrypted off-machine repository, generated once and printed nowhere. KEEP AN
  # OFFLINE COPY (`vault kv get -field=cipher_pass secret/pgbackrest`, with your root token): without it repo2 cannot be read.
  kv_has secret/pgbackrest cipher_pass || hex | v kv put secret/pgbackrest cipher_pass=- >/dev/null
  v kv metadata get secret/payment >/dev/null 2>&1 || printf '%s' "$order_pub" | v kv put secret/payment order_public_key=- >/dev/null
  for svc in catalog user payment; do
    if [[ "$(v kv get -field=order_public_key "secret/$svc" 2>/dev/null)" != "$order_pub" ]]; then
      printf '%s' "$order_pub" | v kv patch "secret/$svc" order_public_key=- >/dev/null
      echo "$svc reads its trusted callers once at start: restart it (docker compose restart $svc) so order may call it" >&2
    fi
  done
  # tracking (B8.6): the HMAC key behind every user code in Kafka, generated once and printed nowhere. Never regenerate it while the
  # AI side holds data (a new key gives every person a new code); the gateway's analyticsId (B8.4) reads the same value.
  kv_has secret/tracking pseudonym_key || hex | v kv put secret/tracking pseudonym_key=- >/dev/null
  k8s || unleash_setup # k8s: CNPG makes Unleash's database login, pg-init runs 04-unleash.sh, its agent renders the rest
  printf 'path "secret/data/%s" {\n  capabilities = ["read"]\n}\n' gateway edge unleash-client | v policy write gateway-app -
  printf 'path "secret/data/edge" {\n  capabilities = ["read"]\n}\n' | v policy write edge-kv -
  printf 'path "secret/data/cache" {\n  capabilities = ["read"]\n}\n' | v policy write cache-kv -
  printf 'path "secret/data/catalog" {\n  capabilities = ["read"]\n}\n' | v policy write catalog-kv -
  printf 'path "secret/data/user" {\n  capabilities = ["read"]\n}\n' | v policy write user-kv -
  printf 'path "secret/data/cart" {\n  capabilities = ["read"]\n}\n' | v policy write cart-kv -
  printf 'path "secret/data/order" {\n  capabilities = ["read"]\n}\n' | v policy write order-kv -
  printf 'path "secret/data/payment" {\n  capabilities = ["read"]\n}\n' | v policy write payment-kv -
  printf 'path "secret/data/pgbackrest" {\n  capabilities = ["read"]\n}\n' | v policy write pgbackrest-kv -
  printf 'path "secret/data/content" {\n  capabilities = ["read"]\n}\n' | v policy write content-kv -
  printf 'path "secret/data/config" {\n  capabilities = ["read"]\n}\n' | v policy write config-kv -
  printf 'path "secret/data/notification" {\n  capabilities = ["read"]\n}\n' | v policy write notification-kv -
  printf 'path "secret/data/tracking" {\n  capabilities = ["read"]\n}\n' | v policy write tracking-kv -

  if k8s; then # Vault checks the projected tokens with its own account (the chart's auth-delegator binding)
    v auth list | grep -q '^kubernetes/' || v auth enable kubernetes
    v write auth/kubernetes/config kubernetes_host=https://kubernetes.default.svc >/dev/null
    printf 'path "secret/data/%s" {\n  capabilities = ["read"]\n}\n' unleash unleash-client | v policy write unleash-kv -
    k8s_role storefront edge-kv # Compose hands the storefront the edge secret through Envoy's agent
    k8s_role unleash unleash-kv
    if [[ $VAULT_K8S_NS == nhabe-prod ]]; then # clusters/prod/vault-backup.yaml snapshots prod's Vault only
      printf 'path "sys/storage/raft/snapshot" {\n  capabilities = ["read"]\n}\n' | v policy write vault-backup -
      v write auth/kubernetes/role/vault-backup bound_service_account_names=vault-backup bound_service_account_namespaces=vault \
        audience=vault token_policies=vault-backup token_ttl=10m >/dev/null
    fi
    # Envoy Gateway's proxies take the edge secret from a Secret (edge/base), read at start: a new value restarts them (the PDB
    # keeps one serving). The first line only, as Compose's Envoy does: rotation lists the new one first.
    # Each environment's Vault owns its own: edge-secret-staging is the one staging's routes send.
    edge_name=edge-secret; [[ $VAULT_K8S_NS != nhabe-staging ]] || edge_name=edge-secret-staging
    edge=$(v kv get -field=secret secret/edge | head -1) # fails here, before an empty Secret could be applied
    old=$(kubectl get secret "$edge_name" -n envoy-gateway-system -o jsonpath='{.data.secret}' 2>/dev/null | base64 -d) || true
    printf %s "$edge" | kubectl create secret generic "$edge_name" -n envoy-gateway-system \
      --from-file=secret=/dev/stdin --dry-run=client -o yaml | kubectl apply --server-side -f - >/dev/null
    [[ $old == "$edge" ]] || kubectl -n envoy-gateway-system rollout restart deploy -l app.kubernetes.io/component=proxy >/dev/null
  else
    v auth list | grep -q '^approle/' || v auth enable approle
  fi
  approle catalog catalog-app,catalog-kv,catalog-migrator
  approle gateway gateway-app
  approle envoy edge-kv
  approle cache cache-kv
  approle user user-app,user-kv,user-migrator
  approle cart cart-app,cart-kv,cart-migrator
  approle order order-app,order-kv,order-migrator
  approle payment payment-app,payment-kv,payment-migrator
  approle postgres pgbackrest-kv
  approle content content-app,content-kv,content-migrator
  approle notification notification-app,notification-kv,notification-migrator
  approle config config-app,config-kv,config-migrator
  approle tracking tracking-kv

  k8s || compose up -d unleash # starts it (first time) with the files above; an existing one keeps running
  echo "setup done. Production practice: revoke the root token now (vault token revoke -self)"
  echo "and regenerate one from the unseal keys only when needed (vault operator generate-root)."
}

verify() {
  local pg=(compose exec -T --user postgres postgres psql -U "${POSTGRES_USER:-nhabe}" -d postgres -tA)
  status
  echo "--- agent"
  compose logs --since 2h vault-agent-catalog vault-agent-gateway vault-agent-user vault-agent-cart vault-agent-order vault-agent-payment vault-agent-content vault-agent-config vault-agent-notification vault-agent-tracking vault-agent-cache vault-agent-postgres vault-agent-envoy 2>&1 | grep -iE "rendered|error" | tail -6
  echo "--- gateway's files (sizes only: the edge secret and the service key are 64 bytes)"
  compose exec -T vault-agent-gateway sh -c 'wc -c /vault/file/cache_url /vault/file/edge_secret /vault/file/service_key /vault/file/csrf_key' || true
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

copy_kv() { # Compose's KV secrets into prod's Vault before its first setup (k8s-plan K7): the restored data needs the same JWT,
  # OTP and CSRF keys, tracking's pseudonym key, Unleash's client token. Not secret/edge: the cluster's edge keeps its own.
  [[ ${VAULT_K8S_NS:-} == nhabe-prod ]] || { echo "copy-kv: VAULT_K8S_NS=nhabe-prod only (staging never gets prod's secrets)" >&2; exit 2; }
  : "${SRC_VAULT_TOKEN:?Compose Vault token}" "${VAULT_TOKEN:?prod Vault token}"
  src() { (export VAULT_TOKEN=$SRC_VAULT_TOKEN; cd "$INFRA" && docker compose exec -T -e VAULT_TOKEN vault vault "$@"); }
  v secrets list | grep -q '^secret/' || v secrets enable -path=secret kv-v2
  local paths; paths=$(src kv list -format=json secret/ | jq -r '.[]') # a failed list stops here, never copies nothing silently
  [[ -n $paths ]] || { echo "copy-kv: Compose's Vault lists no secret/*" >&2; exit 1; }
  for p in $paths; do
    [[ $p != */ ]] || { echo "copy-kv: nested path secret/$p is not handled" >&2; exit 1; }
    [[ $p != edge ]] || continue
    src kv get -format=json "secret/$p" | jq '.data.data' | v kv put "secret/$p" - >/dev/null
    echo "secret/$p copied"
  done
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
  copy-kv) copy_kv ;;
  verify) verify ;;
  *) echo "usage: $0 status | init | unseal | setup | copy-kv | verify" >&2; exit 2 ;;
esac
