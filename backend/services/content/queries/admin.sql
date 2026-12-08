-- Staff writes to authors, tags and articles (B8.1 PR2). A write that sets an article slug takes the slug lock first
-- (AdvisoryXactLock), then BumpArticle, which is the article's row lock, the version check and the bump in one statement
-- (repository/admin.go).

-- name: AdvisoryXactLock :exec
SELECT pg_advisory_xact_lock(sqlc.arg(key)::bigint);

-- name: InsertAuthor :exec
INSERT INTO authors (id, name, role) VALUES (sqlc.arg(id), sqlc.arg(name), sqlc.arg(role));

-- name: ListAuthors :many
SELECT id, name, role FROM authors ORDER BY name, id LIMIT 500;

-- name: InsertTag :exec
INSERT INTO tags (id, slug, names) VALUES (sqlc.arg(id), sqlc.arg(slug), sqlc.arg(names));

-- name: ListTags :many
SELECT id, slug, names FROM tags ORDER BY slug LIMIT 500;

-- name: InsertArticle :exec
INSERT INTO articles (id, author_id, read_minutes) VALUES (sqlc.arg(id), sqlc.arg(author_id), sqlc.arg(read_minutes)::int);

-- 0 rows: the article is gone or the version is not the one the editor read (told apart by ArticleExists). The columns
-- returned are the ones the bump leaves alone: the article as it was before the change.
-- name: BumpArticle :one
UPDATE articles SET version = version + 1, updated_at = now()
WHERE id = sqlc.arg(id) AND version = sqlc.arg(version)
RETURNING status, author_id, read_minutes;

-- name: ArticleExists :one
SELECT EXISTS (SELECT 1 FROM articles WHERE id = sqlc.arg(id))::bool;

-- name: UpdateArticleFields :exec
UPDATE articles SET author_id = COALESCE(sqlc.narg(author_id), author_id), read_minutes = COALESCE(sqlc.narg(read_minutes)::int, read_minutes)
WHERE id = sqlc.arg(id);

-- published_at is set by the first publication and kept after.
-- name: SetArticleStatus :exec
UPDATE articles SET status = sqlc.arg(status)::text, published_at = CASE WHEN sqlc.arg(status)::text = 'PUBLISHED' THEN COALESCE(published_at, now()) ELSE published_at END
WHERE id = sqlc.arg(id);

-- A slug is taken when another article holds it in any locale, now or in its history, whatever the status: the
-- storefront resolves a slug across locales (ResolveArticleSlug).
-- name: SlugTakenByOther :one
SELECT (EXISTS (SELECT 1 FROM article_translations t WHERE t.slug = sqlc.arg(slug) AND t.article_id <> sqlc.arg(article_id))
    OR EXISTS (SELECT 1 FROM article_slug_history h WHERE h.old_slug = sqlc.arg(slug) AND h.article_id <> sqlc.arg(article_id)))::bool;

-- name: TranslationSlug :one
SELECT slug FROM article_translations WHERE article_id = sqlc.arg(article_id) AND locale = sqlc.arg(locale);

-- name: UpsertTranslation :exec
INSERT INTO article_translations (article_id, locale, title, slug, excerpt, body)
VALUES (sqlc.arg(article_id), sqlc.arg(locale), sqlc.arg(title), sqlc.arg(slug), sqlc.arg(excerpt), sqlc.arg(body))
ON CONFLICT (article_id, locale) DO UPDATE SET title = EXCLUDED.title, slug = EXCLUDED.slug, excerpt = EXCLUDED.excerpt, body = EXCLUDED.body;

-- name: InsertSlugHistory :exec
INSERT INTO article_slug_history (locale, old_slug, article_id) VALUES (sqlc.arg(locale), sqlc.arg(old_slug), sqlc.arg(article_id));

-- A slug that comes back is current again, no longer history.
-- name: DeleteSlugHistory :exec
DELETE FROM article_slug_history WHERE locale = sqlc.arg(locale) AND old_slug = sqlc.arg(old_slug) AND article_id = sqlc.arg(article_id);

-- name: DeleteArticleTags :exec
DELETE FROM article_tags WHERE article_id = sqlc.arg(article_id);

-- name: InsertArticleTags :exec
INSERT INTO article_tags (article_id, tag_id) SELECT sqlc.arg(article_id), unnest(sqlc.arg(tag_ids)::uuid[]);

-- name: AdminArticle :one
SELECT id, status, version, author_id, read_minutes, published_at, updated_at FROM articles WHERE id = sqlc.arg(id);

-- name: AdminArticleTranslations :many
SELECT locale, title, slug, excerpt, body FROM article_translations WHERE article_id = sqlc.arg(article_id) ORDER BY locale;

-- name: AdminArticleTagIDs :many
SELECT tag_id FROM article_tags WHERE article_id = sqlc.arg(article_id) ORDER BY tag_id;

-- name: AdminArticleOldSlugs :many
SELECT locale, old_slug FROM article_slug_history WHERE article_id = sqlc.arg(article_id) ORDER BY locale, old_slug;

-- Every status, the most recently changed first. shortcut: no index on (updated_at, id), a sequential scan of a few hundred
-- articles; add one when the table has thousands.
-- name: ListAdminArticles :many
SELECT a.id, a.status, a.version, a.updated_at, COALESCE(t.title, '')::text AS title, COALESCE(t.slug, '')::text AS slug
FROM articles a LEFT JOIN article_translations t ON t.article_id = a.id AND t.locale = 'vi'
WHERE (sqlc.narg(status)::text IS NULL OR a.status = sqlc.narg(status)::text)
  AND (sqlc.narg(after_at)::timestamptz IS NULL OR (a.updated_at, a.id) < (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY a.updated_at DESC, a.id DESC
LIMIT sqlc.arg(max_rows)::int;
