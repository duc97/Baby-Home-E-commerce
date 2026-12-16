#!/usr/bin/env bash
# Dev-only goose runner: infra/scripts/migrate.sh <service> <goose command...>
#   e.g. migrate.sh catalog up | down | status | create add_brands sql
# Production runs each service's own cmd/migrate binary instead (docs/backend-plan.html §4.3).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SERVICES=(catalog user cart order payment content notification config)
# Pinned here, not as a `tool` in backend/go.mod: the goose CLI drags ~66 drivers (MySQL,
# ClickHouse, Azure...) into the module graph every service shares.
GOOSE="github.com/pressly/goose/v3/cmd/goose@v3.28.0"
GOOSE_TAGS="no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb"

usage() {
  echo "usage: $0 <${SERVICES[*]// /|}> <goose command...>" >&2
  exit 2
}

[[ $# -ge 2 ]] || usage
svc="$1"
shift
[[ " ${SERVICES[*]} " == *" ${svc} "* ]] || { echo "unknown service: ${svc}" >&2; usage; }

dir="${ROOT}/backend/services/${svc}/migrations"
mkdir -p "$dir"

override_var="${svc^^}_MIGRATE_DB_URL"
dsn="${!override_var:-postgres://${svc}_migrator:${DEV_DB_PASSWORD:-dev_only}@127.0.0.1:5432/${svc}?sslmode=disable}"

exec go run -tags "$GOOSE_TAGS" "$GOOSE" -dir "$dir" postgres "$dsn" "$@"
