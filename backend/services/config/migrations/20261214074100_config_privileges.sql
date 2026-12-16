-- Hand-written: privileges are not schema, so pg-schema-diff never generates them.
-- config_versions is append-only (a version is history and audit): the runtime role may INSERT and SELECT but never UPDATE
-- or DELETE. config_heads is moved by UPDATE and never deleted. Conditional on the role: the throwaway server schema.sh
-- diffs against has none.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'config_app') THEN
    REVOKE UPDATE, DELETE ON config_versions FROM config_app;
    REVOKE DELETE ON config_heads FROM config_app;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'config_app') THEN
    GRANT UPDATE, DELETE ON config_versions TO config_app;
    GRANT DELETE ON config_heads TO config_app;
  END IF;
END
$$;
-- +goose StatementEnd
