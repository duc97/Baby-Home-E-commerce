#!/usr/bin/env bash
# Limits per database (docs/backend-plan.html §4.1). Per DATABASE, not per role: the services log in as short-lived Vault users
# (`v-...` IN ROLE <svc>_app) and neither CONNECTION LIMIT nor ALTER ROLE ... SET is inherited through membership.
#   12 connections = pool 8 + the outbox relay's own + a migrate job + headroom. config gets 6 (its pool is 3: operators' writes only).
#   7 databases x 12 + config 6 + Unleash 6 = 96 stays under the 97
#   that max_connections=100 leaves after the superuser reserve (14 each added up to 104: a limit that could never be reached in practice).
#   60 s is a backstop for runaway work, not the request deadline (the services' contexts are shorter): order.Settle
#   holds a row lock while it calls other services, and a shorter timeout would cut the waiters and the holder.
# Idempotent; run by hand on a cluster created before this file. Not part of 02: the test databases use bigger pools.
set -euo pipefail

services=(catalog user cart order payment content notification config)
for svc in "${services[@]}"; do
  limit=12
  [[ $svc == config ]] && limit=6
  psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<SQL
ALTER DATABASE "${svc}" CONNECTION LIMIT ${limit};
ALTER DATABASE "${svc}" SET statement_timeout = '60s';
ALTER DATABASE "${svc}" SET idle_in_transaction_session_timeout = '60s';
-- Migrations (CREATE INDEX CONCURRENTLY, backfills) may run long: a role setting beats the database's.
ALTER ROLE ${svc}_migrator SET statement_timeout = 0;
SQL
done
