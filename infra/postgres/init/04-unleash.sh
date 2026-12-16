#!/usr/bin/env bash
# Database + role for Unleash (docs/backend-steps.html B2.9). Unleash is infrastructure, not a
# domain service: it runs its own migrations, so it gets ONE role that owns its database, not
# the <svc>_migrator/<svc>_app pair. The role has no password here: vault.sh setup sets it
# from Vault. Idempotent: also run by hand on clusters created before this file
# (vault.sh setup does it).
set -euo pipefail

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<'SQL'
DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'unleash') THEN
    CREATE ROLE unleash LOGIN;
  END IF;
END
$$;
ALTER ROLE unleash CONNECTION LIMIT 6; -- Unleash's pool is 4 (DATABASE_POOL_MAX), plus headroom for a restart
ALTER ROLE unleash SET statement_timeout = '30s';
ALTER ROLE unleash SET idle_in_transaction_session_timeout = '60s';
SELECT 'CREATE DATABASE unleash OWNER unleash' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'unleash') \gexec
REVOKE CONNECT, TEMPORARY ON DATABASE unleash FROM PUBLIC;
SQL

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname unleash <<'SQL'
REVOKE ALL ON SCHEMA public FROM PUBLIC;
SQL
