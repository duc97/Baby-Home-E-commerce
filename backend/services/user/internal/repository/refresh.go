package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository/sqlcdb"
)

// cleanupLockKey is the advisory lock that lets one instance clean at a time. Family locks are
// hashtextextended values, so a clash with this constant is a 2^-64 event.
const cleanupLockKey int64 = 0x7265_6672_6573_6801

// Refresh keeps refresh tokens (database-design.html §3). Rotate and Revoke both take the family's
// advisory lock before writing anything and read the token again under it; that closes the race
// in which a reuse-revoke misses a child inserted by a refresh that was running at the same time.
type Refresh struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// NewRefresh uses the pool.
func NewRefresh(pool *pgxpool.Pool) *Refresh { return &Refresh{pool: pool, q: sqlcdb.New(pool)} }

// Create stores the first token of a new family. A user who is not ACTIVE (deleted or locked
// after the sign-in checked) gets no session: model.ErrUnauthenticated.
func (r *Refresh) Create(ctx context.Context, userID, familyID, tokenID string, hash []byte, expires time.Time) error {
	n, err := r.q.InsertRefresh(ctx, sqlcdb.InsertRefreshParams{ID: tokenID, FamilyID: familyID, UserID: userID, TokenHash: hash, ExpiresAt: expires})
	if err != nil {
		return fmt.Errorf("insert refresh token: %w", err)
	}
	if n == 0 {
		return model.ErrUnauthenticated
	}
	return nil
}

// Rotate retires the token with hash and stores its successor. A token that is not honoured
// gives model.ErrInvalidToken, or *model.ReuseError when it was used or revoked: then the whole
// family is revoked, and that is committed before the error is returned. familyID is the session id (sid).
func (r *Refresh) Rotate(ctx context.Context, hash []byte, now time.Time, nextID string, nextHash []byte) (userID, familyID string, expires time.Time, err error) {
	fam, err := r.q.GetRefreshFamily(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", time.Time{}, model.ErrInvalidToken
	}
	if err != nil {
		return "", "", time.Time{}, fmt.Errorf("get refresh family: %w", err)
	}
	var verdict error // set inside the transaction and returned after it commits, never from inside it
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.LockRefreshFamily(ctx, fam); err != nil {
			return err
		}
		row, err := q.GetRefreshForRotation(ctx, hash)
		if errors.Is(err, pgx.ErrNoRows) { // cleaned up while we waited for the lock
			verdict = model.ErrInvalidToken
			return nil
		}
		if err != nil {
			return err
		}
		revoke := sqlcdb.RevokeRefreshFamilyParams{Now: &now, FamilyID: fam}
		switch {
		case row.UsedAt != nil || row.RevokedAt != nil: // reuse, whenever it happens
			since := row.UsedAt
			if since == nil {
				since = row.RevokedAt
			}
			verdict = &model.ReuseError{FamilyID: fam, TokenID: row.ID, Since: now.Sub(*since)}
			return q.RevokeRefreshFamily(ctx, revoke)
		case !row.ExpiresAt.After(now):
			verdict = model.ErrInvalidToken
			return nil
		case row.Status != "ACTIVE":
			verdict = model.ErrInvalidToken
			return q.RevokeRefreshFamily(ctx, revoke)
		}
		// users before refresh_tokens, as a deletion locks them: no deadlock, and the status read above is re-read under the lock.
		if _, err := q.LockActiveUserShared(ctx, row.UserID); errors.Is(err, pgx.ErrNoRows) {
			verdict = model.ErrInvalidToken
			return q.RevokeRefreshFamily(ctx, revoke)
		} else if err != nil {
			return err
		}
		userID, expires = row.UserID, model.RefreshExpiry(fam, now)
		if err := q.MarkRefreshUsed(ctx, sqlcdb.MarkRefreshUsedParams{Now: &now, ID: row.ID}); err != nil {
			return err
		}
		n, err := q.InsertRefresh(ctx, sqlcdb.InsertRefreshParams{
			ID: nextID, FamilyID: fam, UserID: row.UserID, TokenHash: nextHash, ParentID: &row.ID, ExpiresAt: expires,
		})
		if err == nil && n == 0 { // cannot happen under the lock above; never leave a used token without a successor
			return model.ErrUnauthenticated
		}
		return err
	})
	if err != nil {
		return "", "", time.Time{}, fmt.Errorf("rotate refresh token: %w", err)
	}
	if verdict != nil {
		return "", "", time.Time{}, verdict
	}
	return userID, fam, expires, nil
}

// Revoke revokes the family of the token with hash; a token nobody knows is not an error.
func (r *Refresh) Revoke(ctx context.Context, hash []byte, now time.Time) error {
	fam, err := r.q.GetRefreshFamily(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get refresh family: %w", err)
	}
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.LockRefreshFamily(ctx, fam); err != nil {
			return err
		}
		return q.RevokeRefreshFamily(ctx, sqlcdb.RevokeRefreshFamilyParams{Now: &now, FamilyID: fam})
	})
	if err != nil {
		return fmt.Errorf("revoke refresh family: %w", err)
	}
	return nil
}

// DeleteExpired removes up to batch tokens that expired more than a day ago, unless another
// instance is cleaning (locked is false then).
func (r *Refresh) DeleteExpired(ctx context.Context, batch int) (deleted int, locked bool, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock($1)", cleanupLockKey).Scan(&locked); err != nil || !locked {
			return err
		}
		n, err := r.q.WithTx(tx).DeleteExpiredRefresh(ctx, int32(batch)) // #nosec G115 -- a small constant
		deleted = int(n)
		return err
	})
	if err != nil {
		return 0, false, fmt.Errorf("delete expired refresh tokens: %w", err)
	}
	return deleted, locked, nil
}
