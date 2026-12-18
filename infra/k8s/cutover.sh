#!/usr/bin/env bash
# Postgres from Compose into a cluster's CNPG (k8s-plan K7, README "Cutover"). Run on the Compose machine, kubectl pointed at the
# cluster, Envoy in maintenance: cutover.sh nhabe-staging (the drill) | nhabe-prod.
# Refuses while a NATS consumer or an outbox still holds an event, restores each database in one transaction (owners and grants
# kept: the group roles exist on both sides, made by infra/postgres/init), then compares every table's row count and content hash.
set -euo pipefail
ns=${1:?usage: cutover.sh <namespace>}
dbs=(catalog user cart order payment content notification config unleash)
infra=$(cd "$(dirname "$0")/.." && pwd)
env=$( (cd "$infra" && docker compose --profile apps config --format json) | jq -r '.services.catalog["environment"].CATALOG_ENV')
case $ns:$env in # staging never gets customer data; prod never gets the dev seeds
  nhabe-staging:dev | nhabe-prod:prod) ;;
  *) echo "cutover.sh: $ns is not restored from a Compose with ENV=$env (staging: a dev one; prod: production's)" >&2; exit 2 ;;
esac
src() { (cd "$infra" && docker compose exec -T --user postgres postgres "$@"); } # local socket: no password anywhere
primary=$(kubectl get pod -n "$ns" -o name -l cnpg.io/cluster=pg,cnpg.io/instanceRole=primary)
dst() { kubectl exec -i -n "$ns" "$primary" -c postgres -- "$@"; }
sql() { "$1" sh -c 'psql -XAtq -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-postgres}" -d "$0"' "$2"; } # sql src|dst <db>, SQL on stdin

pending=$( (cd "$infra" && docker compose exec -T nats wget -qO- 'http://127.0.0.1:8222/jsz?consumers=1') |
  jq '[.account_details[]?.stream_detail[]?.consumer_detail[]? | .num_pending + .num_ack_pending] | add // 0')
[[ $pending == 0 ]] || { echo "NATS: $pending events not handled yet: start the app services until it is 0" >&2; exit 1; }
for db in "${dbs[@]}"; do
  unsent=$(sql src "$db" <<<"SELECT (xpath('/row/n/text()', query_to_xml('SELECT count(*) AS n FROM outbox WHERE sent_at IS NULL',
    false, true, '')))[1] WHERE to_regclass('outbox') IS NOT NULL")
  [[ ${unsent:-0} == 0 ]] || { echo "$db: $unsent outbox events not sent yet: wait for the relay" >&2; exit 1; }
done

for db in "${dbs[@]}"; do # --clean: Unleash may already have made its tables in the new database
  src pg_dump -Fc -d "$db" | dst pg_restore -d "$db" --clean --if-exists --single-transaction
  echo "$db: restored"
done

# Row count + an order-free hash of every row as text, per table; UTC so timestamptz prints the same on both sides.
cmp="SET TimeZone = 'UTC'; SELECT c.relname || ' ' || (xpath('/row/n/text()', q))[1] || ' ' || (xpath('/row/h/text()', q))[1]
  FROM pg_class c JOIN pg_namespace s ON s.oid = c.relnamespace, query_to_xml(format('SELECT count(*) AS n,
  coalesce(sum(hashtextextended(t::text, 0)::numeric), 0) AS h FROM %I.%I t', s.nspname, c.relname), false, true, '') q
  WHERE s.nspname = 'public' AND c.relkind IN ('r', 'p') ORDER BY c.relname COLLATE \"C\""
bad=0
for db in "${dbs[@]}"; do
  a=$(sql src "$db" <<<"$cmp"); b=$(sql dst "$db" <<<"$cmp") # assignments: a failed query stops the script, never reads as "same"
  if [[ $a == "$b" ]]; then echo "$db: same"; else echo "$db: DIFFERENT" >&2; bad=1; fi
done
exit "$bad"
