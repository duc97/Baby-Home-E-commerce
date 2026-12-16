-- Hand-written: privileges are not schema, so pg-schema-diff never generates them.
-- provider_callbacks is evidence in a dispute (database-design.html §6.1): the runtime role may INSERT, SELECT and
-- UPDATE (processed_at) but never DELETE. Conditional on the role: the throwaway server schema.sh diffs against has none.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'payment_app') THEN
    REVOKE DELETE ON provider_callbacks FROM payment_app;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'payment_app') THEN
    GRANT DELETE ON provider_callbacks TO payment_app;
  END IF;
END
$$;
-- +goose StatementEnd
