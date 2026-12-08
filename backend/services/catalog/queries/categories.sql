-- Translations fall back like products' (see queries/products.sql): the fallback locale
-- is required, the requested one optional, and a row is never mixed.

-- name: ListActiveCategories :many
SELECT c.id, c.parent_id, c.path, c.sort_order,
       COALESCE(req.locale, fb.locale)::text AS locale,
       COALESCE(req.name, fb.name)::text     AS name,
       COALESCE(req.slug, fb.slug)::text     AS slug
FROM categories c
JOIN category_translations fb ON fb.category_id = c.id AND fb.locale = sqlc.arg(fallback_locale)
LEFT JOIN category_translations req ON req.category_id = c.id AND req.locale = sqlc.arg(locale)
WHERE c.is_active
ORDER BY array_length(c.path, 1), c.sort_order, COALESCE(req.name, fb.name);

-- name: GetActiveCategoriesByIDs :many
SELECT c.id, c.parent_id, c.path, c.sort_order,
       COALESCE(req.locale, fb.locale)::text AS locale,
       COALESCE(req.name, fb.name)::text     AS name,
       COALESCE(req.slug, fb.slug)::text     AS slug
FROM categories c
JOIN category_translations fb ON fb.category_id = c.id AND fb.locale = sqlc.arg(fallback_locale)
LEFT JOIN category_translations req ON req.category_id = c.id AND req.locale = sqlc.arg(locale)
WHERE c.is_active AND c.id = ANY(sqlc.arg(ids)::uuid[]);

-- name: GetCategorySlugs :many
SELECT category_id, locale, slug FROM category_translations
WHERE category_id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY category_id, locale;

-- Whether a category has sub-categories (any, active or not: products below an inactive child
-- still belong to the parent's listing), served by categories_parent_id_idx. Unknown id: false.
-- name: CategoryHasChildren :one
SELECT EXISTS (SELECT 1 FROM categories WHERE parent_id = sqlc.arg(id))::boolean AS has_children;
