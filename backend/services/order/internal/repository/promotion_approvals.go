package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository/sqlcdb"
)

// RequestVoucher files the voucher change action ("voucher.create": the whole voucher; "voucher.usage_limit": its ID and UsageLimit)
// for a second ADMIN and returns the request id.
func (r *Order) RequestVoucher(ctx context.Context, actor uuid.UUID, action string, v model.Voucher) (string, error) {
	id := uuid.Must(uuid.NewV7()).String()
	payload, _ := json.Marshal(v)
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := r.q.WithTx(tx).InsertPendingVoucher(ctx, sqlcdb.InsertPendingVoucherParams{ID: id, Action: action, VoucherID: v.ID, Payload: payload, RequestedBy: actor.String()}); err != nil {
			return err
		}
		return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: "voucher.request", EntityType: "pending_voucher_action", EntityID: id,
			After: jsonOf(map[string]any{"action": action, "voucher_id": v.ID, "code": v.Code, "kind": v.Kind, "value": v.Value, "usage_limit": v.UsageLimit})})
	})
	return id, wrap("request voucher", err)
}

// decide locks the open request id for an ADMIN other than its requester (model.ErrOwnRequest), calls apply, and closes the request
// as status in the same transaction. A request that is not there, is decided or has expired is model.ErrNotFound.
func (r *Order) decide(ctx context.Context, actor uuid.UUID, id, status string, apply func(pgx.Tx, *sqlcdb.Queries, model.PendingVoucher) error) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		p, err := q.LockPendingVoucher(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.Live {
			return model.ErrNotFound
		}
		if err != nil {
			return err
		}
		if p.RequestedBy == actor.String() {
			return model.ErrOwnRequest
		}
		pv := model.PendingVoucher{ID: p.ID, Action: p.Action, VoucherID: p.VoucherID}
		if err := json.Unmarshal(p.Payload, &pv.Voucher); err != nil {
			return fmt.Errorf("pending payload: %w", err)
		}
		if err := apply(tx, q, pv); err != nil {
			return err
		}
		by := actor.String()
		if err := q.DecidePendingVoucher(ctx, sqlcdb.DecidePendingVoucherParams{ID: id, Status: status, DecidedBy: &by}); err != nil {
			return err
		}
		return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: map[string]string{"EXECUTED": "voucher.approve", "REJECTED": "voucher.reject"}[status],
			EntityType: "pending_voucher_action", EntityID: id, After: jsonOf(map[string]any{"status": status})})
	})
}

// ApproveVoucher applies request id as an ADMIN other than the requester, in the transaction that closes it, and audits the change as the approver.
// A code taken meanwhile (CODE_TAKEN) or a voucher whose limit is not lower than the request's (USAGE_LIMIT_DECREASE) leaves the request open.
func (r *Order) ApproveVoucher(ctx context.Context, actor uuid.UUID, id string) (voucherID string, err error) {
	err = r.decide(ctx, actor, id, "EXECUTED", func(tx pgx.Tx, q *sqlcdb.Queries, p model.PendingVoucher) error {
		voucherID = p.VoucherID
		v := p.Voucher
		if p.Action == "voucher.usage_limit" {
			n, err := q.RaiseVoucherLimit(ctx, sqlcdb.RaiseVoucherLimitParams{ID: voucherID, UsageLimit: &v.UsageLimit})
			if err == nil && n == 0 {
				err = model.ErrUsageLimitDecrease
			}
			if err != nil {
				return err
			}
			return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: "voucher.usage_limit", EntityType: "voucher", EntityID: voucherID, After: jsonOf(map[string]any{"usage_limit": v.UsageLimit})})
		}
		n, err := insertVoucher(ctx, q, v)
		if err == nil && n == 0 {
			err = model.ErrVoucherIDReused
		}
		if err != nil {
			return err
		}
		return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: "voucher.create", EntityType: "voucher", EntityID: voucherID, After: voucherAudit(v)})
	})
	return voucherID, wrap("approve voucher", err)
}

// RejectVoucher closes request id without applying it, as an ADMIN other than the requester.
func (r *Order) RejectVoucher(ctx context.Context, actor uuid.UUID, id string) error {
	return wrap("reject voucher", r.decide(ctx, actor, id, "REJECTED", func(pgx.Tx, *sqlcdb.Queries, model.PendingVoucher) error { return nil }))
}

// PendingVouchers lists the requests still open.
func (r *Order) PendingVouchers(ctx context.Context) ([]model.PendingVoucher, error) {
	rows, err := r.q.ListPendingVouchers(ctx)
	out := make([]model.PendingVoucher, len(rows))
	for i, p := range rows {
		out[i] = model.PendingVoucher{ID: p.ID, Action: p.Action, VoucherID: p.VoucherID, RequestedBy: p.RequestedBy, RequestedAt: p.RequestedAt, ExpiresAt: p.ExpiresAt}
		if err == nil {
			err = json.Unmarshal(p.Payload, &out[i].Voucher)
		}
	}
	return out, wrap("list pending vouchers", err)
}

// VoidPendingBy voids the open voucher requests that userID filed up to upTo: userID is no longer an ADMIN (user.role_revoked).
func (r *Order) VoidPendingBy(ctx context.Context, tx pgx.Tx, userID string, upTo time.Time) error {
	n, err := r.q.WithTx(tx).VoidPendingVouchersBy(ctx, sqlcdb.VoidPendingVouchersByParams{RequestedBy: userID, UpTo: upTo})
	if err != nil || n == 0 {
		return err
	}
	return audit.Append(ctx, tx, audit.Entry{Actor: uuid.MustParse(userID), Action: "voucher.void", EntityType: "user", EntityID: userID, After: jsonOf(map[string]any{"voided": n})})
}
