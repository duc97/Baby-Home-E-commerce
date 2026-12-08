package service_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
)

// rolesLock is repository's rolesLockKey: the test takes it to hold role changes in line.
const rolesLock = 0x4e4842_41444d

type staffEnv struct {
	*acctEnv
	roles *repository.Roles
	svc   *service.Staff
}

// admin is an account that holds ADMIN, with a live session that began age ago.
func (e *staffEnv) admin(age time.Duration) (id, sid string) { return e.holder("ADMIN", age) }

func (e *staffEnv) holder(role string, age time.Duration) (id, sid string) {
	e.t.Helper()
	s := e.signIn()
	e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, $2, $1)`, s.id, role)
	return s.id, e.session(s.id, age)
}

func (e *staffEnv) session(userID string, age time.Duration) string {
	e.t.Helper()
	sid := uuid.NewString()
	raw, _ := json.Marshal(map[string]any{"user_id": userID, "created": time.Now().Add(-age)})
	if err := e.cache.Set(ctx, "admin:session:"+sid, raw, time.Hour); err != nil {
		e.t.Fatal(err)
	}
	return sid
}

// grant and revoke are the service's, for changes that run at once (every role but ADMIN).
func (e *staffEnv) grant(a, sid, phone, role string) (string, error) {
	id, _, err := e.svc.Grant(ctx, a, sid, phone, role)
	return id, err
}

func (e *staffEnv) revoke(a, sid, target, role string) error {
	_, err := e.svc.Revoke(ctx, a, sid, target, role)
	return err
}

func (e *staffEnv) roleCount(id string) int {
	return e.count(`SELECT count(*) FROM user_roles WHERE user_id = $1`, id)
}

func TestStaffManagement(t *testing.T) {
	e := &staffEnv{acctEnv: newAcctEnv(t)}
	e.roles = repository.NewRoles(e.pool)
	e.svc = service.NewStaff(e.roles, e.cache, time.Now)
	rctx := logging.WithRequestID(ctx, "cli-test")
	reset := func() { e.exec(`DELETE FROM user_roles`) }

	t.Run("an admin grants, revokes and ; the audit names the real actor", func(t *testing.T) {
		reset()
		a, sid := e.admin(time.Minute)
		b := e.signIn()
		if id, err := e.grant(a, sid, b.phone, "SUPPORT"); err != nil || id != b.id {
			t.Fatalf("Grant = %q, %v", id, err)
		}
		var actor, by string
		if err := e.pool.QueryRow(ctx, `SELECT actor_user_id::text, after->>'granted_by' FROM admin_audit_log WHERE action = 'role.grant' AND entity_id = $1`, b.id).Scan(&actor, &by); err != nil || actor != a || by != a {
			t.Errorf("grant audit actor %q granted_by %q (%v), want %q", actor, by, err, a)
		}
		var gb string
		if err := e.pool.QueryRow(ctx, `SELECT granted_by::text FROM user_roles WHERE user_id = $1`, b.id).Scan(&gb); err != nil || gb != a {
			t.Errorf("granted_by = %q (%v)", gb, err)
		}

		if err := e.revoke(a, sid, b.id, "SUPPORT"); err != nil {
			t.Fatal(err)
		}
		if err := e.pool.QueryRow(ctx, `SELECT actor_user_id::text FROM admin_audit_log WHERE action = 'role.revoke' AND entity_id = $1`, b.id).Scan(&actor); err != nil || actor != a {
			t.Errorf("revoke audit actor %q (%v)", actor, err)
		}
		if e.roleCount(b.id) != 0 {
			t.Error("the role is still there")
		}
	})

	t.Run("Authorize passes only while the session is live, the account ACTIVE and every role in the token still held", func(t *testing.T) {
		reset()
		a, sid := e.admin(48 * time.Hour)
		e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, 'SUPPORT', $1)`, a)
		if err := e.svc.Authorize(ctx, a, sid, []string{"ADMIN", "SUPPORT", "ADMIN"}); err != nil {
			t.Fatalf("both roles held: %v", err)
		}
		e.exec(`DELETE FROM user_roles WHERE user_id = $1 AND role = 'SUPPORT'`, a)
		if err := e.svc.Authorize(ctx, a, sid, []string{"ADMIN", "SUPPORT"}); !errors.Is(err, model.ErrForbidden) {
			t.Errorf("a revoked role in the token: %v, want ErrForbidden", err)
		}
		if err := e.svc.Authorize(ctx, a, sid, nil); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("a token with no roles: %v, want ErrUnauthenticated", err)
		}
		e.exec(`UPDATE users SET status = 'LOCKED' WHERE id = $1`, a)
		if err := e.svc.Authorize(ctx, a, sid, []string{"ADMIN"}); !errors.Is(err, model.ErrForbidden) {
			t.Errorf("a locked account: %v, want ErrForbidden", err)
		}
		e.exec(`UPDATE users SET status = 'ACTIVE' WHERE id = $1`, a)
		if err := e.cache.Del(ctx, "admin:session:"+sid); err != nil {
			t.Fatal(err)
		}
		if err := e.svc.Authorize(ctx, a, sid, []string{"ADMIN"}); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("a logged-out session: %v, want ErrUnauthenticated", err)
		}
		if err := e.roles.HoldsRoles(ctx, uuid.Nil, []string{"ADMIN"}); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("a Nil actor: %v", err)
		}
	})

	t.Run("ResolveCustomers finds the ACTIVE accounts by phone in any form, and reports the rest as sent", func(t *testing.T) {
		reset()
		a, sid := e.admin(48 * time.Hour)
		active, gone := e.signIn(), e.signIn()
		e.exec(`UPDATE users SET status = 'LOCKED' WHERE id = $1`, gone.id)
		national := "0" + strings.TrimPrefix(active.phone, "+84")
		ids, unmatched, err := e.svc.ResolveCustomers(ctx, a, sid, []string{national, gone.phone, "not a number", "0912 345 678"})
		if err != nil || len(ids) != 1 || ids[0] != active.id || len(unmatched) != 3 || unmatched[0] != gone.phone || unmatched[1] != "not a number" {
			t.Errorf("ids %v unmatched %v (%v)", ids, unmatched, err)
		}
		for _, bad := range [][]string{nil, make([]string, service.MaxResolve+1)} {
			if _, _, err := e.svc.ResolveCustomers(ctx, a, sid, bad); !errors.Is(err, model.ErrInvalidArgument) {
				t.Errorf("%d phones: %v", len(bad), err)
			}
		}
		other, osid := e.holder("SUPPORT", time.Minute)
		if _, _, err := e.svc.ResolveCustomers(ctx, other, osid, []string{active.phone}); !errors.Is(err, model.ErrForbidden) {
			t.Errorf("a staff member who is no ADMIN: %v, want ErrForbidden", err)
		}
		if _, _, err := e.svc.ResolveCustomers(ctx, a, uuid.NewString(), []string{active.phone}); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("a session that is not live: %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("a Nil actor is refused by every API method of the store", func(t *testing.T) {
		reset()
		s := e.signIn()
		if _, err := e.roles.GrantBy(ctx, uuid.Nil, s.phone, "SUPPORT"); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("GrantBy: %v", err)
		}
		if err := e.roles.RevokeBy(ctx, uuid.Nil, s.id, "SUPPORT"); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("RevokeBy: %v", err)
		}
		if _, err := e.roles.RequestBy(ctx, uuid.Nil, "passkey.enroll_code", s.id, ""); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("RequestBy: %v", err)
		}
		if _, err := e.roles.ApproveBy(ctx, uuid.Nil, uuid.NewString()); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("ApproveBy: %v", err)
		}
		if err := e.roles.RejectBy(ctx, uuid.Nil, uuid.NewString()); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("RejectBy: %v", err)
		}
		if _, err := e.roles.ListStaff(ctx, uuid.Nil); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("ListStaff: %v", err)
		}
	})

	t.Run("only an ADMIN in Postgres now may act: SUPPORT, a revoked admin, a locked admin, and unknown or foreign sessions are refused", func(t *testing.T) {
		reset()
		target := e.signIn()
		support, supSid := e.holder("SUPPORT", time.Minute)
		revoked, revSid := e.admin(time.Minute) // the token and session outlive the role
		e.exec(`DELETE FROM user_roles WHERE user_id = $1`, revoked)
		locked, lockSid := e.admin(time.Minute)
		e.exec(`UPDATE users SET status = 'LOCKED' WHERE id = $1`, locked)
		for name, who := range map[string][2]string{"support": {support, supSid}, "revoked": {revoked, revSid}, "locked": {locked, lockSid}} {
			if _, err := e.svc.List(ctx, who[0], who[1]); !errors.Is(err, model.ErrForbidden) {
				t.Errorf("%s List: %v, want ErrForbidden", name, err)
			}
			if _, err := e.grant(who[0], who[1], target.phone, "SUPPORT"); !errors.Is(err, model.ErrForbidden) {
				t.Errorf("%s Grant: %v, want ErrForbidden", name, err)
			}
			if err := e.revoke(who[0], who[1], support, "SUPPORT"); !errors.Is(err, model.ErrForbidden) {
				t.Errorf("%s Revoke: %v, want ErrForbidden", name, err)
			}
			if _, err := e.svc.EnrollCode(ctx, who[0], who[1], support); !errors.Is(err, model.ErrForbidden) {
				t.Errorf("%s EnrollCode: %v, want ErrForbidden", name, err)
			}
		}
		if e.roleCount(target.id) != 0 || e.roleCount(support) != 1 {
			t.Error("a refused actor changed roles")
		}
	})

	t.Run("a session that is gone, or is another account's, or has no sid, is UNAUTHENTICATED", func(t *testing.T) {
		reset()
		a, sid := e.admin(time.Minute)
		other, _ := e.admin(time.Minute)
		target := e.signIn()
		if err := e.cache.Del(ctx, "admin:session:"+sid); err != nil { // logged out
			t.Fatal(err)
		}
		foreign := e.session(other, time.Minute)
		for name, who := range map[string][2]string{"logged out": {a, sid}, "another account's": {a, foreign}, "no sid": {a, ""}, "not a uuid": {"x", foreign}} {
			if _, err := e.grant(who[0], who[1], target.phone, "SUPPORT"); !errors.Is(err, model.ErrUnauthenticated) {
				t.Errorf("%s: %v, want ErrUnauthenticated", name, err)
			}
		}
		if e.roleCount(target.id) != 0 {
			t.Error("a role was granted")
		}
	})

	t.Run("a grant to an unknown, deleted or locked account is not found; a held role is a conflict", func(t *testing.T) {
		reset()
		a, sid := e.admin(time.Minute)
		locked, deleted := e.signIn(), e.signIn()
		e.exec(`UPDATE users SET status = 'LOCKED' WHERE id = $1`, locked.id)
		e.exec(`UPDATE users SET phone_e164 = NULL, full_name = NULL, password_hash = NULL, status = 'DELETED', deleted_at = now() WHERE id = $1`, deleted.id)
		for name, phone := range map[string]string{"unknown": "0900000000", "locked": locked.phone, "deleted": deleted.phone} {
			if _, err := e.grant(a, sid, phone, "SUPPORT"); !errors.Is(err, model.ErrNotFound) {
				t.Errorf("%s: %v, want ErrNotFound", name, err)
			}
		}
		ok := e.signIn()
		if _, err := e.grant(a, sid, ok.phone, "SUPPORT"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.grant(a, sid, ok.phone, "SUPPORT"); !errors.Is(err, model.ErrRoleExists) {
			t.Errorf("second grant: %v, want ErrRoleExists", err)
		}
		if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'role.grant' AND entity_id = $1`, ok.id); n != 1 {
			t.Errorf("%d grant audit rows after a conflict, want 1", n)
		}
	})

	t.Run("the sixth ADMIN is refused when approved, other roles are not capped", func(t *testing.T) {
		reset()
		a, sid := e.admin(time.Minute)
		b, bsid := e.admin(time.Minute)
		for i := 2; i < model.MaxAdmins; i++ {
			e.admin(time.Minute)
		}
		extra := e.signIn()
		id, pending, err := e.svc.Grant(ctx, a, sid, extra.phone, "ADMIN")
		if err != nil || !pending {
			t.Fatalf("Grant ADMIN = %q %v %v, want a pending request", id, pending, err)
		}
		if _, _, err := e.svc.Approve(ctx, b, bsid, id); !errors.Is(err, model.ErrAdminLimit) {
			t.Fatalf("sixth admin: %v, want ErrAdminLimit", err)
		}
		if _, err := e.grant(a, sid, extra.phone, "SUPPORT"); err != nil {
			t.Errorf("a SUPPORT grant after the cap: %v", err)
		}
	})

	t.Run("a grant racing the target's deletion loses to it", func(t *testing.T) {
		reset()
		a, sid := e.admin(time.Minute)
		s := e.signIn()
		commit := e.hold(s.id)
		done := make(chan error, 1)
		go func() { _, err := e.grant(a, sid, s.phone, "SUPPORT"); done <- err }()
		if !waiters(e.acctEnv, 1) {
			t.Error("the grant is not waiting for the deletion")
		}
		commit()
		if err := <-done; !errors.Is(err, model.ErrNotFound) || e.roleCount(s.id) != 0 {
			t.Errorf("grant racing a deletion: %v, %d roles", err, e.roleCount(s.id))
		}
	})

	t.Run("the command line can revoke the last admin", func(t *testing.T) {
		reset()
		a, _ := e.admin(time.Minute)
		var phone string
		if err := e.pool.QueryRow(ctx, `SELECT phone_e164 FROM users WHERE id = $1`, a).Scan(&phone); err != nil {
			t.Fatal(err)
		}
		if _, err := e.roles.Revoke(rctx, phone, "ADMIN"); err != nil {
			t.Errorf("break-glass revoke of the last admin: %v", err)
		}
	})

	t.Run("two admins approving each other's removal at once leave one", func(t *testing.T) {
		reset()
		a, aSid := e.admin(time.Minute)
		b, bSid := e.admin(time.Minute)
		ra, _ := e.svc.Revoke(ctx, a, aSid, b, "ADMIN") // a asks to remove b
		rb, _ := e.svc.Revoke(ctx, b, bSid, a, "ADMIN")
		if ra == "" || rb == "" {
			t.Fatal("revoking ADMIN did not wait for approval")
		}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, c := range []struct{ who, sid, id string }{{a, aSid, rb}, {b, bSid, ra}} {
			wg.Add(1)
			go func() { defer wg.Done(); _, _, errs[i] = e.svc.Approve(ctx, c.who, c.sid, c.id) }()
		}
		wg.Wait()
		if n := e.count(`SELECT count(*) FROM user_roles WHERE role = 'ADMIN'`); n != 1 {
			t.Errorf("%d admins left (errors %v), want 1", n, errs)
		}
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Errorf("errors %v: exactly one approval must win", errs)
		}
	})

	t.Run("the command line's revoke queues on the roles lock like the API's changes", func(t *testing.T) {
		reset()
		a, _ := e.admin(time.Minute)
		var phone string
		if err := e.pool.QueryRow(ctx, `SELECT phone_e164 FROM users WHERE id = $1`, a).Scan(&phone); err != nil {
			t.Fatal(err)
		}
		hold, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = hold.Rollback(ctx) }()
		if _, err := hold.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(rolesLock)); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := e.roles.Revoke(rctx, phone, "ADMIN"); done <- err }()
		if !waiters(e.acctEnv, 1) {
			t.Error("the command line's revoke does not wait on the roles lock")
		}
		if err := hold.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Error(err)
		}
	})

	t.Run("an actor locked while its change waits cannot slip through", func(t *testing.T) {
		reset()
		a, sid := e.admin(time.Minute)
		target := e.signIn()
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for _, q := range []string{`SELECT id FROM users WHERE id = $1 FOR UPDATE`, `UPDATE users SET status = 'LOCKED' WHERE id = $1`} {
			if _, err := tx.Exec(ctx, q, a); err != nil {
				t.Fatal(err)
			}
		}
		done := make(chan error, 1)
		go func() { _, err := e.grant(a, sid, target.phone, "SUPPORT"); done <- err }()
		if !waiters(e.acctEnv, 1) {
			t.Error("the change is not waiting on the actor's row")
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, model.ErrForbidden) || e.roleCount(target.id) != 0 {
			t.Errorf("grant by an actor locked meanwhile: %v, %d roles", err, e.roleCount(target.id))
		}
	})

	t.Run("revoking an account's last role deletes its passkeys and audits it as the actor", func(t *testing.T) {
		reset()
		a, sid := e.admin(time.Minute)
		s, _ := e.holder("SUPPORT", time.Minute)
		if err := repository.NewPasskeys(e.pool).Add(ctx, s, model.Passkey{CredentialID: []byte("cred"), PublicKey: []byte("key")}); err != nil {
			t.Fatal(err)
		}
		if err := e.revoke(a, sid, s, "SUPPORT"); err != nil {
			t.Fatal(err)
		}
		var actor string
		if n := e.count(`SELECT count(*) FROM webauthn_credentials WHERE user_id = $1`, s); n != 0 {
			t.Errorf("%d passkeys left", n)
		}
		if err := e.pool.QueryRow(ctx, `SELECT actor_user_id::text FROM admin_audit_log WHERE action = 'passkey.revoke_all' AND entity_id = $1`, s).Scan(&actor); err != nil || actor != a {
			t.Errorf("passkey.revoke_all actor %q (%v)", actor, err)
		}
		if err := e.revoke(a, sid, s, "SUPPORT"); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("revoking a role not held: %v, want ErrNotFound", err)
		}
		if err := e.revoke(a, sid, uuid.NewString(), "SUPPORT"); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("revoking from an unknown account: %v, want ErrNotFound", err)
		}
	})

	t.Run("the list shows roles and passkeys with masked phones and no names; reveal gives one member's contact and is audited", func(t *testing.T) {
		reset()
		a, sid := e.admin(time.Minute)
		s, _ := e.holder("SUPPORT", time.Minute)
		e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, 'CONTENT_EDITOR', $2)`, s, a)
		e.exec(`UPDATE users SET full_name = 'Mai Lan' WHERE id = $1`, s)
		if err := repository.NewPasskeys(e.pool).Add(ctx, s, model.Passkey{CredentialID: []byte("c2"), PublicKey: []byte("k2")}); err != nil {
			t.Fatal(err)
		}
		list, err := e.svc.List(ctx, a, sid)
		if err != nil || len(list) != 2 {
			t.Fatalf("List = %v, %v", list, err)
		}
		for _, m := range list {
			if m.Phone != "" || m.FullName != "" || !strings.Contains(m.MaskedPhone, "***") {
				t.Errorf("the list leaked contact: %+v", m)
			}
			if m.UserID == s && (len(m.Roles) != 2 || m.Roles[0].Role != "CONTENT_EDITOR" || m.Passkeys != 1) {
				t.Errorf("staff member %+v", m)
			}
		}
		m, err := e.svc.Reveal(ctx, a, sid, s)
		if err != nil || !strings.HasPrefix(m.Phone, "+84") || m.FullName != "Mai Lan" {
			t.Fatalf("Reveal = %+v, %v", m, err)
		}
		if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'pii.reveal' AND actor_user_id = $1 AND entity_id = $2`, a, s); n != 1 {
			t.Errorf("%d reveal audit rows, want 1", n)
		}
		if _, err := e.svc.Reveal(ctx, a, sid, uuid.NewString()); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("unknown member: %v", err)
		}
		if _, err := e.svc.Reveal(ctx, a, sid, "x"); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("bad id: %v", err)
		}
		if _, err := e.svc.Reveal(ctx, a, uuid.NewString(), s); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("no session: %v", err)
		}
	})

	t.Run("a bad role, id or phone is invalid and touches nothing", func(t *testing.T) {
		reset()
		a, sid := e.admin(time.Minute)
		s := e.signIn()
		if _, err := e.grant(a, sid, s.phone, "OWNER"); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("bad role: %v", err)
		}
		if _, err := e.grant(a, sid, "12345", "SUPPORT"); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("bad phone: %v", err)
		}
		if err := e.revoke(a, sid, "not-a-uuid", "SUPPORT"); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("bad id: %v", err)
		}
		if err := e.revoke(a, sid, s.id, "OWNER"); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("bad role on revoke: %v", err)
		}
		if _, err := e.svc.EnrollCode(ctx, a, sid, "not-a-uuid"); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("bad id on enroll: %v", err)
		}
	})
}

func sumOf(code string) string {
	h := sha256.Sum256([]byte(strings.ToUpper(code)))
	return hex.EncodeToString(h[:])
}
