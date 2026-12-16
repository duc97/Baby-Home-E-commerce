#!/usr/bin/env bash
# One database + two roles per service (docs/database-design.html §1, docs/backend-plan.html §4.1):
#   <svc>_migrator owns the schema and runs migrations; <svc>_app is the runtime role, no DDL.
set -euo pipefail

# A login only where DEV_DB_PASSWORD is set (the dev override sets it; production leaves it empty). Otherwise these roles are groups: the
# only logins are Vault's `v-...` users, members of <svc>_app and <svc>_migrator.
login="NOLOGIN"; [ -z "${DEV_DB_PASSWORD:-}" ] || login="LOGIN PASSWORD '${DEV_DB_PASSWORD}'"
services=(catalog user cart order payment content notification config)

# Idempotent: the Kubernetes pg-init Job (infra/k8s) runs every script here again on each change.
for svc in "${services[@]}"; do
  psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<SQL
DO \$\$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = '${svc}_migrator') THEN CREATE ROLE ${svc}_migrator ${login}; END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = '${svc}_app') THEN CREATE ROLE ${svc}_app ${login}; END IF;
END
\$\$;
SELECT 'CREATE DATABASE "${svc}" OWNER ${svc}_migrator' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = '${svc}') \gexec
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
