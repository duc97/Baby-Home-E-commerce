package service_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
)

func TestTwoPersonApproval(t *testing.T) {
	e := &staffEnv{acctEnv: newAcctEnv(t)}
	e.roles = repository.NewRoles(e.pool)
	e.svc = service.NewStaff(e.roles, e.cache, time.Now)
	reset := func() { e.exec(`DELETE FROM pending_admin_actions`); e.exec(`DELETE FROM user_roles`) }
	hasAdmin := func(id string) bool {
		return e.count(`SELECT count(*) FROM user_roles WHERE user_id = $1 AND role = 'ADMIN'`, id) == 1
	}

	t.Run("granting ADMIN waits; the requester cannot approve; another ADMIN does, once, and both are audited", func(t *testing.T) {
		reset()
		a, as := e.admin(time.Minute)
		b, bs := e.admin(time.Minute)
		c := e.signIn()
		id, pending, err := e.svc.Grant(ctx, a, as, c.phone, "ADMIN")
		if err != nil || !pending || hasAdmin(c.id) {
			t.Fatalf("Grant = %q %v %v, admin %v", id, pending, err, hasAdmin(c.id))
		}
		if _, _, err := e.svc.Approve(ctx, a, as, id); !errors.Is(err, model.ErrForbidden) {
			t.Fatalf("self-approval: %v, want ErrForbidden", err)
		}
		if err := e.svc.Reject(ctx, a, as, id); !errors.Is(err, model.ErrForbidden) {
			t.Fatalf("self-rejection: %v, want ErrForbidden", err)
		}
		if list, err := e.svc.Approvals(ctx, b, bs); err != nil || len(list) != 1 || list[0].RequestedBy != a || list[0].TargetUser != c.id {
			t.Fatalf("Approvals = %+v, %v", list, err)
		}
		if _, _, err := e.svc.Approve(ctx, b, bs, id); err != nil || !hasAdmin(c.id) {
			t.Fatalf("Approve: %v, admin %v", err, hasAdmin(c.id))
		}
		if _, _, err := e.svc.Approve(ctx, b, bs, id); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("a second approval: %v, want ErrNotFound", err)
		}
		var granter, actor string
		if err := e.pool.QueryRow(ctx, `SELECT granted_by::text FROM user_roles WHERE user_id = $1`, c.id).Scan(&granter); err != nil || granter != a {
			t.Errorf("granted_by %q (%v), want the requester", granter, err)
		}
		if err := e.pool.QueryRow(ctx, `SELECT actor_user_id::text FROM admin_audit_log WHERE action = 'admin.approve' AND entity_id = $1`, id).Scan(&actor); err != nil || actor != b {
			t.Errorf("approval audit actor %q (%v)", actor, err)
		}
		if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'admin.request' AND actor_user_id = $1 AND entity_id = $2`, a, id); n != 1 {
			t.Errorf("%d request audit rows", n)
		}
	})

	t.Run("a single ADMIN cannot approve anything, and a non-ADMIN cannot decide", func(t *testing.T) {
		reset()
		a, as := e.admin(time.Minute)
		s, ss := e.holder("SUPPORT", time.Minute)
		id, err := e.svc.EnrollCode(ctx, a, as, s)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.svc.Approve(ctx, a, as, id); !errors.Is(err, model.ErrForbidden) {
			t.Errorf("a lone admin: %v", err)
		}
		if _, _, err := e.svc.Approve(ctx, s, ss, id); !errors.Is(err, model.ErrForbidden) {
			t.Errorf("a SUPPORT account: %v", err)
		}
	})

	t.Run("an enrollment code exists only after the approval, and goes to the approver", func(t *testing.T) {
		reset()
		a, as := e.admin(time.Minute)
		b, bs := e.admin(time.Minute)
		s, _ := e.holder("SUPPORT", time.Minute)
		id, err := e.svc.EnrollCode(ctx, a, as, s)
		if err != nil {
			t.Fatal(err)
		}
		code, exp, err := e.svc.Approve(ctx, b, bs, id)
		if err != nil || len(code) != 26 || time.Until(exp) < 14*time.Minute {
			t.Fatalf("Approve = %q %v %v", code, exp, err)
		}
		if _, ok, err := e.cache.Get(ctx, "admin:enroll:"+sumOf(code)); err != nil || !ok {
			t.Errorf("the code is not stored: %v %v", ok, err)
		}
		var actor string
		if err := e.pool.QueryRow(ctx, `SELECT actor_user_id::text FROM admin_audit_log WHERE action = 'passkey.enroll_code' AND entity_id = $1`, s).Scan(&actor); err != nil || actor != b {
			t.Errorf("enroll audit actor %q (%v)", actor, err)
		}
	})

	t.Run("revoking ADMIN needs a second person; a rejected or expired request does nothing", func(t *testing.T) {
		reset()
		a, as := e.admin(time.Minute)
		b, bs := e.admin(time.Minute)
		id, err := e.svc.Revoke(ctx, a, as, b, "ADMIN")
		if err != nil || id == "" || !hasAdmin(b) {
			t.Fatalf("Revoke = %q %v", id, err)
		}
		if err := e.svc.Reject(ctx, b, bs, id); err != nil || !hasAdmin(b) {
			t.Fatalf("Reject: %v", err)
		}
		if _, _, err := e.svc.Approve(ctx, b, bs, id); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("approving a rejected request: %v", err)
		}
		id, _ = e.svc.Revoke(ctx, a, as, b, "ADMIN")
		e.exec(`UPDATE pending_admin_actions SET expires_at = now() - interval '1 second' WHERE id = $1`, id)
		if _, _, err := e.svc.Approve(ctx, b, bs, id); !errors.Is(err, model.ErrNotFound) || !hasAdmin(b) {
			t.Errorf("approving an expired request: %v", err)
		}
		id, _ = e.svc.Revoke(ctx, a, as, b, "ADMIN")
		if _, _, err := e.svc.Approve(ctx, b, bs, id); err != nil || hasAdmin(b) {
			t.Errorf("approved revoke: %v, admin %v", err, hasAdmin(b))
		}
		if n := e.count(`SELECT count(*) FROM outbox WHERE event_type = 'user.role_revoked' AND aggregate_id = $1`, b); n != 1 {
			t.Errorf("%d user.role_revoked events, want 1 (only the revoke that happened)", n)
		}
	})

	t.Run("a request whose requester lost ADMIN is void", func(t *testing.T) {
		reset()
		a, as := e.admin(time.Minute)
		b, bs := e.admin(time.Minute)
		c := e.signIn()
		id, _, _ := e.svc.Grant(ctx, a, as, c.phone, "ADMIN")
		e.exec(`DELETE FROM user_roles WHERE user_id = $1`, a)
		if _, _, err := e.svc.Approve(ctx, b, bs, id); !errors.Is(err, model.ErrNotFound) || hasAdmin(c.id) {
			t.Errorf("approved after the requester lost ADMIN: %v, admin %v", err, hasAdmin(c.id))
		}
	})

	t.Run("a request whose state changed meanwhile is refused and stays open", func(t *testing.T) {
		reset()
		a, as := e.admin(time.Minute)
		b, bs := e.admin(time.Minute)
		c := e.signIn()
		id, _, _ := e.svc.Grant(ctx, a, as, c.phone, "ADMIN")
		e.exec(`UPDATE users SET status = 'LOCKED' WHERE id = $1`, c.id)
		if _, _, err := e.svc.Approve(ctx, b, bs, id); !errors.Is(err, model.ErrNotFound) || hasAdmin(c.id) {
			t.Errorf("target locked meanwhile: %v", err)
		}
		if n := e.count(`SELECT count(*) FROM pending_admin_actions WHERE id = $1 AND status = 'PENDING'`, id); n != 1 {
			t.Error("the refused approval closed the request")
		}
	})

	t.Run("parallel approvals: exactly one runs the change", func(t *testing.T) {
		reset()
		a, as := e.admin(time.Minute)
		b, bs := e.admin(time.Minute)
		d, ds := e.admin(time.Minute)
		c := e.signIn()
		id, _, _ := e.svc.Grant(ctx, a, as, c.phone, "ADMIN")
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, w := range [][2]string{{b, bs}, {d, ds}} {
			wg.Add(1)
			go func() { defer wg.Done(); _, _, errs[i] = e.svc.Approve(ctx, w[0], w[1], id) }()
		}
		wg.Wait()
		if (errs[0] == nil) == (errs[1] == nil) || !hasAdmin(c.id) {
			t.Errorf("errors %v: exactly one approval must win", errs)
		}
	})
}
