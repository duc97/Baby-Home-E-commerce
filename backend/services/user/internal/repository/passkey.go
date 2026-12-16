package repository

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository/sqlcdb"
)

// Passkeys keeps staff passkeys (database-design.html §3). Every answer for an account that is not
// ACTIVE or holds no role is model.ErrNotFound: that is what makes a revoked role stop a sign-in.
type Passkeys struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// NewPasskeys uses the pool.
func NewPasskeys(pool *pgxpool.Pool) *Passkeys { return &Passkeys{pool: pool, q: sqlcdb.New(pool)} }

// StaffPhone is the phone of an ACTIVE account holding a role.
func (r *Passkeys) StaffPhone(ctx context.Context, userID string) (string, error) {
	p, err := r.q.GetStaffPhone(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && p == nil {
		return "", model.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get staff phone: %w", err)
	}
	return *p, nil
}

// Roles are the roles of an ACTIVE account and the time of the newest grant among them; none means
// it is no staff member.
func (r *Passkeys) Roles(ctx context.Context, userID string) ([]string, time.Time, error) {
	rows, err := r.q.ListStaffRoles(ctx, userID)
	if err != nil {
		return nil, time.Time{}, err
	}
	return staffRoles(rows)
}

func staffRoles(rows []sqlcdb.ListStaffRolesRow) (roles []string, latest time.Time, err error) {
	for _, r := range rows {
		roles, latest = append(roles, r.Role), r.LatestGrant
	}
	if len(roles) == 0 {
		return nil, time.Time{}, model.ErrNotFound
	}
	return roles, latest, nil
}

// CloneWarning audits a sign-in refused because the passkey's counter did not grow (ids only).
func (r *Passkeys) CloneWarning(ctx context.Context, userID string, credentialID []byte) error {
	actor, err := uuid.Parse(userID)
	if err != nil {
		return err
	}
	after, _ := json.Marshal(map[string]string{"credential_id": hex.EncodeToString(credentialID)})
	return audit.Append(ctx, r.pool, audit.Entry{Actor: actor, Action: "admin.clone_warning", EntityType: "user", EntityID: userID, After: after})
}

// List returns the account's passkeys.
func (r *Passkeys) List(ctx context.Context, userID string) ([]model.Passkey, error) {
	rows, err := r.q.ListPasskeys(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list passkeys: %w", err)
	}
	out := make([]model.Passkey, len(rows))
	for i, p := range rows {
		out[i] = model.Passkey{CredentialID: p.CredentialID, PublicKey: p.PublicKey, SignCount: uint32(p.SignCount), BackupEligible: p.BackupEligible, BackupState: p.BackupState} // #nosec G115 -- stored from a uint32
	}
	return out, nil
}

// Add stores a new passkey and audits it, for an ACTIVE account that still holds a role.
func (r *Passkeys) Add(ctx context.Context, userID string, p model.Passkey) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = r.inTx(ctx, userID, "passkey.register", p, func(q *sqlcdb.Queries) error {
		return q.InsertPasskey(ctx, sqlcdb.InsertPasskeyParams{ID: id.String(), UserID: userID, CredentialID: p.CredentialID, PublicKey: p.PublicKey,
			SignCount: int64(p.SignCount), BackupEligible: p.BackupEligible, BackupState: p.BackupState})
	})
	if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23505" { // credential_id is UNIQUE: this authenticator is enrolled already
		return model.ErrExists
	}
	return err
}

// Login records a passkey sign-in (counter, backup state, last use) and audits it, for an ACTIVE
// account that still holds a role, whose roles it returns.
func (r *Passkeys) Login(ctx context.Context, userID string, p model.Passkey) ([]string, error) {
	return r.inTx(ctx, userID, "admin.login", p, func(q *sqlcdb.Queries) error {
		n, err := q.TouchPasskey(ctx, sqlcdb.TouchPasskeyParams{SignCount: int64(p.SignCount), BackupState: p.BackupState, UserID: userID, CredentialID: p.CredentialID})
		if err == nil && n == 0 {
			return model.ErrNotFound
		}
		return err
	})
}

// StepUp records a passkey signature that authorized one dangerous write (counter, backup state, last use) and audits it.
func (r *Passkeys) StepUp(ctx context.Context, userID string, p model.Passkey) error {
	_, err := r.inTx(ctx, userID, "admin.step_up", p, func(q *sqlcdb.Queries) error {
		n, err := q.TouchPasskey(ctx, sqlcdb.TouchPasskeyParams{SignCount: int64(p.SignCount), BackupState: p.BackupState, UserID: userID, CredentialID: p.CredentialID})
		if err == nil && n == 0 {
			return model.ErrNotFound
		}
		return err
	})
	return err
}

// inTx locks the ACTIVE account, requires a role, runs write and appends the audit row, in one
// transaction; it returns the roles read under the lock.
func (r *Passkeys) inTx(ctx context.Context, userID, action string, p model.Passkey, write func(*sqlcdb.Queries) error) (roles []string, err error) {
	actor, err := uuid.Parse(userID)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := q.LockActiveUser(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
			return model.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		rows, err := q.ListStaffRoles(ctx, userID)
		if err != nil {
			return fmt.Errorf("list roles: %w", err)
		}
		if roles, _, err = staffRoles(rows); err != nil {
			return err
		}
		if err := write(q); err != nil {
			return fmt.Errorf("%s: %w", action, err)
		}
		after, _ := json.Marshal(map[string]string{"credential_id": hex.EncodeToString(p.CredentialID)})
		return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: action, EntityType: "user", EntityID: userID, After: after})
	})
	return roles, err
}
