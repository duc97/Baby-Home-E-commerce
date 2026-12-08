-- Hand-written: privileges are not schema, so pg-schema-diff never generates them.
-- A message row is never deleted: it is the record of what was sent about an order (and what was not). Conditional on the
-- role: the throwaway server schema.sh diffs against has no roles.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'notification_app') THEN
    REVOKE DELETE ON notifications FROM notification_app;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'notification_app') THEN
    GRANT DELETE ON notifications TO notification_app;
  END IF;
END
$$;
-- +goose StatementEnd
