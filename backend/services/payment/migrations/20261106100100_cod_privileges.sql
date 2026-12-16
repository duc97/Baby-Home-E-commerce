-- Hand-written: privileges are not schema, so pg-schema-diff never generates them.
-- The COD statements are evidence (database-design.html §6.1) and admin_audit_log is append-only (§1): the runtime role may
-- INSERT and SELECT but never UPDATE or DELETE. ON CONFLICT DO NOTHING needs INSERT only. Conditional on the role: the
-- throwaway server schema.sh diffs against has none.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'payment_app') THEN
    REVOKE UPDATE, DELETE ON cod_settlements, cod_settlement_lines, admin_audit_log FROM payment_app;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'payment_app') THEN
    GRANT UPDATE, DELETE ON cod_settlements, cod_settlement_lines, admin_audit_log TO payment_app;
  END IF;
END
$$;
-- +goose StatementEnd
