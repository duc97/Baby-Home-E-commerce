package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

// PromotionStore is the vouchers and gift rules as the staff API needs them (repository.Order).
type PromotionStore interface {
	Vouchers(ctx context.Context, id, code, status, token string) ([]model.Voucher, string, error)
	CreateVoucher(ctx context.Context, actor uuid.UUID, v model.Voucher) (bool, error)
	EndVoucher(ctx context.Context, actor uuid.UUID, id string) (bool, error)
	RaiseVoucherLimit(ctx context.Context, actor uuid.UUID, id string, limit int32) (bool, error)
	RequestVoucher(ctx context.Context, actor uuid.UUID, action string, v model.Voucher) (string, error)
	ApproveVoucher(ctx context.Context, actor uuid.UUID, id string) (voucherID string, err error)
	RejectVoucher(ctx context.Context, actor uuid.UUID, id string) error
	PendingVouchers(ctx context.Context) ([]model.PendingVoucher, error)
	AssignVoucher(ctx context.Context, actor uuid.UUID, id string, userIDs []string) (int32, error)
	UnassignVoucher(ctx context.Context, actor uuid.UUID, id string, userIDs []string) (int32, error)
	ListGiftRules(ctx context.Context, id, status string) ([]model.GiftRule, error)
	CreateGiftRule(ctx context.Context, actor uuid.UUID, g model.GiftRule, maxGifts int32) (bool, error)
	EndGiftRule(ctx context.Context, actor uuid.UUID, id string) (bool, error)
	FlashSale(ctx context.Context, id string) (model.FlashSale, error)
	FlashSales(ctx context.Context) ([]model.FlashSale, error)
	CreateFlashSale(ctx context.Context, actor uuid.UUID, s model.FlashSale) (bool, error)
	EndFlashSale(ctx context.Context, actor uuid.UUID, id string) (bool, error)
	DiscardFlashSale(ctx context.Context, actor uuid.UUID, id, reason string) error
}

// SkuCatalog is what the rules ask of catalog: of the SKUs that exist, which are promotion_restricted.
type SkuCatalog interface {
	Restricted(ctx context.Context, skuIDs []string) (map[string]bool, error)
	// ScheduleFlashSale has catalog show the sale prices; its refusals are the model.Reason values the service discards on.
	ScheduleFlashSale(ctx context.Context, id string, items []model.FlashItem, start, end time.Time) error
}

// PromotionAdmin is what the staff may do with vouchers and gift rules. Terms never change after the create (two
// shoppers with the same code must get the same terms): a voucher can be ended and given more uses, nothing else.
type PromotionAdmin struct {
	store  PromotionStore
	skus   SkuCatalog
	now    func() time.Time
	limits ApprovalLimits
}

// ApprovalLimits are the thresholds from which a voucher change is only filed for a second ADMIN (docs/admin-security-plan.html §5, P3b):
// a fixed discount of FixedVND or more per use, a percent of PercentBP (the percent times 100) or more, a limit of Uses or more, no limit,
// or a worst case (discount per use, the percent's cap, times the uses) of BudgetVND or more: many small vouchers cannot add up unseen.
type ApprovalLimits struct {
	FixedVND, PercentBP, BudgetVND int64
	Uses                           int32
}

// DefaultApproval is the project's decision: 500,000 VND, 50 %, 1,000 uses.
var DefaultApproval = ApprovalLimits{FixedVND: 500_000, PercentBP: 5000, BudgetVND: 50_000_000, Uses: 1000}

func (l ApprovalLimits) over(v model.Voucher) bool {
	return v.UsageLimit == 0 || v.UsageLimit >= l.Uses || v.Kind == "FIXED" && v.Value >= l.FixedVND || v.Kind == "PERCENT" && v.Value >= l.PercentBP || l.exposed(v, v.UsageLimit)
}

// exposed: the most v can give away in uses uses (a percent without a cap counts as nothing: its size is the order's).
func (l ApprovalLimits) exposed(v model.Voucher, uses int32) bool {
	per := v.MaxDiscount
	if v.Kind == "FIXED" {
		per = v.Value
	}
	return per*int64(uses) >= l.BudgetVND
}

// WithApproval sets the thresholds; a zero one keeps the default (a threshold of 0 would put every voucher in the queue).
func (a *PromotionAdmin) WithApproval(l ApprovalLimits) *PromotionAdmin {
	a.limits = ApprovalLimits{cmp.Or(l.FixedVND, a.limits.FixedVND), cmp.Or(l.PercentBP, a.limits.PercentBP), cmp.Or(l.BudgetVND, a.limits.BudgetVND), cmp.Or(l.Uses, a.limits.Uses)}
	return a
}

// NewPromotionAdmin returns the staff use cases over the ports.
func NewPromotionAdmin(store PromotionStore, skus SkuCatalog, now func() time.Time) *PromotionAdmin {
	return &PromotionAdmin{store: store, skus: skus, now: now, limits: DefaultApproval}
}

const (
	maxGiftSkus  = 10 // different gifts in force or scheduled: no cart gets more than this many gift lines
	maxAssignees = 500
	startSlack   = 5 * time.Minute // a start a little in the past is a client clock, not a back-dated voucher
	maxPeriod    = 365 * 24 * time.Hour
)

func invalid(what string) error { return fmt.Errorf("%w: %s", model.ErrInvalidArgument, what) }

// stored reads one voucher, model.ErrNotFound when there is none.
func (a *PromotionAdmin) stored(ctx context.Context, id, code string) (model.Voucher, error) {
	if id == "" && code == "" || id != "" && !canonical(id) {
		return model.Voucher{}, invalid("id or code")
	}
	vs, _, err := a.store.Vouchers(ctx, id, code, "", "")
	if err == nil && len(vs) == 0 {
		err = model.ErrNotFound
	}
	if err != nil {
		return model.Voucher{}, err
	}
	return vs[0], nil
}

// CreateVoucher creates the voucher, or returns the one with this id when the same voucher was sent before. The
// terms are compared; the period and the limit are not, an end or a raised limit may have changed them since.
func (a *PromotionAdmin) CreateVoucher(ctx context.Context, actor uuid.UUID, v model.Voucher) (model.Voucher, error) {
	v.Code, v.StartsAt, v.EndsAt = strings.ToUpper(strings.TrimSpace(v.Code)), v.StartsAt.UTC().Truncate(time.Microsecond), v.EndsAt.UTC().Truncate(time.Microsecond)
	switch {
	case !canonical(v.ID), !voucherCode.MatchString(v.Code):
		return v, invalid("voucher id or code")
	case v.Kind == "FREE_SHIPPING":
		return v, model.ErrKindNotSupported // the shipping fee is 0: such a voucher would never apply
	case v.Kind == "FIXED" && (v.Value < 1000 || v.Value > 10_000_000 || v.MaxDiscount != 0),
		v.Kind == "PERCENT" && (v.Value < 100 || v.Value > 5000 || v.MaxDiscount < 1000 || v.MaxDiscount > 10_000_000),
		v.Kind != "FIXED" && v.Kind != "PERCENT":
		return v, invalid("kind, value or max discount")
	case v.MinOrder < 0 || v.MinOrder > 100_000_000, v.PerUserLimit < 1 || v.PerUserLimit > 100, v.UsageLimit < 0 || v.UsageLimit > 1_000_000:
		return v, invalid("minimum order or limits")
	case !v.EndsAt.After(v.StartsAt) || v.EndsAt.Sub(v.StartsAt) > maxPeriod:
		return v, invalid("period")
	}
	if old, err := a.stored(ctx, v.ID, ""); err == nil {
		return old, sameVoucher(old, v)
	} else if !errors.Is(err, model.ErrNotFound) {
		return v, err
	}
	if v.StartsAt.Before(a.now().Add(-startSlack)) {
		return v, invalid("start in the past")
	}
	if a.limits.over(v) { // only filed: another ADMIN creates it; a code taken now is refused now, not at the approval
		if _, err := a.stored(ctx, "", v.Code); err == nil {
			return v, model.ErrCodeTaken
		} else if !errors.Is(err, model.ErrNotFound) {
			return v, err
		}
		id, err := a.store.RequestVoucher(ctx, actor, "voucher.create", v)
		return model.Voucher{PendingID: id}, err
	}
	changed, err := a.store.CreateVoucher(ctx, actor, v)
	if err != nil {
		return v, err
	}
	got, err := a.stored(ctx, v.ID, "")
	if err == nil && !changed { // the same id was created meanwhile: by the same voucher, or by another
		err = sameVoucher(got, v)
	}
	return got, err
}

// sameVoucher is nil when stored has the terms that were sent. The period and the limit are not compared: an end or
// a raised limit may have changed them since.
func sameVoucher(stored, sent model.Voucher) error {
	if stored.Code != sent.Code || stored.Kind != sent.Kind || stored.Value != sent.Value || stored.MaxDiscount != sent.MaxDiscount || stored.MinOrder != sent.MinOrder ||
		stored.PerUserLimit != sent.PerUserLimit || stored.Public != sent.Public {
		return model.ErrVoucherIDReused
	}
	return nil
}

// EndVoucher ends the voucher now; ending an ended one answers it as it is.
func (a *PromotionAdmin) EndVoucher(ctx context.Context, actor uuid.UUID, id string) (model.Voucher, error) {
	if !canonical(id) {
		return model.Voucher{}, invalid("id")
	}
	if _, err := a.store.EndVoucher(ctx, actor, id); err != nil { // 0 rows when it ended or is not there: stored says which
		return model.Voucher{}, err
	}
	return a.stored(ctx, id, "")
}

// SetUsageLimit raises the limit on uses to limit; the same limit again changes nothing, a lower one (or any number
// for a voucher without a limit) is refused.
func (a *PromotionAdmin) SetUsageLimit(ctx context.Context, actor uuid.UUID, id string, limit int32) (model.Voucher, error) {
	if limit < 1 || limit > 1_000_000 {
		return model.Voucher{}, invalid("usage limit")
	}
	v, err := a.stored(ctx, id, "")
	if err != nil {
		return v, err
	}
	if v.UsageLimit == limit {
		return v, nil
	}
	if v.UsageLimit == 0 || limit < v.UsageLimit {
		return v, model.ErrUsageLimitDecrease
	}
	if limit >= a.limits.Uses || a.limits.exposed(v, limit) { // only filed: another ADMIN raises it
		pid, err := a.store.RequestVoucher(ctx, actor, "voucher.usage_limit", model.Voucher{ID: id, UsageLimit: limit})
		return model.Voucher{PendingID: pid}, err
	}
	if _, err := a.store.RaiseVoucherLimit(ctx, actor, id, limit); err != nil {
		return v, err
	}
	return a.stored(ctx, id, "")
}

// Approvals lists the voucher changes that wait for a second ADMIN.
func (a *PromotionAdmin) Approvals(ctx context.Context) ([]model.PendingVoucher, error) {
	return a.store.PendingVouchers(ctx)
}

// Approve applies request id as an ADMIN other than the requester and returns the voucher as it is now.
func (a *PromotionAdmin) Approve(ctx context.Context, actor uuid.UUID, id string) (model.Voucher, error) {
	if !canonical(id) {
		return model.Voucher{}, invalid("id")
	}
	vid, err := a.store.ApproveVoucher(ctx, actor, id)
	if err != nil {
		return model.Voucher{}, err
	}
	return a.stored(ctx, vid, "")
}

// Reject closes request id without applying it.
func (a *PromotionAdmin) Reject(ctx context.Context, actor uuid.UUID, id string) error {
	if !canonical(id) {
		return invalid("id")
	}
	return a.store.RejectVoucher(ctx, actor, id)
}

// Voucher returns one voucher by id, or by code when the id is empty.
func (a *PromotionAdmin) Voucher(ctx context.Context, id, code string) (model.Voucher, error) {
	if (id == "") == (code == "") {
		return model.Voucher{}, invalid("exactly one of id and code")
	}
	return a.stored(ctx, id, strings.ToUpper(strings.TrimSpace(code)))
}

// Vouchers lists a page, newest first.
func (a *PromotionAdmin) Vouchers(ctx context.Context, status, token string) ([]model.Voucher, string, error) {
	if !validStatus(status) {
		return nil, "", invalid("status")
	}
	return a.store.Vouchers(ctx, "", "", status, token)
}

func validStatus(s string) bool { return s == "" || s == "scheduled" || s == "active" || s == "ended" }

// assignees checks the accounts of an assign or unassign.
func assignees(ids []string) error {
	if len(ids) < 1 || len(ids) > maxAssignees {
		return invalid("1-500 accounts")
	}
	for _, id := range ids {
		if !canonical(id) {
			return invalid("account id")
		}
	}
	return nil
}

// Assign gives a private voucher that has not ended to the accounts (never to the admin's own) and returns how many are new.
func (a *PromotionAdmin) Assign(ctx context.Context, actor uuid.UUID, id string, userIDs []string) (int32, error) {
	if err := assignees(userIDs); err != nil || !canonical(id) {
		if err == nil {
			err = invalid("id")
		}
		return 0, err
	}
	for _, u := range userIDs {
		if u == actor.String() {
			return 0, model.ErrSelfAssignment
		}
	}
	n, err := a.store.AssignVoucher(ctx, actor, id, userIDs)
	if err != nil || n > 0 {
		return n, err
	}
	// Nothing new: all had it, or the voucher cannot be given out.
	v, err := a.stored(ctx, id, "")
	switch {
	case err != nil:
		return 0, err
	case v.Public:
		return 0, model.ErrVoucherPublic
	case v.Ended:
		return 0, model.ErrVoucherEnded
	}
	return 0, nil
}

// Unassign takes the voucher back from the accounts; those that did not have it are not counted.
func (a *PromotionAdmin) Unassign(ctx context.Context, actor uuid.UUID, id string, userIDs []string) (int32, error) {
	if err := assignees(userIDs); err != nil {
		return 0, err
	}
	if _, err := a.stored(ctx, id, ""); err != nil {
		return 0, err
	}
	return a.store.UnassignVoucher(ctx, actor, id, userIDs)
}

// CreateGiftRule creates the rule, or returns the one with this id when the same rule was sent before. Neither the gift
// nor the trigger may be promotion_restricted: a rule that gives something for infant formula promotes it (Decree 100/2014).
func (a *PromotionAdmin) CreateGiftRule(ctx context.Context, actor uuid.UUID, g model.GiftRule) (model.GiftRule, error) {
	g.StartsAt, g.EndsAt = g.StartsAt.UTC().Truncate(time.Microsecond), g.EndsAt.UTC().Truncate(time.Microsecond)
	switch {
	case !canonical(g.ID), g.Name == "", utf8.RuneCountInString(g.Name) > 100, !canonical(g.GiftSku), g.Qty < 1 || g.Qty > 10:
		return g, invalid("id, name, gift or quantity")
	case (g.TriggerSku == "") == (g.MinOrder == 0), g.TriggerSku != "" && !canonical(g.TriggerSku), g.MinOrder < 0 || g.MinOrder > 100_000_000:
		return g, invalid("exactly one trigger: a SKU or a minimum order")
	case !g.EndsAt.After(g.StartsAt) || g.EndsAt.Sub(g.StartsAt) > maxPeriod:
		return g, invalid("period")
	}
	rules, err := a.store.ListGiftRules(ctx, g.ID, "")
	if err != nil {
		return g, err
	}
	if len(rules) > 0 { // sent before
		return rules[0], sameRule(rules[0], g)
	}
	if g.StartsAt.Before(a.now().Add(-startSlack)) {
		return g, invalid("start in the past")
	}
	ids := []string{g.GiftSku}
	if g.TriggerSku != "" {
		ids = append(ids, g.TriggerSku)
	}
	restricted, err := a.skus.Restricted(ctx, ids)
	if err != nil {
		return g, err
	}
	for _, id := range ids {
		if r, found := restricted[id]; !found {
			return g, model.ErrSkuNotFound
		} else if r {
			return g, model.ErrRestrictedSku
		}
	}
	changed, err := a.store.CreateGiftRule(ctx, actor, g, maxGiftSkus)
	if err != nil {
		return g, err
	}
	if rules, err = a.store.ListGiftRules(ctx, g.ID, ""); err != nil || len(rules) == 0 {
		return g, errors.Join(err, model.ErrNotFound)
	}
	if !changed {
		err = sameRule(rules[0], g)
	}
	return rules[0], err
}

// sameRule is nil when stored has the rule that was sent (the period may have been ended since).
func sameRule(stored, sent model.GiftRule) error {
	if stored.Name != sent.Name || stored.TriggerSku != sent.TriggerSku || stored.MinOrder != sent.MinOrder || stored.GiftSku != sent.GiftSku || stored.Qty != sent.Qty {
		return model.ErrRuleIDReused
	}
	return nil
}

// EndGiftRule ends the rule now; ending an ended one answers it as it is.
func (a *PromotionAdmin) EndGiftRule(ctx context.Context, actor uuid.UUID, id string) (model.GiftRule, error) {
	if !canonical(id) {
		return model.GiftRule{}, invalid("id")
	}
	rules, err := a.store.ListGiftRules(ctx, id, "")
	if err == nil && len(rules) == 0 {
		err = model.ErrNotFound
	}
	if err != nil {
		return model.GiftRule{}, err
	}
	if _, err := a.store.EndGiftRule(ctx, actor, id); err != nil {
		return model.GiftRule{}, err
	}
	rules, err = a.store.ListGiftRules(ctx, id, "")
	if err == nil && len(rules) == 0 {
		err = model.ErrNotFound
	}
	if err != nil {
		return model.GiftRule{}, err
	}
	return rules[0], nil
}

// GiftRules lists the rules, newest first.
func (a *PromotionAdmin) GiftRules(ctx context.Context, status string) ([]model.GiftRule, error) {
	if !validStatus(status) {
		return nil, invalid("status")
	}
	return a.store.ListGiftRules(ctx, "", status)
}
