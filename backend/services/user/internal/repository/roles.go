package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository/sqlcdb"
)

// rolesLockKey is the advisory lock every role change takes (B4.6c): "no ADMIN yet", "the actor is an ADMIN" and
// "this is not the last ADMIN" must each hold until the change commits, so changes run one at a time.
const rolesLockKey = 0x4e4842_41444d // "NHB" "ADM"

// Roles changes staff roles. The command line's methods (Bootstrap, Revoke, EnrollCode) audit the actor
// uuid.Nil: no account stands behind it, and the request id on ctx says which run it was. The *By
// methods are the staff API's: the actor is an ADMIN account, checked in Postgres under the roles lock.
type Roles struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// NewRoles uses the pool.
func NewRoles(pool *pgxpool.Pool) *Roles { return &Roles{pool: pool, q: sqlcdb.New(pool)} }

// Bootstrap makes the ACTIVE account of phone (E.164) the first ADMIN, or answers model.ErrAdminExists
// when there is one, model.ErrNotFound when no ACTIVE account has the phone. The account's row is locked
// like every write of the user's, so a deletion cannot interleave. granted_by is the account itself
// (the column needs a real user); the audit row says it was the command line.
func (r *Roles) Bootstrap(ctx context.Context, phone string) (string, error) {
	return r.grantAdmin(ctx, phone, true)
}

// GrantAdmin is the command line's ADMIN grant with no second person (P3a): the operator's way to add the second
// admin, since no ADMIN can approve while there is only one. model.ErrRoleExists and model.ErrAdminLimit as for a grant.
func (r *Roles) GrantAdmin(ctx context.Context, phone string) (string, error) {
	return r.grantAdmin(ctx, phone, false)
}

func (r *Roles) grantAdmin(ctx context.Context, phone string, first bool) (userID string, err error) {
	err = r.locked(ctx, func(tx pgx.Tx, q *sqlcdb.Queries) error {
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
		if exists, err := q.AnyAdmin(ctx); err != nil {
			return fmt.Errorf("check admins: %w", err)
		} else if first && exists {
			return model.ErrAdminExists
		}
		userID = u.ID
		return grant(ctx, tx, q, uuid.Nil, uuid.MustParse(u.ID), u.ID, "ADMIN")
	})
	return userID, err
}

// Revoke removes role from the account of phone (E.164, any status), or answers model.ErrNotFound when
// there is no such account or it does not hold the role. Revoking the last ADMIN is allowed: it is the
// way out of a lost admin, and Bootstrap makes the next one. Revoking the account's last role also
// deletes its passkeys, in the same transaction (a passkey is for staff; this is how a stolen one is
// killed, and a later grant needs a new enrollment).
func (r *Roles) Revoke(ctx context.Context, phone, role string) (userID string, err error) {
	err = r.locked(ctx, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		u, err := q.GetUserByPhone(ctx, &phone)
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("get user by phone: %w", err)
		}
		userID = u.ID
		return revoke(ctx, tx, q, uuid.Nil, u.ID, role, false)
	})
	return userID, err
}

// EnrollCode checks that the ACTIVE account of phone holds a role and audits that the operator is
// about to hand it an enrollment code; the caller stores the code only after this commits (a failed
// store leaves a harmless audit row). model.ErrNotFound when there is no such staff account.
func (r *Roles) EnrollCode(ctx context.Context, phone string) (userID string, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		u, err := q.GetUserByPhone(ctx, &phone)
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("get user by phone: %w", err)
		}
		userID = u.ID
		return enroll(ctx, tx, q, uuid.Nil, u.ID)
	})
	return userID, err
}

// locked runs fn in a transaction that holds the roles lock.
func (r *Roles) locked(ctx context.Context, fn func(pgx.Tx, *sqlcdb.Queries) error) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.LockBootstrap(ctx, rolesLockKey); err != nil {
			return fmt.Errorf("lock roles: %w", err)
		}
		return fn(tx, q)
	})
}

// admin refuses an actor that is not an ACTIVE ADMIN in Postgres right now, whatever its token says,
// and locks its row (after the roles lock, like every other row lock) so it cannot be locked or closed before the change commits.
// A Nil actor is refused before the database: only the command line acts as nobody, and it has its own methods.
func admin(ctx context.Context, q *sqlcdb.Queries, actor uuid.UUID) error {
	if actor == uuid.Nil {
		return model.ErrUnauthenticated
	}
	if _, err := q.LockActiveUser(ctx, actor.String()); errors.Is(err, pgx.ErrNoRows) {
		return model.ErrForbidden
	} else if err != nil {
		return fmt.Errorf("lock actor: %w", err)
	}
	if ok, err := q.IsActiveAdmin(ctx, actor.String()); err != nil {
		return fmt.Errorf("check actor: %w", err)
	} else if !ok {
		return model.ErrForbidden
	}
	return nil
}

// GrantBy gives the ACTIVE account of phone (E.164) role on behalf of the ADMIN actor, and answers its
// id: model.ErrForbidden (actor), model.ErrNotFound (no such ACTIVE account), model.ErrRoleExists.
func (r *Roles) GrantBy(ctx context.Context, actor uuid.UUID, phone, role string) (userID string, err error) {
	if actor == uuid.Nil {
		return "", model.ErrUnauthenticated
	}
	err = r.locked(ctx, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		if err := admin(ctx, q, actor); err != nil {
			return err
		}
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
		userID = u.ID
		return grant(ctx, tx, q, actor, actor, u.ID, role)
	})
	return userID, err
}

// grant inserts the role (granted_by: who asked) and audits it as actor, under the roles lock with the target row locked.
func grant(ctx context.Context, tx pgx.Tx, q *sqlcdb.Queries, actor, grantedBy uuid.UUID, userID, role string) error {
	if role == "ADMIN" { // under the same lock as every role change, so two grants cannot both take the last place
		if n, err := q.CountAdmins(ctx); err != nil {
			return fmt.Errorf("count admins: %w", err)
		} else if n >= model.MaxAdmins {
			return model.ErrAdminLimit
		}
	}
	if err := q.InsertRole(ctx, sqlcdb.InsertRoleParams{UserID: userID, Role: role, GrantedBy: grantedBy.String()}); err != nil {
		if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23505" {
			return model.ErrRoleExists
		}
		return fmt.Errorf("insert role: %w", err)
	}
	after, _ := json.Marshal(map[string]string{"role": role, "granted_by": grantedBy.String()})
	return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: "role.grant", EntityType: "user", EntityID: userID, After: after})
}

// RevokeBy takes role from the account userID on behalf of the ADMIN actor, like Revoke but refusing
// (model.ErrLastAdmin) to leave no ADMIN at all: only the command line may.
func (r *Roles) RevokeBy(ctx context.Context, actor uuid.UUID, userID, role string) error {
	if actor == uuid.Nil {
		return model.ErrUnauthenticated
	}
	return r.locked(ctx, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		if err := admin(ctx, q, actor); err != nil {
			return err
		}
		return revoke(ctx, tx, q, actor, userID, role, true)
	})
}

// EnrollCodeBy is EnrollCode for the ADMIN actor and the account userID; the caller stores the code after it commits.
func (r *Roles) EnrollCodeBy(ctx context.Context, actor uuid.UUID, userID string) error {
	if actor == uuid.Nil {
		return model.ErrUnauthenticated
	}
	return r.locked(ctx, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		if err := admin(ctx, q, actor); err != nil {
			return err
		}
		return enroll(ctx, tx, q, actor, userID)
	})
}

// HoldsRoles is nil when the ACTIVE account actor holds every one of roles in Postgres right now,
// whatever its token says; model.ErrForbidden otherwise. No roles at all is no staff.
func (r *Roles) HoldsRoles(ctx context.Context, actor uuid.UUID, roles []string) error {
	roles = slices.Compact(slices.Sorted(slices.Values(roles)))
	if actor == uuid.Nil || len(roles) == 0 {
		return model.ErrUnauthenticated
	}
	n, err := r.q.CountHeldRoles(ctx, sqlcdb.CountHeldRolesParams{UserID: actor.String(), Roles: roles})
	if err != nil {
		return fmt.Errorf("count held roles: %w", err)
	}
	if int(n) != len(roles) {
		return model.ErrForbidden
	}
	return nil
}

// ListStaff lists the accounts that hold roles, for the ADMIN actor.
func (r *Roles) ListStaff(ctx context.Context, actor uuid.UUID) ([]model.StaffMember, error) {
	if err := admin(ctx, r.q, actor); err != nil {
		return nil, err
	}
	rows, err := r.q.ListStaff(ctx)
	if err != nil {
		return nil, fmt.Errorf("list staff: %w", err)
	}
	var out []model.StaffMember
	for _, row := range rows {
		if n := len(out); n == 0 || out[n-1].UserID != row.ID {
			m := model.StaffMember{UserID: row.ID, Passkeys: int(row.Passkeys)}
			if row.PhoneE164 != nil {
				m.Phone = *row.PhoneE164
			}
			if row.FullName != nil {
				m.FullName = *row.FullName
			}
			out = append(out, m)
		}
		last := &out[len(out)-1]
		last.Roles = append(last.Roles, model.RoleGrant{Role: row.Role, GrantedAt: row.GrantedAt})
	}
	return out, nil
}

// RevealBy returns one staff member's phone and name for the ADMIN actor, after appending the pii.reveal audit row:
// no row, no data.
func (r *Roles) RevealBy(ctx context.Context, actor uuid.UUID, userID string) (model.StaffMember, error) {
	ms, err := r.ListStaff(ctx, actor)
	if err != nil {
		return model.StaffMember{}, err
	}
	i := slices.IndexFunc(ms, func(m model.StaffMember) bool { return m.UserID == userID })
	if i < 0 {
		return model.StaffMember{}, model.ErrNotFound
	}
	if err := audit.Append(ctx, r.pool, audit.Entry{Actor: actor, Action: "pii.reveal", EntityType: "user", EntityID: userID}); err != nil {
		return model.StaffMember{}, err
	}
	return ms[i], nil
}

// ActiveUsersByPhone returns the ids of the ACTIVE accounts that have these phones (E.164) by phone, for the ADMIN actor.
func (r *Roles) ActiveUsersByPhone(ctx context.Context, actor uuid.UUID, phones []string) (map[string]string, error) {
	if err := admin(ctx, r.q, actor); err != nil {
		return nil, err
	}
	rows, err := r.q.ListActiveUsersByPhone(ctx, phones)
	if err != nil {
		return nil, fmt.Errorf("list users by phone: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		if row.PhoneE164 != nil {
			out[*row.PhoneE164] = row.ID
		}
	}
	return out, nil
}

// revoke is the body of Revoke and RevokeBy: it deletes the role, audits it as actor, refuses
// (keepAdmin) to remove the last ADMIN, and on the account's last role deletes its passkeys.
func revoke(ctx context.Context, tx pgx.Tx, q *sqlcdb.Queries, actor uuid.UUID, userID, role string, keepAdmin bool) error {
	if _, err := q.LockUser(ctx, userID); errors.Is(err, pgx.ErrNoRows) { // users is never hard-deleted: only an unknown id gets here
		return model.ErrNotFound
	} else if err != nil {
		return fmt.Errorf("lock user: %w", err)
	}
	g, err := q.DeleteRole(ctx, sqlcdb.DeleteRoleParams{UserID: userID, Role: role})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.ErrNotFound
	} else if err != nil {
		return fmt.Errorf("delete role: %w", err)
	}
	if keepAdmin && role == "ADMIN" {
		if has, err := q.AnyActiveAdmin(ctx); err != nil {
			return fmt.Errorf("check admins: %w", err)
		} else if !has {
			return model.ErrLastAdmin
		}
	}
	before, _ := json.Marshal(map[string]any{"role": role, "granted_by": g.GrantedBy, "granted_at": g.GrantedAt})
	if err := audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: "role.revoke", EntityType: "user", EntityID: userID, Before: before}); err != nil {
		return err
	}
	ev := &eventsv1.RoleRevoked{EventId: uuid.Must(uuid.NewV7()).String(), OccurredAt: timestamppb.Now(), UserId: userID, Role: role}
	if err := outbox.Append(ctx, tx, "user", userID, "user.role_revoked", ev); err != nil { // catalog and order void this account's waiting requests
		return err
	}
	if left, err := q.CountRoles(ctx, userID); err != nil || left > 0 {
		return err
	}
	n, err := q.DeletePasskeys(ctx, userID)
	if err != nil || n == 0 {
		return err
	}
	before, _ = json.Marshal(map[string]int64{"credentials": n})
	return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: "passkey.revoke_all", EntityType: "user", EntityID: userID, Before: before})
}

// enroll is the body of EnrollCode and EnrollCodeBy: the account must be ACTIVE and hold a role.
func enroll(ctx context.Context, tx pgx.Tx, q *sqlcdb.Queries, actor uuid.UUID, userID string) error {
	if _, err := q.LockActiveUser(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
		return model.ErrNotFound
	} else if err != nil {
		return fmt.Errorf("lock user: %w", err)
	}
	if n, err := q.CountRoles(ctx, userID); err != nil {
		return fmt.Errorf("count roles: %w", err)
	} else if n == 0 {
		return model.ErrNotFound
	}
	return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: "passkey.enroll_code", EntityType: "user", EntityID: userID})
}
