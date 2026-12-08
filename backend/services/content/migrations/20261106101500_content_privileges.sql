-- Hand-written: privileges are not schema, so pg-schema-diff never generates them.
-- An article is archived, never deleted. Only the join rows go away: an article loses a tag, and a slug that comes back
-- leaves the history. Conditional on the role: the throwaway server schema.sh diffs against has none.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'content_app') THEN
    REVOKE DELETE ON authors, articles, article_translations, tags FROM content_app;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'content_app') THEN
    GRANT DELETE ON authors, articles, article_translations, tags TO content_app;
  END IF;
END
$$;
-- +goose StatementEnd
