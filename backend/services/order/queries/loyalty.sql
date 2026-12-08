-- name: OrderPoints :one
-- Who earns for the order, and how many points the lines that may earn are worth (the lines the shopper paid for:
-- not restricted, not a gift); a deleted account's order has no user.
SELECT o.user_id, least(div(coalesce(sum(i.line_total) FILTER (WHERE NOT i.promotion_restricted AND NOT i.is_gift), 0), sqlc.arg(per)::bigint), 2147483647)::bigint AS points
FROM orders o LEFT JOIN order_items i ON i.order_id = o.id
WHERE o.id = sqlc.arg(order_id)::uuid
GROUP BY o.id;

-- name: LockOrderUser :one
-- The order's row lock, taken before the account's: a deletion of the account (which forgets the order first) and a
-- grant of points to it cannot cross.
SELECT user_id FROM orders WHERE id = sqlc.arg(order_id)::uuid FOR UPDATE;

-- name: LockLoyaltyAccount :exec
-- Every change of a shopper's points takes this lock first: the account, then its lots. Only a grant of points makes
-- the account.
INSERT INTO loyalty_accounts (user_id) VALUES (sqlc.arg(user_id)::uuid)
ON CONFLICT (user_id) DO UPDATE SET updated_at = now();

-- name: HoldLoyaltyAccount :one
-- The same lock for an account that must already exist: no row (a deleted account) is not an account to make again.
SELECT user_id FROM loyalty_accounts WHERE user_id = sqlc.arg(user_id)::uuid FOR UPDATE;

-- name: InsertLoyaltyLot :one
INSERT INTO loyalty_lots (id, user_id, order_id, points_earned, points_remaining, expires_at)
VALUES (gen_random_uuid(), sqlc.arg(user_id)::uuid, sqlc.arg(order_id)::uuid, sqlc.arg(points)::int, sqlc.arg(points)::int, sqlc.arg(expires_at))
ON CONFLICT (order_id) DO NOTHING
RETURNING id;

-- name: LoyaltyLotOfOrder :one
SELECT l.id, l.points_earned, l.points_remaining,
  EXISTS (SELECT 1 FROM loyalty_ledger g WHERE g.order_id = l.order_id AND g.reason = 'REVERSE_EARN') AS reversed
FROM loyalty_lots l WHERE l.order_id = sqlc.arg(order_id)::uuid;

-- name: ZeroLoyaltyLot :exec
-- The lot is spent for good, and no points given back to it later (a cancelled order that paid with them) may be used.
UPDATE loyalty_lots SET points_remaining = 0, expires_at = least(expires_at, clock_timestamp()) WHERE id = sqlc.arg(id)::uuid;

-- name: PostLoyalty :one
-- One ledger line and the same change of the balance, so they cannot differ. A line the unique indexes refuse posts nothing: 0.
WITH l AS (
  INSERT INTO loyalty_ledger (id, user_id, delta, reason, order_id, lot_id, note)
  VALUES (gen_random_uuid(), sqlc.arg(user_id)::uuid, sqlc.arg(delta)::int, sqlc.arg(reason), sqlc.narg(order_id)::uuid, sqlc.narg(lot_id)::uuid, sqlc.narg(note))
  ON CONFLICT DO NOTHING RETURNING delta)
UPDATE loyalty_accounts SET balance = balance + coalesce((SELECT sum(delta) FROM l), 0), updated_at = now()
WHERE user_id = sqlc.arg(user_id)::uuid
RETURNING (SELECT count(*) FROM l)::int AS posted;

-- name: ExpiredLoyaltyUsers :many
SELECT DISTINCT user_id FROM loyalty_lots WHERE expires_at <= clock_timestamp() AND points_remaining > 0 AND user_id > sqlc.arg(after)::uuid ORDER BY user_id LIMIT sqlc.arg(n)::int;

-- name: ExpireLoyaltyLots :exec
-- The expired lots of one shopper (whose account the caller holds) go to 0, each with its ledger line.
WITH e AS (SELECT id, points_remaining FROM loyalty_lots WHERE user_id = sqlc.arg(user_id)::uuid AND expires_at <= clock_timestamp() AND points_remaining > 0),
u AS (UPDATE loyalty_lots l SET points_remaining = 0 FROM e WHERE l.id = e.id),
j AS (INSERT INTO loyalty_ledger (id, user_id, delta, reason, lot_id) SELECT gen_random_uuid(), sqlc.arg(user_id)::uuid, -e.points_remaining, 'EXPIRE', e.id FROM e)
UPDATE loyalty_accounts SET balance = balance - coalesce((SELECT sum(points_remaining) FROM e), 0), updated_at = now() WHERE user_id = sqlc.arg(user_id)::uuid;

-- name: LoyaltyDrift :many
-- Accounts whose balance is not what their lots and their ledger add up to.
SELECT a.user_id FROM loyalty_accounts a
WHERE a.balance <> coalesce((SELECT sum(points_remaining) FROM loyalty_lots WHERE user_id = a.user_id), 0)
   OR a.balance <> coalesce((SELECT sum(delta) FROM loyalty_ledger WHERE user_id = a.user_id), 0)
LIMIT 100;

-- name: DeleteUserLoyalty :exec
WITH l AS (DELETE FROM loyalty_ledger WHERE user_id = sqlc.arg(user_id)::uuid),
t AS (DELETE FROM loyalty_lots WHERE user_id = sqlc.arg(user_id)::uuid)
DELETE FROM loyalty_accounts WHERE user_id = sqlc.arg(user_id)::uuid;

-- name: SpendableLoyaltyLots :many
-- The lots still good, the ones that expire first first, locked (the caller holds the account).
SELECT id, points_remaining FROM loyalty_lots
WHERE user_id = sqlc.arg(user_id)::uuid AND points_remaining > 0 AND expires_at > clock_timestamp()
ORDER BY expires_at, id FOR UPDATE;

-- name: SpendableLoyaltyPoints :one
-- A cheap read, no lock: only a filter before stock is held. Spend decides.
SELECT coalesce(sum(points_remaining), 0)::bigint FROM loyalty_lots WHERE user_id = sqlc.arg(user_id)::uuid AND expires_at > clock_timestamp();

-- name: TakeLoyaltyLot :exec
UPDATE loyalty_lots SET points_remaining = points_remaining - sqlc.arg(points)::int WHERE id = sqlc.arg(id)::uuid;

-- name: RedeemedLoyaltyLots :many
-- What the order took from which lots (positive points).
SELECT user_id, lot_id, -delta AS points FROM loyalty_ledger WHERE order_id = sqlc.arg(order_id)::uuid AND reason = 'REDEEM_ORDER' ORDER BY lot_id;

-- name: GiveBackLoyaltyLot :execrows
-- A lot that has expired takes nothing back: 0 rows.
UPDATE loyalty_lots SET points_remaining = points_remaining + sqlc.arg(points)::int
WHERE id = sqlc.arg(id)::uuid AND expires_at > clock_timestamp();
