package service_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/service"
)

// skusFake is catalog's answer about which SKUs exist: skuA and skuGift may be promoted, skuMilk may not.
type skusFake struct {
	mu        sync.Mutex
	schedule  func(id string, items []model.FlashItem) error // nil: catalog accepts
	scheduled []string                                       // the sale ids it was asked to show, one per call
}

func (f *skusFake) ScheduleFlashSale(_ context.Context, id string, items []model.FlashItem, _, _ time.Time) error {
	f.mu.Lock()
	f.scheduled = append(f.scheduled, id)
	f.mu.Unlock()
	if f.schedule != nil {
		return f.schedule(id, items)
	}
	return nil
}

func (*skusFake) Restricted(_ context.Context, ids []string) (map[string]bool, error) {
	known := map[string]bool{skuA: false, skuGift: false, skuMilk: true}
	out := map[string]bool{}
	for _, id := range ids {
		if r, ok := known[id]; ok {
			out[id] = r
		}
	}
	return out, nil
}

// staffEnv is the staff use cases of a subtest, acting as one admin, with a clock the test moves.
type staffEnv struct {
	*env
	adm   *service.PromotionAdmin
	skus  *skusFake
	admin uuid.UUID
	now   *time.Time
}

func (e *env) staff() *staffEnv {
	now := time.Now()
	skus := &skusFake{}
	return &staffEnv{env: e, adm: service.NewPromotionAdmin(repository.NewOrder(e.pool), skus, func() time.Time { return now }), skus: skus, admin: uuid.New(), now: &now}
}

// code is a voucher code of this subtest (letters and digits only).
func (e *staffEnv) code(suffix string) string { return "S-" + strings.ToUpper(e.user[:8]) + suffix }

func (e *staffEnv) fixed(suffix string, mut ...func(*model.Voucher)) model.Voucher {
	v := model.Voucher{ID: uuid.NewString(), Code: e.code(suffix), Kind: "FIXED", Value: 1000, UsageLimit: 100, PerUserLimit: 1, Public: true, StartsAt: *e.now, EndsAt: e.now.Add(time.Hour)}
	for _, m := range mut {
		m(&v)
	}
	return v
}

func (e *staffEnv) audits(action, entity string) int {
	return e.count(`SELECT count(*) FROM admin_audit_log WHERE actor_user_id = $1 AND action = $2 AND entity_id = $3`, e.admin, action, entity)
}

func reason(t *testing.T, err error, want *model.Reason) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("error %v, want %v", err, want.Code)
	}
}

func TestPromotionAdmin(t *testing.T) {
	e := newEnv(t)
	for name, f := range map[string]func(*testing.T, *staffEnv){
		"a voucher made by the admin is usable at checkout at once, and ending it ends it":      createThenUse,
		"creating twice is one voucher, even when the clock has moved; other terms are refused": createIdempotent,
		"codes are made upper case; bad terms, FREE_SHIPPING and a taken code are refused":      createRefusals,
		"ending a voucher that has not started works, and ending twice is audited once":         endVoucher,
		"the usage limit only goes up, to a number, and resending it changes nothing":           usageLimit,
		"a voucher over the thresholds is only filed, and a second ADMIN decides, once":         voucherApproval,
		"a voucher request of an account that lost ADMIN is voided, and only that account's":    voidPending,
		"a private voucher goes to the given accounts only, and can be taken back":              assignments,
		"gift rules refuse restricted and unknown SKUs, and cap the number of gifts":            giftRules,
		"the voucher list pages through every voucher once":                                     paging,
		"a flash sale is made, shown to catalog, and a repeat finishes what a try left undone":  flashCreate,
		"a flash sale catalog refuses is deleted again; a catalog that is down leaves it":       flashCatalogRefuses,
		"ending a flash sale tells catalog once, and a create after the end is not a reuse":     flashEnd,
	} {
		t.Run(name, func(t *testing.T) { f(t, e.sub(t).staff()) })
	}
}

func createThenUse(t *testing.T, e *staffEnv) {
	v := e.fixed("A")
	if _, err := e.adm.CreateVoucher(ctx, e.admin, v); err != nil {
		t.Fatal(err)
	}
	if o := e.withVoucher(e.user, v.Code, "COD").Order; o == nil || o.Voucher != 1000 {
		t.Fatalf("a made voucher does not work: %+v", o)
	}
	if got, err := e.adm.EndVoucher(ctx, e.admin, v.ID); err != nil || got.UsedCount != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
	if res := e.withVoucher(uuid.NewString(), v.Code, "COD"); res.Refusal != model.RefusalVoucherExpired {
		t.Errorf("after ending: %v", res.Refusal)
	}
	if e.audits("voucher.create", v.ID) != 1 || e.audits("voucher.end", v.ID) != 1 {
		t.Errorf("audit rows: create %d, end %d", e.audits("voucher.create", v.ID), e.audits("voucher.end", v.ID))
	}
}

func createIdempotent(t *testing.T, e *staffEnv) {
	v := e.fixed("B")
	first, err := e.adm.CreateVoucher(ctx, e.admin, v)
	if err != nil {
		t.Fatal(err)
	}
	*e.now = e.now.Add(2 * time.Hour) // the retry comes late: the start is long past, the voucher over
	again, err := e.adm.CreateVoucher(ctx, e.admin, v)
	if err != nil || again.ID != first.ID || e.audits("voucher.create", v.ID) != 1 {
		t.Fatalf("%+v, %v, %d audits", again, err, e.audits("voucher.create", v.ID))
	}
	other := v
	other.Value = 2000
	_, err = e.adm.CreateVoucher(ctx, e.admin, other)
	reason(t, err, model.ErrVoucherIDReused)
}

func createRefusals(t *testing.T, e *staffEnv) {
	v := e.fixed("C")
	sent := v
	sent.Code = strings.ToLower(" " + v.Code + " ")
	got, err := e.adm.CreateVoucher(ctx, e.admin, sent)
	if err != nil || got.Code != e.code("C") {
		t.Fatalf("a code to normalise: %+v, %v", got, err)
	}
	_, err = e.adm.CreateVoucher(ctx, e.admin, e.fixed("C"))
	reason(t, err, model.ErrCodeTaken)
	if _, err := e.adm.EndVoucher(ctx, e.admin, v.ID); err != nil { // an ended code is not free again
		t.Fatal(err)
	}
	_, err = e.adm.CreateVoucher(ctx, e.admin, e.fixed("C"))
	reason(t, err, model.ErrCodeTaken)
	_, err = e.adm.CreateVoucher(ctx, e.admin, e.fixed("D", func(v *model.Voucher) { v.Kind = "FREE_SHIPPING" }))
	reason(t, err, model.ErrKindNotSupported)
	for name, mut := range map[string]func(*model.Voucher){
		"60 percent":           func(v *model.Voucher) { v.Kind, v.Value, v.MaxDiscount = "PERCENT", 6000, 5000 },
		"percent without cap":  func(v *model.Voucher) { v.Kind, v.Value = "PERCENT", 1000 },
		"a fixed value of 1":   func(v *model.Voucher) { v.Value = 1 },
		"a start long ago":     func(v *model.Voucher) { v.StartsAt = v.StartsAt.Add(-time.Hour); v.EndsAt = v.EndsAt.Add(-time.Hour) },
		"a period over a year": func(v *model.Voucher) { v.EndsAt = v.StartsAt.Add(400 * 24 * time.Hour) },
		"no per-user limit":    func(v *model.Voucher) { v.PerUserLimit = 0 },
		"a bad code":           func(v *model.Voucher) { v.Code = "no way" },
	} {
		if _, err := e.adm.CreateVoucher(ctx, e.admin, e.fixed("E", mut)); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func endVoucher(t *testing.T, e *staffEnv) {
	soon := e.fixed("F", func(v *model.Voucher) { v.StartsAt, v.EndsAt = e.now.Add(24*time.Hour), e.now.Add(48*time.Hour) })
	if _, err := e.adm.CreateVoucher(ctx, e.admin, soon); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := e.adm.EndVoucher(ctx, e.admin, soon.ID); err != nil { // a voucher ahead of its start: ends_at > starts_at must still hold
			t.Fatal(err)
		}
	}
	if e.audits("voucher.end", soon.ID) != 1 {
		t.Errorf("%d audit rows", e.audits("voucher.end", soon.ID))
	}
	if _, err := e.adm.EndVoucher(ctx, e.admin, uuid.NewString()); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown voucher: %v", err)
	}
	rule := model.GiftRule{ID: uuid.NewString(), Name: "r", MinOrder: 1000, GiftSku: skuGift, Qty: 1, StartsAt: e.now.Add(24 * time.Hour), EndsAt: e.now.Add(48 * time.Hour)}
	if _, err := e.adm.CreateGiftRule(ctx, e.admin, rule); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.exec(`DELETE FROM gift_rules WHERE id = $1`, rule.ID) })
	if _, err := e.adm.EndGiftRule(ctx, e.admin, rule.ID); err != nil {
		t.Errorf("a rule ahead of its start: %v", err)
	}
}

func usageLimit(t *testing.T, e *staffEnv) {
	v := e.fixed("G", func(v *model.Voucher) { v.UsageLimit = 10 })
	if _, err := e.adm.CreateVoucher(ctx, e.admin, v); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got, err := e.adm.SetUsageLimit(ctx, e.admin, v.ID, 20); err != nil || got.UsageLimit != 20 {
			t.Fatalf("%+v, %v", got, err)
		}
	}
	if e.audits("voucher.usage_limit", v.ID) != 1 {
		t.Errorf("%d audit rows for a number sent twice", e.audits("voucher.usage_limit", v.ID))
	}
	_, err := e.adm.SetUsageLimit(ctx, e.admin, v.ID, 5) // above used_count (0): only the service stops it
	reason(t, err, model.ErrUsageLimitDecrease)
	free := e.fixed("H", func(v *model.Voucher) { v.UsageLimit = 0 })
	filed, err := e.adm.CreateVoucher(ctx, e.admin, free) // no limit: a second ADMIN makes it
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.adm.Approve(ctx, uuid.New(), filed.PendingID); err != nil {
		t.Fatal(err)
	}
	_, err = e.adm.SetUsageLimit(ctx, e.admin, free.ID, 100)
	reason(t, err, model.ErrUsageLimitDecrease) // from "no limit" to a number is a decrease too
}

func assignments(t *testing.T, e *staffEnv) {
	v := e.fixed("I", func(v *model.Voucher) { v.Public = false })
	if _, err := e.adm.CreateVoucher(ctx, e.admin, v); err != nil {
		t.Fatal(err)
	}
	others := []string{uuid.NewString(), uuid.NewString()}
	ids := append([]string{e.user}, others...)
	if n, err := e.adm.Assign(ctx, e.admin, v.ID, ids); err != nil || n != 3 {
		t.Fatalf("%d, %v", n, err)
	}
	if n, err := e.adm.Assign(ctx, e.admin, v.ID, ids); err != nil || n != 0 {
		t.Errorf("again: %d, %v", n, err)
	}
	if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'voucher.assign' AND entity_id = $1 AND after->'user_ids' ? $2`, v.ID, e.user); n == 0 {
		t.Error("the audit does not say who was given the voucher")
	}
	if o := e.withVoucher(e.user, v.Code, "COD").Order; o == nil {
		t.Error("an assigned account cannot use it")
	}
	if res := e.withVoucher(uuid.NewString(), v.Code, "COD"); res.Refusal != model.RefusalVoucherNotFound {
		t.Errorf("an account not given it: %v", res.Refusal)
	}
	if n, err := e.adm.Unassign(ctx, e.admin, v.ID, append(ids, uuid.NewString())); err != nil || n != 3 {
		t.Errorf("unassign: %d, %v", n, err)
	}
	_, err := e.adm.Assign(ctx, e.admin, v.ID, []string{e.admin.String()})
	reason(t, err, model.ErrSelfAssignment)
	pub := e.fixed("J")
	if _, err := e.adm.CreateVoucher(ctx, e.admin, pub); err != nil {
		t.Fatal(err)
	}
	_, err = e.adm.Assign(ctx, e.admin, pub.ID, others)
	reason(t, err, model.ErrVoucherPublic)
	if _, err := e.adm.EndVoucher(ctx, e.admin, v.ID); err != nil {
		t.Fatal(err)
	}
	_, err = e.adm.Assign(ctx, e.admin, v.ID, others)
	reason(t, err, model.ErrVoucherEnded)
}

func giftRules(t *testing.T, e *staffEnv) {
	rule := func(trigger, gift string) model.GiftRule {
		g := model.GiftRule{ID: uuid.NewString(), Name: e.user, TriggerSku: trigger, GiftSku: gift, Qty: 1, StartsAt: *e.now, EndsAt: e.now.Add(time.Hour)}
		if trigger == "" {
			g.MinOrder = 1000
		}
		return g
	}
	t.Cleanup(func() { e.exec(`DELETE FROM gift_rules WHERE name = $1`, e.user) })
	for name, tc := range map[string]struct {
		g    model.GiftRule
		want *model.Reason
	}{
		"a milk gift":     {rule("", skuMilk), model.ErrRestrictedSku},
		"a milk trigger":  {rule(skuMilk, skuGift), model.ErrRestrictedSku},
		"an unknown gift": {rule("", uuid.NewString()), model.ErrSkuNotFound},
	} {
		if _, err := e.adm.CreateGiftRule(ctx, e.admin, tc.g); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	ok := rule(skuA, skuGift)
	if _, err := e.adm.CreateGiftRule(ctx, e.admin, ok); err != nil {
		t.Fatal(err)
	}
	if _, err := e.adm.CreateGiftRule(ctx, e.admin, ok); err != nil { // sent again
		t.Errorf("again: %v", err)
	}
	other := ok
	other.Name, other.TriggerSku, other.MinOrder = "other", "", 5
	if _, err := e.adm.CreateGiftRule(ctx, e.admin, other); !errors.Is(err, model.ErrRuleIDReused) {
		t.Errorf("same id, other rule: %v", err)
	}
	// The cap on different gifts: fill it from the database, then one more is refused.
	e.exec(`INSERT INTO gift_rules (id, name, min_order_total, gift_sku_id, gift_qty, starts_at, ends_at)
	        SELECT gen_random_uuid(), $1, 1, gen_random_uuid(), 1, now(), now() + interval '1 hour' FROM generate_series(1, 9)`, e.user)
	if _, err := e.adm.CreateGiftRule(ctx, e.admin, rule("", skuA)); !errors.Is(err, model.ErrTooManyGifts) {
		t.Errorf("the 11th gift: %v", err)
	}
}

func paging(t *testing.T, e *staffEnv) {
	// Every row has the same created_at: the cursor must break the tie by id.
	e.exec(`INSERT INTO vouchers (id, code, kind, value, starts_at, ends_at, created_at)
	        SELECT gen_random_uuid(), $1 || lpad(i::text, 3, '0'), 'FIXED', 1000, now(), now() + interval '1 hour', now() FROM generate_series(1, 55) AS i`, e.code("P"))
	seen, token := map[string]bool{}, ""
	for pages := 0; ; pages++ {
		vs, next, err := e.adm.Vouchers(ctx, "active", token)
		if err != nil || pages > 100 {
			t.Fatal(err, pages)
		}
		for _, v := range vs {
			if seen[v.ID] {
				t.Fatalf("%s twice", v.ID)
			}
			seen[v.ID] = true
		}
		if token = next; token == "" {
			break
		}
	}
	rows, err := e.pool.Query(ctx, `SELECT id FROM vouchers WHERE code LIKE $1`, e.code("P")+"%")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	made := 0
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		made++
		if !seen[id] {
			t.Errorf("%s is on no page", id)
		}
	}
	if made != 55 {
		t.Errorf("%d rows made", made)
	}
	if _, _, err := e.adm.Vouchers(ctx, "active", "garbage"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a bad token: %v", err)
	}
}

func voidPending(t *testing.T, e *staffEnv) {
	filed, err := e.adm.CreateVoucher(ctx, e.admin, e.fixed("PVO", func(v *model.Voucher) { v.Value = 600_000 }))
	if err != nil || filed.PendingID == "" {
		t.Fatalf("filing: %+v, %v", filed, err)
	}
	other := uuid.New()
	if _, err := e.adm.CreateVoucher(ctx, other, e.fixed("PVP", func(v *model.Voucher) { v.Value = 600_000 })); err != nil {
		t.Fatal(err)
	}
	void := func(upTo time.Time) {
		t.Helper()
		if err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
			return repository.NewOrder(e.pool).VoidPendingBy(ctx, tx, e.admin.String(), upTo)
		}); err != nil {
			t.Fatal(err)
		}
	}
	void(time.Now().Add(-time.Hour)) // an event older than the request voids nothing
	void(time.Now().Add(time.Minute))
	void(time.Now().Add(time.Minute)) // a repeat changes nothing
	if _, err := e.adm.Approve(ctx, uuid.New(), filed.PendingID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("approving a voided request: %v", err)
	}
	if n := e.count(`SELECT count(*) FROM pending_voucher_actions WHERE status = 'VOIDED' AND requested_by = $1`, e.admin); n != 1 {
		t.Errorf("%d voided, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM pending_voucher_actions WHERE status = 'PENDING' AND requested_by = $1`, other); n != 1 {
		t.Error("another account's request was voided")
	}
	if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'voucher.void' AND actor_user_id = $1`, e.admin); n != 1 {
		t.Errorf("%d void audit rows", n)
	}
}

func voucherApproval(t *testing.T, e *staffEnv) {
	exists := func(id string) bool { _, err := e.adm.Voucher(ctx, id, ""); return err == nil }
	over := map[string]func(*model.Voucher){
		"unlimited": func(v *model.Voucher) { v.UsageLimit = 0 },
		"fixed":     func(v *model.Voucher) { v.Value = 500_000 },
		"percent":   func(v *model.Voucher) { v.Kind, v.Value, v.MaxDiscount = "PERCENT", 5000, 1_000_000 },
		"uses":      func(v *model.Voucher) { v.UsageLimit = 1000 },
		"budget":    func(v *model.Voucher) { v.Value, v.UsageLimit = 100_000, 500 }, // 50,000,000 worst case
	}
	for name, mut := range over {
		v := e.fixed("P"+name[:2], mut)
		got, err := e.adm.CreateVoucher(ctx, e.admin, v)
		if err != nil || got.PendingID == "" || exists(v.ID) {
			t.Fatalf("%s: %+v, %v, created %v", name, got, err, exists(v.ID))
		}
	}
	under := e.fixed("PUN", func(v *model.Voucher) { v.Value, v.UsageLimit = 49_999, 999 })
	if _, err := e.adm.CreateVoucher(ctx, e.admin, under); err != nil || !exists(under.ID) {
		t.Fatalf("just under the thresholds: %v", err)
	}

	v := e.fixed("PAP", func(v *model.Voucher) { v.Value = 600_000 })
	filed, err := e.adm.CreateVoucher(ctx, e.admin, v)
	if err != nil || filed.PendingID == "" {
		t.Fatal(err)
	}
	if _, err := e.adm.Approve(ctx, e.admin, filed.PendingID); !errors.Is(err, model.ErrOwnRequest) {
		t.Errorf("self-approval: %v", err)
	}
	if err := e.adm.Reject(ctx, e.admin, filed.PendingID); !errors.Is(err, model.ErrOwnRequest) {
		t.Errorf("self-rejection: %v", err)
	}
	second := uuid.New()
	got, err := e.adm.Approve(ctx, second, filed.PendingID)
	if err != nil || got.ID != v.ID || got.Value != 600_000 || !exists(v.ID) {
		t.Fatalf("approval: %+v, %v", got, err)
	}
	if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'voucher.create' AND entity_id = $1 AND actor_user_id = $2`, v.ID, second); n != 1 {
		t.Errorf("%d create audit rows by the approver", n)
	}
	if _, err := e.adm.Approve(ctx, second, filed.PendingID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a second approval: %v", err)
	}

	// The code was taken after the request: refused at the approval, and the request stays open.
	late := e.fixed("PLA", func(v *model.Voucher) { v.Value = 700_000 })
	f2, _ := e.adm.CreateVoucher(ctx, e.admin, late)
	taken := e.fixed("PLA")
	if _, err := e.adm.CreateVoucher(ctx, e.admin, taken); err != nil {
		t.Fatal(err)
	}
	if _, err := e.adm.Approve(ctx, second, f2.PendingID); !errors.Is(err, model.ErrCodeTaken) {
		t.Errorf("a code taken meanwhile: %v", err)
	}
	if err := e.adm.Reject(ctx, second, f2.PendingID); err != nil || exists(late.ID) {
		t.Errorf("rejection: %v", err)
	}

	// A raised limit over the threshold is filed the same way, and an expired request does nothing.
	f3, err := e.adm.SetUsageLimit(ctx, e.admin, under.ID, 5000)
	if err != nil || f3.PendingID == "" {
		t.Fatalf("a limit over the threshold: %+v, %v", f3, err)
	}
	if got, _ := e.adm.Voucher(ctx, under.ID, ""); got.UsageLimit != 999 {
		t.Error("a filed limit changed the voucher")
	}
	if got, err := e.adm.Approve(ctx, second, f3.PendingID); err != nil || got.UsageLimit != 5000 {
		t.Errorf("approved limit: %+v, %v", got, err)
	}
	f4, _ := e.adm.SetUsageLimit(ctx, e.admin, under.ID, 9000)
	e.exec(`UPDATE pending_voucher_actions SET expires_at = now() - interval '1 second' WHERE id = $1`, f4.PendingID)
	if _, err := e.adm.Approve(ctx, second, f4.PendingID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("an expired request: %v", err)
	}
}
