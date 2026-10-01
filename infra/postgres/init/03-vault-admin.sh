#!/usr/bin/env bash
# Postgres login Vault uses to create short-lived users (database secrets engine).
# CREATEROLE, not superuser. Since PG16 a CREATEROLE role may only grant roles it holds
# WITH ADMIN OPTION, hence the grants. Vault rotates this password on setup, after which
# only Vault knows it. Idempotent: also applied by hand to clusters created before this file.
set -euo pipefail

password="${DEV_DB_PASSWORD:-dev_only}"
services=(catalog user cart order payment content notification)

grants=""
for svc in "${services[@]}"; do
  grants+="GRANT ${svc}_app, ${svc}_migrator TO vault_admin WITH ADMIN OPTION;"$'\n'
done

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<SQL
DO \$\$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'vault_admin') THEN
    CREATE ROLE vault_admin LOGIN CREATEROLE PASSWORD '${password}';
  END IF;
END
\$\$;
${grants}
SQL
