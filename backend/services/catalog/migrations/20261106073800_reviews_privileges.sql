-- Hand-written: privileges are not schema, so pg-schema-diff never generates them.
-- Reviews are never deleted, and only what moderation and the account's deletion change can be updated: the status and the
-- publication time, and the author (user_id, display_name). The rating and the text never change after they are written.
-- Conditional on the role: the throwaway server schema.sh diffs against has no roles.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'catalog_app') THEN
    REVOKE DELETE ON reviews FROM catalog_app;
    REVOKE UPDATE ON reviews FROM catalog_app;
    GRANT UPDATE (status, published_at, user_id, display_name) ON reviews TO catalog_app;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'catalog_app') THEN
    GRANT UPDATE, DELETE ON reviews TO catalog_app;
  END IF;
END
$$;
-- +goose StatementEnd
