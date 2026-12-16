-- Hand-written: privileges are not schema, so pg-schema-diff never generates them.
-- A device credential is never changed or deleted: the runtime role may INSERT, SELECT and set revoked_at (the revocation)
-- and nothing else. Conditional on the role: the throwaway server schema.sh diffs against has none.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'config_app') THEN
    REVOKE UPDATE, DELETE ON config_devices FROM config_app;
    GRANT UPDATE (revoked_at) ON config_devices TO config_app;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'config_app') THEN
    REVOKE UPDATE (revoked_at) ON config_devices FROM config_app;
    GRANT UPDATE, DELETE ON config_devices TO config_app;
  END IF;
END
$$;
-- +goose StatementEnd
