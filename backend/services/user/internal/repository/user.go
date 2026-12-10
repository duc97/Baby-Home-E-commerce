package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository/sqlcdb"
)

// Users implements the service's user and budget storage.
type Users struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// NewUsers uses the pool.
func NewUsers(pool *pgxpool.Pool) *Users { return &Users{pool: pool, q: sqlcdb.New(pool)} }

// Credentials reads the account of phone (E.164) of any status; found is false when there is none.
func (r *Users) Credentials(ctx context.Context, phone string) (c model.Credentials, found bool, err error) {
	row, err := r.q.GetCredentialsByPhone(ctx, &phone)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Credentials{}, false, nil
	}
	if err != nil {
		return model.Credentials{}, false, fmt.Errorf("get credentials by phone: %w", err)
	}
	c = model.Credentials{UserID: row.ID, Status: row.Status}
	if row.PasswordHash != nil {
		c.PasswordHash = *row.PasswordHash
	}
	return c, true, nil
}

// SetPassword stores hash as the password of the ACTIVE account of phone and ends every session of it,
// in one transaction under the account's lock; model.ErrNotFound when there is no such account.
func (r *Users) SetPassword(ctx context.Context, phone, hash string, now time.Time) (userID string, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		u, err := q.GetUserByPhone(ctx, &phone)
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("get user by phone: %w", err)
		}
		if _, err := q.LockActiveUser(ctx, u.ID); errors.Is(err, pgx.ErrNoRows) {
			return model.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		if err := q.SetPasswordHash(ctx, sqlcdb.SetPasswordHashParams{ID: u.ID, PasswordHash: &hash}); err != nil {
			return fmt.Errorf("set password: %w", err)
		}
		if err := q.RevokeUserTokens(ctx, sqlcdb.RevokeUserTokensParams{UserID: u.ID, Now: &now}); err != nil {
			return fmt.Errorf("revoke sessions: %w", err)
		}
		userID = u.ID
		return nil
	})
	return userID, err
}

// FindOrCreate returns the account of phone, creating it with id when there is none and create is
// non-nil (a login passes nil and gets model.ErrAccountNotFound instead); created is
// true only for the call that inserted it. In the same transaction, an ACTIVE account whose newest
// TERMS row is not termsVersion (a new account has none) gets one, and its consent.changed event,
// so signing in again after the policy moved is accepting it. A locked account is left alone.
func (r *Users) FindOrCreate(ctx context.Context, id, phone, termsVersion string, create *model.NewAccount) (u model.User, created bool, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		got, err := "", pgx.ErrNoRows
		if create != nil {
			got, err = q.InsertUserByPhone(ctx, sqlcdb.InsertUserByPhoneParams{ID: id, PhoneE164: &phone, FullName: nullIfEmpty(create.FullName), PasswordHash: nullIfEmpty(create.PasswordHash)})
		}
		switch {
		case err == nil:
			u, created = model.User{ID: got, Status: "ACTIVE"}, true
		case errors.Is(err, pgx.ErrNoRows): // the phone already has an account (maybe one that committed a moment ago)
			row, err := q.GetUserByPhone(ctx, &phone)
			if errors.Is(err, pgx.ErrNoRows) && create == nil {
				return model.ErrAccountNotFound
			}
			if err != nil {
				return fmt.Errorf("get user by phone: %w", err)
			}
			u = model.User{ID: row.ID, Status: row.Status}
			if u.Status != "ACTIVE" {
				return nil
			}
			// The same lock as every write of the user's, so two sign-ins of one account do not both add the row.
			if _, err := q.LockActiveUser(ctx, u.ID); errors.Is(err, pgx.ErrNoRows) {
				u.Status = "LOCKED"
				return nil
			} else if err != nil {
				return fmt.Errorf("lock user: %w", err)
			}
			cur, err := q.LatestConsent(ctx, sqlcdb.LatestConsentParams{UserID: u.ID, Purpose: model.ConsentTerms})
			if err == nil && cur.PolicyVersion == termsVersion {
				return nil
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("read terms consent: %w", err)
			}
		default:
			return fmt.Errorf("insert user: %w", err)
		}
		_, err = appendConsent(ctx, q, tx, u.ID, model.ConsentTerms, true, termsVersion)
		return err
	})
	if err != nil {
		return model.User{}, false, err
	}
	return u, created, nil
}

// RecordLogin writes the user.logged_in event of a completed sign-in: one row, on its own, not under the user's lock (nothing is
// read or changed besides the row). The caller has checked the anonymous_id.
func (r *Users) RecordLogin(ctx context.Context, userID, anonymousID string, at time.Time) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	msg := &eventsv1.UserLoggedIn{EventId: id.String(), OccurredAt: timestamppb.New(at), UserId: userID, AnonymousId: anonymousID}
	return outbox.Append(ctx, r.pool, "user", userID, "user.logged_in", msg)
}

// ConsumeBudget counts one send in the hour starting at hour; ok is false when limit sends are
// already counted. sent is the count including this one.
func (r *Users) ConsumeBudget(ctx context.Context, hour time.Time, limit int) (sent int, ok bool, err error) {
	n, err := r.q.ConsumeOtpBudget(ctx, sqlcdb.ConsumeOtpBudgetParams{HourBucket: hour, MaxCount: int32(limit)}) // #nosec G115 -- limit is validated at startup
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("consume otp budget: %w", err)
	}
	return int(n), true, nil
}

// nullIfEmpty stores "no value" as NULL, which is what the deletion scrub and the login check read.
func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
