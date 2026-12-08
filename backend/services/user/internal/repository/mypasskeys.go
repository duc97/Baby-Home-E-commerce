package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository/sqlcdb"
)

// PasskeysOf lists the passkeys of the actor's own account (any role, not only ADMIN).
func (r *Roles) PasskeysOf(ctx context.Context, actor uuid.UUID) ([]model.PasskeyInfo, error) {
	rows, err := r.q.ListPasskeyInfo(ctx, actor.String())
	if err != nil {
		return nil, fmt.Errorf("list passkeys: %w", err)
	}
	out := make([]model.PasskeyInfo, len(rows))
	for i, p := range rows {
		out[i] = model.PasskeyInfo{ID: p.ID, CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt, BackupEligible: p.BackupEligible, BackupState: p.BackupState}
		if p.Label != nil {
			out[i].Label = *p.Label
		}
	}
	return out, nil
}

// RevokePasskeyBy deletes one of the actor's own passkeys, never the last one (model.ErrLastPasskey), and audits it.
func (r *Roles) RevokePasskeyBy(ctx context.Context, actor uuid.UUID, id string) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := q.LockActiveUser(ctx, actor.String()); errors.Is(err, pgx.ErrNoRows) {
			return model.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		if n, err := q.CountPasskeys(ctx, actor.String()); err != nil {
			return err
		} else if n < 2 {
			return model.ErrLastPasskey
		}
		if n, err := q.DeletePasskey(ctx, sqlcdb.DeletePasskeyParams{ID: id, UserID: actor.String()}); err != nil {
			return err
		} else if n == 0 {
			return model.ErrNotFound
		}
		return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: "passkey.revoke", EntityType: "webauthn_credential", EntityID: id})
	})
}
