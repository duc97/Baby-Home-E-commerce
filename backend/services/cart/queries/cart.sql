-- name: ListLines :many
SELECT sku_id, qty, unit_price_seen FROM cart_items WHERE user_id = $1 ORDER BY added_at, sku_id;

-- Creates the cart if there is none and, either way, locks its row until the transaction ends:
-- every change to one user's cart is serialized here.
-- name: LockCart :one
INSERT INTO carts (user_id) VALUES ($1)
ON CONFLICT (user_id) DO UPDATE SET updated_at = now()
RETURNING user_id;

-- name: UpsertLine :exec
INSERT INTO cart_items (user_id, sku_id, qty, unit_price_seen) VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, sku_id) DO UPDATE SET qty = EXCLUDED.qty, unit_price_seen = EXCLUDED.unit_price_seen;

-- name: DeleteLine :exec
DELETE FROM cart_items WHERE user_id = $1 AND sku_id = $2;

-- One row per guest cart ever merged. 0 rows affected: it was merged before (by this user or another).
-- name: MarkMerged :execrows
INSERT INTO merged_guest_carts (guest_cart_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- How many products the user has favourited, and whether $2 is one of them.
-- name: WishlistState :one
SELECT count(*)::int AS total, COALESCE(bool_or(product_id = $2), false)::bool AS has
FROM wishlist_items WHERE user_id = $1;

-- name: AddWishlist :exec
INSERT INTO wishlist_items (user_id, product_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: RemoveWishlist :execrows
DELETE FROM wishlist_items WHERE user_id = $1 AND product_id = $2;

-- Newest first.
-- name: ListWishlist :many
SELECT product_id FROM wishlist_items WHERE user_id = $1 ORDER BY created_at DESC, product_id LIMIT 200;

-- Account deletion (database-design.html §10): the cart (its lines go with it), the merge history and the wishlist.
-- name: DeleteCart :exec
DELETE FROM carts WHERE user_id = $1;

-- name: DeleteMergedGuestCarts :exec
DELETE FROM merged_guest_carts WHERE user_id = $1;

-- name: DeleteWishlist :exec
DELETE FROM wishlist_items WHERE user_id = $1;

-- The cart.wishlist_changed events name the user: they go with the account, sent or not.
-- name: DeleteWishlistEvents :exec
DELETE FROM outbox WHERE aggregate_type = 'wishlist' AND aggregate_id = $1;
