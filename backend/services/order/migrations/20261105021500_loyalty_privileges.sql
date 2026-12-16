-- Hand-written: privileges are not schema, so pg-schema-diff never generates them.
-- loyalty_ledger is append-only (database-design.html §1): the runtime role may INSERT and SELECT, and DELETE
-- only because an account's deletion removes its points (§10), but never UPDATE. Conditional on the role: the
-- throwaway server schema.sh diffs against has no roles.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'order_app') THEN
    REVOKE UPDATE ON loyalty_ledger FROM order_app;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'order_app') THEN
    GRANT UPDATE ON loyalty_ledger TO order_app;
  END IF;
END
$$;
-- +goose StatementEnd
