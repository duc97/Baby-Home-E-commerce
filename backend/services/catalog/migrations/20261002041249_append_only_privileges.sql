-- Hand-written: privileges are not schema, so pg-schema-diff never generates them.
-- Append-only tables (database-design.html §1): the runtime role may INSERT and SELECT but
-- never UPDATE or DELETE, so "append-only" is guaranteed by the database, not by
-- convention. Vault's short-lived users inherit catalog_app, so they are covered too.
-- New append-only tables need the same REVOKE in their own migration.
-- Conditional on the role: the throwaway server schema.sh diffs against has no roles.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'catalog_app') THEN
    REVOKE UPDATE, DELETE ON inventory_movements, sku_price_history, admin_audit_log FROM catalog_app;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'catalog_app') THEN
    GRANT UPDATE, DELETE ON inventory_movements, sku_price_history, admin_audit_log TO catalog_app;
  END IF;
END
$$;
-- +goose StatementEnd
