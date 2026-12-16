-- Hand-written: privileges are not schema, so pg-schema-diff never generates them.
-- admin_audit_log is append-only (database-design.html §1): the runtime role may INSERT and SELECT but never UPDATE or
-- DELETE. Conditional on the role: the throwaway server schema.sh diffs against has no roles.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'content_app') THEN
    REVOKE UPDATE, DELETE ON admin_audit_log FROM content_app;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'content_app') THEN
    GRANT UPDATE, DELETE ON admin_audit_log TO content_app;
  END IF;
END
$$;
-- +goose StatementEnd
