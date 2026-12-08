package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository/sqlcdb"
)

// RequestBy records that the ADMIN actor wants action done to userID (role: for the role actions); a second ADMIN must approve.
func (r *Roles) RequestBy(ctx context.Context, actor uuid.UUID, action, userID, role string) (id string, err error) {
	if actor == uuid.Nil {
		return "", model.ErrUnauthenticated
	}
	id = uuid.Must(uuid.NewV7()).String()
	err = r.locked(ctx, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		if err := admin(ctx, q, actor); err != nil {
			return err
		}
		if _, err := q.LockUser(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
			return model.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		var rp *string
		if role != "" {
			rp = &role
		}
		if err := q.InsertPending(ctx, sqlcdb.InsertPendingParams{ID: id, Action: action, TargetUser: userID, Role: rp, RequestedBy: actor.String()}); err != nil {
			return fmt.Errorf("insert pending: %w", err)
		}
		return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: "admin.request", EntityType: "pending_admin_action", EntityID: id, After: pendingJSON(action, userID, role)})
	})
	return id, err
}

// ListPendingBy lists the requests still open, for the ADMIN actor.
func (r *Roles) ListPendingBy(ctx context.Context, actor uuid.UUID) ([]model.PendingAction, error) {
	if err := admin(ctx, r.q, actor); err != nil {
		return nil, err
	}
	rows, err := r.q.ListPending(ctx)
	if err != nil {
		return nil, fmt.Errorf("list pending: %w", err)
	}
	out := make([]model.PendingAction, len(rows))
	for i, p := range rows {
		out[i] = model.PendingAction{ID: p.ID, Action: p.Action, TargetUser: p.TargetUser, RequestedBy: p.RequestedBy, RequestedAt: p.RequestedAt, ExpiresAt: p.ExpiresAt}
		if p.Role != nil {
			out[i].Role = *p.Role
		}
	}
	return out, nil
}

// ApproveBy runs request id as the second ADMIN actor, in this transaction: model.ErrNotFound when it is gone, decided or
// expired or its requester is no longer an ADMIN, model.ErrForbidden when actor asked for it. The change is audited as actor, the request's own row names both.
func (r *Roles) ApproveBy(ctx context.Context, actor uuid.UUID, id string) (p model.PendingAction, err error) {
	err = r.decide(ctx, actor, id, "EXECUTED", func(tx pgx.Tx, q *sqlcdb.Queries, row sqlcdb.LockPendingRow) error {
		if ok, err := q.IsActiveAdmin(ctx, row.RequestedBy); err != nil {
			return fmt.Errorf("check requester: %w", err)
		} else if !ok { // the requester lost ADMIN since: their request is void, reject it instead
			return model.ErrNotFound
		}
		p = model.PendingAction{ID: id, Action: row.Action, TargetUser: row.TargetUser, RequestedBy: row.RequestedBy}
		if row.Role != nil {
			p.Role = *row.Role
		}
		switch row.Action {
		case "role.grant":
			if _, err := q.LockActiveUser(ctx, row.TargetUser); errors.Is(err, pgx.ErrNoRows) {
				return model.ErrNotFound
			} else if err != nil {
				return fmt.Errorf("lock user: %w", err)
			}
			return grant(ctx, tx, q, actor, uuid.MustParse(row.RequestedBy), row.TargetUser, p.Role)
		case "role.revoke":
			return revoke(ctx, tx, q, actor, row.TargetUser, p.Role, true)
		default:
			return enroll(ctx, tx, q, actor, row.TargetUser)
		}
	})
	return p, err
}

// RejectBy closes request id without running it, for another ADMIN than the requester.
func (r *Roles) RejectBy(ctx context.Context, actor uuid.UUID, id string) error {
	return r.decide(ctx, actor, id, "REJECTED", func(pgx.Tx, *sqlcdb.Queries, sqlcdb.LockPendingRow) error { return nil })
}

func (r *Roles) decide(ctx context.Context, actor uuid.UUID, id, status string, run func(pgx.Tx, *sqlcdb.Queries, sqlcdb.LockPendingRow) error) error {
	if actor == uuid.Nil {
		return model.ErrUnauthenticated
	}
	return r.locked(ctx, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		if err := admin(ctx, q, actor); err != nil {
			return err
		}
		row, err := q.LockPending(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (row.Status != "PENDING" || !row.Live) {
			return model.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("lock pending: %w", err)
		}
		if row.RequestedBy == actor.String() {
			return model.ErrForbidden
		}
		if err := run(tx, q, row); err != nil {
			return err
		}
		if err := q.DecidePending(ctx, sqlcdb.DecidePendingParams{ID: id, Status: status, DecidedBy: ptr(actor.String())}); err != nil {
			return fmt.Errorf("decide pending: %w", err)
		}
		action := "admin.approve"
		if status == "REJECTED" {
			action = "admin.reject"
		}
		role := ""
		if row.Role != nil {
			role = *row.Role
		}
		return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: action, EntityType: "pending_admin_action", EntityID: id, After: pendingJSON(row.Action, row.TargetUser, role, "requested_by", row.RequestedBy)})
	})
}

func pendingJSON(action, target, role string, extra ...string) []byte {
	m := map[string]string{"action": action, "target": target, "role": role}
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i]] = extra[i+1]
	}
	b, _ := json.Marshal(m)
	return b
}

func ptr[T any](v T) *T { return &v }
