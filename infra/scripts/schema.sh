#!/usr/bin/env bash
# The `makemigrations` step: diff the desired schema (backend/services/<svc>/schema/*.sql)
# against the state the existing migrations produce, and write a new goose migration.
#   infra/scripts/schema.sh <service> diff <name>
# Uses stripe/pg-schema-diff: emits lock_timeout/statement_timeout per statement and
# CREATE/DROP INDEX CONCURRENTLY for existing tables (docs/backend-plan.html §4.3).
# Always review the generated file — it is a draft, not a verdict.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
INFRA="${ROOT}/infra"
SERVICES=(catalog user cart order payment content notification config)
PG_SCHEMA_DIFF="github.com/stripe/pg-schema-diff/cmd/pg-schema-diff@v1.0.9"
SCRATCH="postgres://postgres:schema_dev@127.0.0.1:5434"

# Run from infra/ (no -f) so COMPOSE_FILE in infra/.env can add docker-compose.zfs.yml.
compose() { (cd "$INFRA" && docker compose --profile tools "$@"); }
usage() { echo "usage: $0 <${SERVICES[*]// /|}> diff <name: [a-z0-9_]+>" >&2; exit 2; }

[[ $# -eq 3 && "$2" == "diff" ]] || usage
svc="$1"
name="$3"
[[ " ${SERVICES[*]} " == *" ${svc} "* ]] || { echo "unknown service: ${svc}" >&2; usage; }
[[ "$name" =~ ^[a-z0-9_]+$ ]] || usage

schema_dir="${ROOT}/backend/services/${svc}/schema"
mig_dir="${ROOT}/backend/services/${svc}/migrations"
[[ -d "$schema_dir" ]] || { echo "missing ${schema_dir} (desired-state .sql files)" >&2; exit 1; }
mkdir -p "$mig_dir"

# Fresh tmpfs server each run: no leftovers from a previous diff, nothing ever dropped.
compose up -d --force-recreate --wait schema-dev >/dev/null
trap 'compose rm -sf schema-dev >/dev/null 2>&1' EXIT
compose exec -T schema-dev createdb -U postgres migrated

# Replay only the Up sections into the scratch DB (not via goose, whose own
# goose_db_version table would otherwise show up in the diff as something to drop).
while IFS= read -r file; do
  awk '/^-- \+goose Up/{on=1; next} /^-- \+goose Down/{on=0} on' "$file" \
    | compose exec -T schema-dev psql -q -v ON_ERROR_STOP=1 -U postgres -d migrated >/dev/null
done < <(find "$mig_dir" -maxdepth 1 -name '*.sql' | sort)

plan() { go run "$PG_SCHEMA_DIFF" plan --temp-db-dsn "${SCRATCH}/postgres?sslmode=disable" "$@"; }
up="$(plan --from-dsn "${SCRATCH}/migrated?sslmode=disable" --to-dir "$schema_dir")"
if ! grep -qvE '^\s*(--.*)?$' <<<"$up"; then
  echo "no schema changes for ${svc}"
  exit 0
fi
# pg-schema-diff cannot always plan the reverse — e.g. it drops a function before the
# generated column that uses it. Then the Down section fails loudly instead of being empty:
# an empty Down would let `goose down` "succeed" without undoing anything.
down_ok=1
if ! down="$(plan --from-dir "$schema_dir" --to-dsn "${SCRATCH}/migrated?sslmode=disable" 2>&1)"; then
  down_ok=0
  reason="$(grep -m1 -E '^Error:' <<<"$down" | cut -c1-300)"
  down="-- NOT GENERATED — pg-schema-diff could not plan the reverse: ${reason}
-- Write the Down statements by hand (dependents first), then delete this block.
DO \$\$ BEGIN RAISE EXCEPTION 'down migration not written yet: see the comment above'; END \$\$;"
fi

out="${mig_dir}/$(date -u +%Y%m%d%H%M%S)_${name}.sql"
{
  # CONCURRENTLY cannot run inside a transaction.
  if grep -q CONCURRENTLY <<<"${up}${down}"; then echo "-- +goose NO TRANSACTION"; fi
  echo "-- +goose Up"
  echo "$up"
  echo
  echo "-- +goose Down"
  echo "$down"
} >"$out"
echo "wrote ${out} — review it before committing"

# pg-schema-diff ignores EXCLUDE constraints entirely: they are neither generated nor
# diffed, so a missing one would never show up. Count them on both sides.
in_schema=$(cat "$schema_dir"/*.sql | grep -ciE '^\s*(CONSTRAINT \S+ )?EXCLUDE ' || true)
in_migrations=$(cat "$mig_dir"/*.sql | grep -ciE 'ADD (CONSTRAINT \S+ )?EXCLUDE ' || true)
if ((in_schema > in_migrations)); then
  echo "WARNING: schema has ${in_schema} EXCLUDE constraint(s), migrations add ${in_migrations}: add the missing ones by hand" >&2
fi
if [[ $down_ok == 0 ]]; then
  echo "WARNING: the Down section could not be generated — write it by hand (see the file)" >&2
  exit 1
fi
