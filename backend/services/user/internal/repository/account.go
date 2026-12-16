package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository/sqlcdb"
)

// Account deletes and exports an account (database-design.html §10).
type Account struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// NewAccount uses the pool.
func NewAccount(pool *pgxpool.Pool) *Account { return &Account{pool: pool, q: sqlcdb.New(pool)} }

// live returns the phone of an ACTIVE user whose session (sid, the refresh-token family of the
// access token) is not revoked; anything else, including a token without sid, is
// model.ErrUnauthenticated. An access token lives 15 minutes after logout: this is what makes the
// sensitive calls stop at once.
func live(ctx context.Context, q *sqlcdb.Queries, userID, sid string) (phone string, err error) {
	if _, perr := uuid.Parse(sid); perr != nil {
		return "", model.ErrUnauthenticated
	}
	ph, err := q.GetActiveUserPhone(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && ph == nil {
		return "", model.ErrUnauthenticated
	}
	if err != nil {
		return "", fmt.Errorf("get user phone: %w", err)
	}
	ok, err := q.SessionIsLive(ctx, sqlcdb.SessionIsLiveParams{FamilyID: sid, UserID: userID})
	if err != nil {
		return "", fmt.Errorf("check session: %w", err)
	}
	if !ok {
		return "", model.ErrUnauthenticated
	}
	return *ph, nil
}

// Guard returns the caller's own phone when they may ask to delete the account: ACTIVE, session
// live, and no role (model.ErrRoleHeld).
func (r *Account) Guard(ctx context.Context, userID, sid string) (string, error) {
	phone, err := live(ctx, r.q, userID, sid)
	if err != nil {
		return "", err
	}
	if held, err := r.q.HasRole(ctx, userID); err != nil {
		return "", fmt.Errorf("check roles: %w", err)
	} else if held {
		return "", model.ErrRoleHeld
	}
	return phone, nil
}

// Delete closes the account in one transaction: it locks the user's row FOR UPDATE first (so every
// write of the user, and every session being born for them, queues behind it or sees DELETED),
// checks again, deletes what database-design.html §10 says to delete, scrubs the row, and appends
// user.deleted. user_consents and the row itself stay (the consent evidence; users is never
// hard-deleted); rows that name the user as granted_by stay too.
func (r *Account) Delete(ctx context.Context, userID, sid string) error {
	eventID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := q.LockUserForDeletion(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
			return model.ErrUnauthenticated
		} else if err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		if _, err := live(ctx, q, userID, sid); err != nil {
			return err
		}
		if held, err := q.HasRole(ctx, userID); err != nil {
			return fmt.Errorf("check roles: %w", err)
		} else if held {
			return model.ErrRoleHeld
		}
		for _, step := range []struct {
			what string
			del  func() error
		}{
			{"roles", func() error { return q.DeleteUserRoles(ctx, userID) }}, // a safety net: none is left after the check above
			{"children", func() error { _, err := q.DeleteChildren(ctx, userID); return err }},
			{"addresses", func() error { return q.DeleteAddresses(ctx, userID) }},
			{"refresh tokens", func() error { return q.DeleteRefreshByUser(ctx, userID) }},
			{"passkeys", func() error { return q.DeleteWebauthn(ctx, userID) }},
			{"notification preferences", func() error { return q.DeleteNotificationPrefs(ctx, userID) }},
		} {
			if err := step.del(); err != nil {
				return fmt.Errorf("delete %s: %w", step.what, err)
			}
		}
		deletedAt, err := q.ScrubUser(ctx, userID)
		if err != nil {
			return fmt.Errorf("scrub user: %w", err)
		}
		msg := &eventsv1.UserDeleted{EventId: eventID.String(), OccurredAt: timestamppb.New(*deletedAt), UserId: userID}
		return outbox.Append(ctx, tx, "user", userID, "user.deleted", msg)
	})
}

// Export reads everything held about the account in one read-only snapshot, so a deletion or an
// edit while it runs cannot show half of each. The caller must pass the same checks as any
// sensitive call (ACTIVE, live session); roles are listed, not refused.
func (r *Account) Export(ctx context.Context, userID, sid string) (out model.Export, err error) {
	err = pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := live(ctx, q, userID, sid); err != nil {
			return err
		}
		u, err := q.GetActiveUserForExport(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && u.PhoneE164 == nil {
			return model.ErrUnauthenticated
		} else if err != nil {
			return fmt.Errorf("get user: %w", err)
		}
		out.Phone, out.CreatedAt = *u.PhoneE164, u.CreatedAt
		kids, err := q.ListChildren(ctx, userID)
		if err != nil {
			return fmt.Errorf("list children: %w", err)
		}
		addrs, err := q.ListAddresses(ctx, userID)
		if err != nil {
			return fmt.Errorf("list addresses: %w", err)
		}
		prefs, err := q.ListNotificationPrefs(ctx, userID)
		if err != nil {
			return fmt.Errorf("list notification preferences: %w", err)
		}
		cons, err := q.ListConsentHistory(ctx, userID)
		if err != nil {
			return fmt.Errorf("list consent history: %w", err)
		}
		roles, err := q.ListRoles(ctx, userID)
		if err != nil {
			return fmt.Errorf("list roles: %w", err)
		}
		for _, k := range kids {
			out.Children = append(out.Children, toChild(sqlcdb.InsertChildRow(k)))
		}
		for _, a := range addrs {
			out.Addresses = append(out.Addresses, toAddress(sqlcdb.InsertAddressRow(a)))
		}
		for _, p := range prefs {
			out.Prefs = append(out.Prefs, model.NotificationPref{Topic: p.Topic, Enabled: p.Enabled})
		}
		for _, c := range cons {
			out.Consents = append(out.Consents, model.ConsentRecord{Purpose: c.Purpose, Granted: c.Granted, PolicyVersion: c.PolicyVersion, Source: c.Source, CreatedAt: c.CreatedAt})
		}
		for _, g := range roles {
			out.Roles = append(out.Roles, model.RoleGrant{Role: g.Role, GrantedAt: g.GrantedAt})
		}
		return nil
	})
	return out, err
}
