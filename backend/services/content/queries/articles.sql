-- A published article is found by its slug in any locale or an old one (the language switcher keeps the path, so /en/article/<vi slug>
-- must find it); the locale asked for ranks first, then vi, then a renamed slug. The caller compares the slug it gets with the one it asked for.
-- name: ResolveArticleSlug :one
SELECT m.article_id FROM (
  SELECT t.article_id, t.locale, false AS renamed FROM article_translations t WHERE t.slug = sqlc.arg(slug)
  UNION ALL
  SELECT h.article_id, h.locale, true FROM article_slug_history h WHERE h.old_slug = sqlc.arg(slug)
) m
JOIN articles a ON a.id = m.article_id AND a.status = 'PUBLISHED'
ORDER BY m.locale <> sqlc.arg(locale)::text, m.locale <> 'vi', m.renamed
LIMIT 1;

-- The article in the locale asked for, else vi (the language every article has); none when it has neither.
-- name: GetArticle :one
SELECT a.id, a.read_minutes, a.published_at, t.locale, t.slug, t.title, t.excerpt, t.body, au.name AS author_name,
       COALESCE(au.role ->> sqlc.arg(locale)::text, au.role ->> 'vi', '')::text AS author_role,
       COALESCE(tg.slug, '')::text AS tag_slug, COALESCE(tg.names ->> sqlc.arg(locale)::text, tg.names ->> 'vi', tg.slug, '')::text AS tag_name
FROM articles a
JOIN LATERAL (
  SELECT * FROM article_translations x WHERE x.article_id = a.id AND x.locale IN (sqlc.arg(locale)::text, 'vi')
  ORDER BY x.locale <> sqlc.arg(locale)::text LIMIT 1
) t ON true
JOIN authors au ON au.id = a.author_id
LEFT JOIN LATERAL (
  SELECT g.slug, g.names FROM article_tags at JOIN tags g ON g.id = at.tag_id WHERE at.article_id = a.id ORDER BY g.slug LIMIT 1
) tg ON true
WHERE a.id = sqlc.arg(id) AND a.status = 'PUBLISHED';

-- name: ArticleSlugs :many
SELECT locale, slug FROM article_translations WHERE article_id = sqlc.arg(id) ORDER BY locale;

-- The newest published articles, keyset on (published_at, id); no body.
-- name: ListArticles :many
SELECT a.id, a.read_minutes, a.published_at, t.locale, t.slug, t.title, t.excerpt, au.name AS author_name,
       COALESCE(au.role ->> sqlc.arg(locale)::text, au.role ->> 'vi', '')::text AS author_role,
       COALESCE(tg.slug, '')::text AS tag_slug, COALESCE(tg.names ->> sqlc.arg(locale)::text, tg.names ->> 'vi', tg.slug, '')::text AS tag_name
FROM articles a
JOIN LATERAL (
  SELECT x.locale, x.slug, x.title, x.excerpt FROM article_translations x WHERE x.article_id = a.id AND x.locale IN (sqlc.arg(locale)::text, 'vi')
  ORDER BY x.locale <> sqlc.arg(locale)::text LIMIT 1
) t ON true
JOIN authors au ON au.id = a.author_id
LEFT JOIN LATERAL (
  SELECT g.slug, g.names FROM article_tags at JOIN tags g ON g.id = at.tag_id WHERE at.article_id = a.id ORDER BY g.slug LIMIT 1
) tg ON true
WHERE a.status = 'PUBLISHED'
  AND (sqlc.narg(after_at)::timestamptz IS NULL OR (a.published_at, a.id) < (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY a.published_at DESC, a.id DESC
LIMIT sqlc.arg(max_rows);
