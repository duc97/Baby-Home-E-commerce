-- Hand-written: privileges are not schema, so pg-schema-diff never generates them.
-- user_consents is append-only for user_app (previous migration), yet user_consents.user_id is
-- ON DELETE CASCADE and referential actions run with the table owner's rights: deleting a user
-- as user_app erased that user's consent evidence. Accounts are closed by status = 'DELETED' and
-- a scrub (database-design.html section 10), never by deleting the row, so the runtime role gets no
-- DELETE on users. A future erasure job that must remove a row needs its own role.
-- Conditional on the role: the throwaway server schema.sh diffs against has no roles.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'user_app') THEN
    REVOKE DELETE ON users FROM user_app;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'user_app') THEN
    GRANT DELETE ON users TO user_app;
  END IF;
END
$$;
-- +goose StatementEnd
