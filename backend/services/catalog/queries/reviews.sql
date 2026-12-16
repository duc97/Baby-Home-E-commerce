-- B7.5. One review per (order, product): a second try inserts nothing.
-- name: InsertReview :execrows
INSERT INTO reviews (id, product_id, user_id, order_id, display_name, rating, body)
VALUES (sqlc.arg(id), sqlc.arg(product_id), sqlc.arg(user_id)::uuid, sqlc.arg(order_id), sqlc.arg(display_name), sqlc.arg(rating)::smallint, sqlc.arg(body))
ON CONFLICT (order_id, product_id) DO NOTHING;

-- A deleted account's reviews stay (database-design.html §10) without the person.
-- name: ForgetReviewer :exec
UPDATE reviews SET user_id = NULL, display_name = 'Khách hàng' WHERE user_id = sqlc.arg(user_id)::uuid;

-- name: ProductRatings :many
SELECT product_id, rating_sum, rating_count FROM product_stats WHERE product_id = ANY(sqlc.arg(product_ids)::uuid[]);

-- Public list: keyset on (published_at, id), newest first (reviews_product_published_idx).
-- name: PublishedReviews :many
SELECT id, display_name, rating, body, published_at FROM reviews
WHERE product_id = sqlc.arg(product_id) AND status = 'PUBLISHED'
  AND (sqlc.narg(after_at)::timestamptz IS NULL OR (published_at, id) < (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY published_at DESC, id DESC LIMIT sqlc.arg(max_rows);

-- The moderators' queue: oldest first, keyset on (created_at, id) (reviews_pending_idx bounds the range).
-- name: PendingReviews :many
SELECT id, product_id, order_id, rating, body, display_name, created_at FROM reviews
WHERE status = 'PENDING'
  AND (sqlc.narg(after_at)::timestamptz IS NULL OR (created_at, id) > (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY created_at, id LIMIT sqlc.arg(max_rows);

-- name: LockReview :one
SELECT status FROM reviews WHERE id = sqlc.arg(id) FOR UPDATE;

-- The first publication stays the review's time, however often a moderator changes their mind.
-- name: SetReviewStatus :exec
UPDATE reviews SET status = sqlc.arg(status)::text,
  published_at = CASE WHEN sqlc.arg(status)::text = 'PUBLISHED' THEN COALESCE(published_at, now()) ELSE published_at END
WHERE id = sqlc.arg(id);
