package repository

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository/sqlcdb"
)

// PageSize is how many vouchers a page of the staff list holds.
const PageSize = 50

// Vouchers returns the vouchers with this id or code (either may be empty) in this status ("" = any), newest first,
// after the page token's cursor; a page holds PageSize and next is the token of the one after it ("" at the end).
func (r *Order) Vouchers(ctx context.Context, id, code, status, token string) (out []model.Voucher, next string, err error) {
	p := sqlcdb.FindVouchersParams{Status: status, MaxRows: PageSize + 1}
	if id != "" {
		p.ID = &id
	}
	if code != "" {
		p.Code = &code
	}
	if p.AfterAt, p.AfterID, err = cursorOf(token); err != nil {
		return nil, "", err
	}
	rows, err := r.q.FindVouchers(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("find vouchers: %w", err)
	}
	if len(rows) > PageSize {
		next, rows = tokenOf(rows[PageSize-1].CreatedAt, rows[PageSize-1].ID), rows[:PageSize]
	}
	for _, v := range rows {
		out = append(out, model.Voucher{ID: v.ID, Code: v.Code, Kind: v.Kind, Value: v.Value, MaxDiscount: v.MaxDiscount, MinOrder: v.MinOrderTotal, StartsAt: v.StartsAt, EndsAt: v.EndsAt,
			UsageLimit: v.UsageLimit, UsedCount: v.UsedCount, PerUserLimit: v.PerUserLimit, Public: v.IsPublic, CreatedAt: v.CreatedAt, AssignedCount: v.AssignedCount, Ended: v.Ended})
	}
	return out, next, nil
}

// cursorOf reads a page token ("" = the first page) into the keyset it stands for.
func cursorOf(token string) (*time.Time, *string, error) {
	if token == "" {
		return nil, nil, nil
	}
	raw, derr := base64.RawURLEncoding.DecodeString(token)
	at, id, ok := strings.Cut(string(raw), ",")
	t, terr := time.Parse(time.RFC3339Nano, at)
	if derr != nil || !ok || terr != nil || uuid.Validate(id) != nil {
		return nil, nil, fmt.Errorf("%w: page token", model.ErrInvalidArgument)
	}
	return &t, &id, nil
}

// tokenOf is the page token of the page after the row (at, id).
func tokenOf(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "," + id))
}

// write runs fn in a transaction; it returns whether fn changed anything, and only then is audited. The audit row
// commits with the change.
func (r *Order) write(ctx context.Context, e audit.Entry, fn func(q *sqlcdb.Queries) (int64, error)) (bool, error) {
	return r.writeTx(ctx, e, func(_ pgx.Tx, q *sqlcdb.Queries) (int64, error) { return fn(q) })
}

// writeTx is write for a change that also needs the transaction itself (an outbox row).
func (r *Order) writeTx(ctx context.Context, e audit.Entry, fn func(tx pgx.Tx, q *sqlcdb.Queries) (int64, error)) (bool, error) {
	changed := false
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		n, err := fn(tx, r.q.WithTx(tx))
		if err != nil || n == 0 {
			return err
		}
		changed = true
		return audit.Append(ctx, tx, e)
	})
	return changed, err
}

// CreateVoucher inserts the voucher; false when its id exists already (the caller compares). A code that is taken
// is model.ErrCodeTaken.
func (r *Order) CreateVoucher(ctx context.Context, actor uuid.UUID, v model.Voucher) (bool, error) {
	e := audit.Entry{Actor: actor, Action: "voucher.create", EntityType: "voucher", EntityID: v.ID, After: voucherAudit(v)}
	changed, err := r.write(ctx, e, func(q *sqlcdb.Queries) (int64, error) { return insertVoucher(ctx, q, v) })
	return changed, wrap("create voucher", err)
}

// voucherAudit is what the audit row of a voucher create says.
func voucherAudit(v model.Voucher) json.RawMessage {
	return jsonOf(map[string]any{"code": v.Code, "kind": v.Kind, "value": v.Value, "public": v.Public})
}

// insertVoucher inserts the voucher, 0 rows when its id exists; a code that is taken is model.ErrCodeTaken.
func insertVoucher(ctx context.Context, q *sqlcdb.Queries, v model.Voucher) (int64, error) {
	n, err := q.InsertVoucher(ctx, sqlcdb.InsertVoucherParams{ID: v.ID, Code: v.Code, Kind: v.Kind, Value: v.Value, MaxDiscount: v.MaxDiscount, MinOrderTotal: v.MinOrder,
		StartsAt: v.StartsAt, EndsAt: v.EndsAt, UsageLimit: v.UsageLimit, PerUserLimit: v.PerUserLimit, IsPublic: v.Public})
	if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "vouchers_code_key" {
		return 0, model.ErrCodeTaken
	}
	return n, err
}

// EndVoucher ends the voucher now; false when it had ended (or does not exist: the caller reads it first).
func (r *Order) EndVoucher(ctx context.Context, actor uuid.UUID, id string) (bool, error) {
	changed, err := r.write(ctx, audit.Entry{Actor: actor, Action: "voucher.end", EntityType: "voucher", EntityID: id},
		func(q *sqlcdb.Queries) (int64, error) { return q.EndVoucher(ctx, id) })
	return changed, wrap("end voucher", err)
}

// RaiseVoucherLimit sets a higher limit; false when nothing was lower than limit.
func (r *Order) RaiseVoucherLimit(ctx context.Context, actor uuid.UUID, id string, limit int32) (bool, error) {
	changed, err := r.write(ctx, audit.Entry{Actor: actor, Action: "voucher.usage_limit", EntityType: "voucher", EntityID: id, After: jsonOf(map[string]any{"usage_limit": limit})},
		func(q *sqlcdb.Queries) (int64, error) {
			return q.RaiseVoucherLimit(ctx, sqlcdb.RaiseVoucherLimitParams{ID: id, UsageLimit: &limit})
		})
	return changed, wrap("raise voucher limit", err)
}

// AssignVoucher gives a private voucher that has not ended to the accounts and returns how many were new. The audit row
// names the accounts: who gave a voucher to whom is the question about private vouchers (ids only, §10).
func (r *Order) AssignVoucher(ctx context.Context, actor uuid.UUID, id string, userIDs []string) (int32, error) {
	var n int64
	_, err := r.write(ctx, audit.Entry{Actor: actor, Action: "voucher.assign", EntityType: "voucher", EntityID: id, After: jsonOf(map[string]any{"user_ids": userIDs})},
		func(q *sqlcdb.Queries) (int64, error) {
			var err error
			n, err = q.AssignVoucher(ctx, sqlcdb.AssignVoucherParams{ID: id, UserIds: userIDs})
			return n, err
		})
	return int32(n), wrap("assign voucher", err) // #nosec G115 -- at most 500 accounts
}

// UnassignVoucher takes the voucher back from the accounts and returns how many had it.
func (r *Order) UnassignVoucher(ctx context.Context, actor uuid.UUID, id string, userIDs []string) (int32, error) {
	var n int64
	_, err := r.write(ctx, audit.Entry{Actor: actor, Action: "voucher.unassign", EntityType: "voucher", EntityID: id, Before: jsonOf(map[string]any{"user_ids": userIDs})},
		func(q *sqlcdb.Queries) (int64, error) {
			var err error
			n, err = q.UnassignVoucher(ctx, sqlcdb.UnassignVoucherParams{VoucherID: id, UserIds: userIDs})
			return n, err
		})
	return int32(n), wrap("unassign voucher", err) // #nosec G115 -- at most 500 accounts
}

// ListGiftRules returns the rules with this id (or all) in this status, newest first.
func (r *Order) ListGiftRules(ctx context.Context, id, status string) ([]model.GiftRule, error) {
	p := sqlcdb.FindGiftRulesParams{Status: status}
	if id != "" {
		p.ID = &id
	}
	rows, err := r.q.FindGiftRules(ctx, p)
	out := make([]model.GiftRule, len(rows))
	for i, g := range rows {
		out[i] = model.GiftRule{ID: g.ID, Name: g.Name, TriggerSku: g.TriggerSkuID, GiftSku: g.GiftSkuID, MinOrder: g.MinOrderTotal, Qty: g.GiftQty, StartsAt: g.StartsAt, EndsAt: g.EndsAt}
	}
	return out, wrap("find gift rules", err)
}

// CreateGiftRule inserts the rule unless its id exists (false: the caller compares), under a lock that keeps the
// number of different gifts in force or scheduled within maxGifts (model.ErrTooManyGifts).
func (r *Order) CreateGiftRule(ctx context.Context, actor uuid.UUID, g model.GiftRule, maxGifts int32) (bool, error) {
	changed, err := r.write(ctx, audit.Entry{Actor: actor, Action: "gift_rule.create", EntityType: "gift_rule", EntityID: g.ID, After: jsonOf(map[string]any{"name": g.Name, "gift_sku_id": g.GiftSku, "gift_qty": g.Qty})},
		func(q *sqlcdb.Queries) (int64, error) {
			if err := q.LockGiftRules(ctx); err != nil {
				return 0, err
			}
			if n, err := q.CountGiftSkus(ctx, g.GiftSku); err != nil || n >= maxGifts {
				if err == nil {
					err = model.ErrTooManyGifts
				}
				return 0, err
			}
			return q.InsertGiftRule(ctx, sqlcdb.InsertGiftRuleParams{ID: g.ID, Name: g.Name, TriggerSkuID: g.TriggerSku, MinOrderTotal: g.MinOrder, GiftSkuID: g.GiftSku, GiftQty: g.Qty, StartsAt: g.StartsAt, EndsAt: g.EndsAt})
		})
	return changed, wrap("create gift rule", err)
}

// EndGiftRule ends the rule now; false when it had ended.
func (r *Order) EndGiftRule(ctx context.Context, actor uuid.UUID, id string) (bool, error) {
	changed, err := r.write(ctx, audit.Entry{Actor: actor, Action: "gift_rule.end", EntityType: "gift_rule", EntityID: id},
		func(q *sqlcdb.Queries) (int64, error) { return q.EndGiftRule(ctx, id) })
	return changed, wrap("end gift rule", err)
}

// jsonOf is the audit's before/after: ids, enums and numbers only, so it cannot fail to marshal.
func jsonOf(v map[string]any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
