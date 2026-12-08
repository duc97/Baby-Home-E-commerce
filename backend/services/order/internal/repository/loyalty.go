package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/loyalty"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository/sqlcdb"
)

const (
	earnOrder     = "EARN_ORDER"
	redeemOrder   = "REDEEM_ORDER"
	reverseRedeem = "REVERSE_REDEEM"
	expire        = "EXPIRE"
	reverseEarn   = "REVERSE_EARN"
	adjust        = "ADJUST"
	expireBatch   = 100
	returnedNote  = "returned after the points were spent or expired"
)

// EarnPoints gives the shopper of a delivered order its lot of points, once per order (the second call finds the lot and
// does nothing). An order whose account is deleted, or that paid for nothing that earns, gives none. The caller's transaction
// is the one that moved the order to DELIVERED.
func (r *Order) EarnPoints(ctx context.Context, tx pgx.Tx, orderID string) error {
	q := r.q.WithTx(tx)
	if _, err := q.LockOrderUser(ctx, orderID); err != nil {
		return wrap("lock order", err)
	}
	o, err := q.OrderPoints(ctx, sqlcdb.OrderPointsParams{Per: loyalty.Per, OrderID: orderID})
	if err != nil || o.UserID == nil || o.Points == 0 {
		return wrap("order points", err)
	}
	if err := q.LockLoyaltyAccount(ctx, *o.UserID); err != nil {
		return wrap("lock account", err)
	}
	lot, err := q.InsertLoyaltyLot(ctx, sqlcdb.InsertLoyaltyLotParams{UserID: *o.UserID, OrderID: orderID, Points: int32(o.Points), ExpiresAt: time.Now().AddDate(0, loyalty.Months, 0)}) // #nosec G115 -- capped in the query
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return wrap("insert lot", err)
	}
	return posted(ctx, q, sqlcdb.PostLoyaltyParams{UserID: *o.UserID, Delta: int32(o.Points), Reason: earnOrder, OrderID: &orderID, LotID: &lot}) // #nosec G115 -- capped in the query
}

// posted posts a line that must go in: one the ledger refuses would leave the lot and the books apart.
func posted(ctx context.Context, q *sqlcdb.Queries, p sqlcdb.PostLoyaltyParams) error {
	n, err := q.PostLoyalty(ctx, p)
	if err != nil {
		return fmt.Errorf("post %s: %w", p.Reason, err)
	}
	if n != 1 {
		return fmt.Errorf("post %s: refused by a unique index", p.Reason)
	}
	return nil
}

// SpendablePoints is what the shopper could spend now, read without a lock.
func (r *Order) SpendablePoints(ctx context.Context, userID string) (int64, error) {
	n, err := r.q.SpendableLoyaltyPoints(ctx, userID)
	return n, wrap("spendable points", err)
}

// ReversePoints takes back what a returned order earned, once per order. Points the shopper has already spent are not
// taken: the balance goes to 0 at the lowest, never below, and the shortfall is one ADJUST line to reconcile. The lot is
// closed for good, so points given back to it later (a cancelled order that paid with them) are not worth anything.
func (r *Order) ReversePoints(ctx context.Context, tx pgx.Tx, orderID string) error {
	q := r.q.WithTx(tx)
	if _, err := q.LockOrderUser(ctx, orderID); err != nil {
		return wrap("lock order", err)
	}
	o, err := q.OrderPoints(ctx, sqlcdb.OrderPointsParams{Per: loyalty.Per, OrderID: orderID})
	if err != nil || o.UserID == nil {
		return wrap("order points", err)
	}
	if _, err := q.HoldLoyaltyAccount(ctx, *o.UserID); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return wrap("lock account", err)
	}
	lot, err := q.LoyaltyLotOfOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return wrap("lot of order", err)
	}
	if lot.Reversed {
		return nil
	}
	// The shortfall first: the balance is never below 0 between the two lines.
	if short := lot.PointsEarned - lot.PointsRemaining; short > 0 {
		note := returnedNote
		if _, err := q.PostLoyalty(ctx, sqlcdb.PostLoyaltyParams{UserID: *o.UserID, Delta: short, Reason: adjust, OrderID: &orderID, LotID: &lot.ID, Note: &note}); err != nil {
			return wrap("post adjust", err)
		}
	}
	if err := posted(ctx, q, sqlcdb.PostLoyaltyParams{UserID: *o.UserID, Delta: -lot.PointsEarned, Reason: reverseEarn, OrderID: &orderID, LotID: &lot.ID}); err != nil {
		return err
	}
	return wrap("close lot", q.ZeroLoyaltyLot(ctx, lot.ID))
}

// ExpirePoints sends the lots past their date to 0, a shopper per transaction (the account lock first, as everywhere). A
// shopper that fails does not stop the others: it is skipped, and all the failures come back together.
func (r *Order) ExpirePoints(ctx context.Context) error {
	var errs []error
	after := "00000000-0000-0000-0000-000000000000"
	for {
		users, err := r.q.ExpiredLoyaltyUsers(ctx, sqlcdb.ExpiredLoyaltyUsersParams{After: after, N: expireBatch})
		if err != nil {
			return errors.Join(append(errs, wrap("expired users", err))...)
		}
		for _, u := range users {
			if err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
				q := r.q.WithTx(tx)
				if _, err := q.HoldLoyaltyAccount(ctx, u); errors.Is(err, pgx.ErrNoRows) { // deleted meanwhile
					return nil
				} else if err != nil {
					return err
				}
				return q.ExpireLoyaltyLots(ctx, u)
			}); err != nil {
				errs = append(errs, fmt.Errorf("expire points of %s: %w", u, err))
			}
			after = u
		}
		if len(users) < expireBatch {
			return errors.Join(errs...)
		}
	}
}

// PointsDrift lists the accounts (up to 100) whose balance is not what their lots and ledger add up to.
// shortcut: a full scan of the accounts, fine while they are few; keep a "last checked" mark when it takes seconds.
func (r *Order) PointsDrift(ctx context.Context) ([]string, error) {
	ids, err := r.q.LoyaltyDrift(ctx)
	return ids, wrap("points drift", err)
}

// spendPoints takes n points from the shopper's lots, the ones that expire first first, in the lock order account -> lots,
// one ledger line per lot. Too few points that are still good (or no account) is a refusal, and the transaction rolls back.
func spendPoints(ctx context.Context, q *sqlcdb.Queries, userID, orderID string, n int64) error {
	if _, err := q.HoldLoyaltyAccount(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
		return model.RefusedError{Refusal: model.RefusalPointsInsufficient}
	} else if err != nil {
		return wrap("lock account", err)
	}
	lots, err := q.SpendableLoyaltyLots(ctx, userID)
	if err != nil {
		return wrap("spendable lots", err)
	}
	for _, l := range lots {
		take := int32(min(n, int64(l.PointsRemaining))) // #nosec G115 -- at most the lot's int32
		if err := q.TakeLoyaltyLot(ctx, sqlcdb.TakeLoyaltyLotParams{ID: l.ID, Points: take}); err != nil {
			return wrap("take lot", err)
		}
		if err := posted(ctx, q, sqlcdb.PostLoyaltyParams{UserID: userID, Delta: -take, Reason: redeemOrder, OrderID: &orderID, LotID: &l.ID}); err != nil {
			return err
		}
		if n -= int64(take); n == 0 {
			return nil
		}
	}
	return model.RefusedError{Refusal: model.RefusalPointsInsufficient}
}

// giveBackPoints returns what a cancelled order spent to the lots it came from, once (the ledger's unique index; the caller
// also moves the order to CANCELLED only once). A lot that has expired meanwhile takes nothing back: the ledger shows the
// points returned and expired in one go. An order of a deleted account has no ledger lines, so nothing happens.
func giveBackPoints(ctx context.Context, q *sqlcdb.Queries, orderID string) error {
	spent, err := q.RedeemedLoyaltyLots(ctx, orderID)
	if err != nil || len(spent) == 0 {
		return wrap("redeemed lots", err)
	}
	if _, err := q.HoldLoyaltyAccount(ctx, spent[0].UserID); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return wrap("lock account", err)
	}
	for _, s := range spent {
		if s.LotID == nil {
			return fmt.Errorf("order %s: a redeemed line has no lot", orderID)
		}
		back := int32(s.Points) // #nosec G115 -- a lot's int32
		n, err := q.GiveBackLoyaltyLot(ctx, sqlcdb.GiveBackLoyaltyLotParams{ID: *s.LotID, Points: back})
		if err != nil {
			return wrap("give back", err)
		}
		if err := posted(ctx, q, sqlcdb.PostLoyaltyParams{UserID: s.UserID, Delta: back, Reason: reverseRedeem, OrderID: &orderID, LotID: s.LotID}); err != nil {
			return err
		}
		if n == 0 {
			if err := posted(ctx, q, sqlcdb.PostLoyaltyParams{UserID: s.UserID, Delta: -back, Reason: expire, LotID: s.LotID}); err != nil {
				return err
			}
		}
	}
	return nil
}
