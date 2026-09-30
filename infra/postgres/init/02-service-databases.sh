#!/usr/bin/env bash
# One database + two roles per service (docs/database-design.md §1, docs/backend-plan.md §4.1):
#   <svc>_migrator owns the schema and runs migrations; <svc>_app is the runtime role, no DDL.
set -euo pipefail

password="${DEV_DB_PASSWORD:-dev_only}"
services=(catalog user cart order payment content notification)

for svc in "${services[@]}"; do
  psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<SQL
CREATE ROLE ${svc}_migrator LOGIN PASSWORD '${password}';
CREATE ROLE ${svc}_app LOGIN PASSWORD '${password}';
CREATE DATABASE "${svc}" OWNER ${svc}_migrator;
REVOKE CONNECT, TEMPORARY ON DATABASE "${svc}" FROM PUBLIC;
GRANT CONNECT ON DATABASE "${svc}" TO ${svc}_migrator, ${svc}_app;
SQL

  psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$svc" <<SQL
ALTER SCHEMA public OWNER TO ${svc}_migrator;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO ${svc}_app;
ALTER DEFAULT PRIVILEGES FOR ROLE ${svc}_migrator IN SCHEMA public
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO ${svc}_app;
ALTER DEFAULT PRIVILEGES FOR ROLE ${svc}_migrator IN SCHEMA public
  GRANT USAGE, SELECT ON SEQUENCES TO ${svc}_app;
SQL
done
