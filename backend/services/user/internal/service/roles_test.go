package service_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/testdb"
)

// waiters polls (up to 5 s) until n backends wait on a lock, and reports whether they do.
func waiters(e *acctEnv, n int) bool {
	e.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if e.count(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock'`) == n {
			return true
		}
	}
	return false
}

func TestRoles(t *testing.T) {
	e := newAcctEnv(t)
	roles := repository.NewRoles(e.pool)
	rctx := logging.WithRequestID(ctx, "cli-test")
	reset := func() { e.exec(`DELETE FROM user_roles`) } // each case starts with no admin

	audits := func(id string) (actions []string) {
		rows, err := e.pool.Query(ctx, `SELECT action FROM admin_audit_log WHERE entity_type = 'user' AND entity_id = $1 ORDER BY created_at, id`, id)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var a string
			if err := rows.Scan(&a); err != nil {
				t.Fatal(err)
			}
			actions = append(actions, a)
		}
		return actions
	}

	t.Run("bootstrap grants ADMIN, audits it, and is refused once an admin exists", func(t *testing.T) {
		reset()
		s := e.signIn()
		id, err := roles.Bootstrap(rctx, s.phone)
		if err != nil || id != s.id {
			t.Fatalf("Bootstrap = %q, %v", id, err)
		}
		var by, req, actor, before string
		var after map[string]string
		if err := e.pool.QueryRow(ctx, `SELECT granted_by::text FROM user_roles WHERE user_id = $1 AND role = 'ADMIN'`, s.id).Scan(&by); err != nil || by != s.id {
			t.Errorf("granted_by = %q, %v", by, err)
		}
		if err := e.pool.QueryRow(ctx, `SELECT request_id, actor_user_id::text, coalesce(before::text, 'NULL'), after FROM admin_audit_log WHERE action = 'role.grant' AND entity_id = $1`, s.id).
			Scan(&req, &actor, &before, &after); err != nil {
			t.Fatal(err)
		}
		if req != "cli-test" || actor != "00000000-0000-0000-0000-000000000000" || before != "NULL" || after["role"] != "ADMIN" || after["granted_by"] != s.id {
			t.Errorf("audit row: request %q actor %q before %q after %v", req, actor, before, after)
		}
		if _, err := roles.Bootstrap(rctx, e.signIn().phone); !errors.Is(err, model.ErrAdminExists) {
			t.Errorf("second bootstrap = %v, want ErrAdminExists", err)
		}
		if _, err := roles.Bootstrap(rctx, s.phone); !errors.Is(err, model.ErrAdminExists) {
			t.Errorf("bootstrap of the admin again = %v, want ErrAdminExists", err)
		}
	})

	t.Run("bootstraps run one at a time, so there is exactly one admin", func(t *testing.T) {
		reset()
		a, b := e.signIn(), e.signIn()
		// A bootstrap of a waits on a's row lock, holding its place in line; b's must queue behind it
		// instead of seeing "no admin" and winning.
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, a.id); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, p := range []string{a.phone, b.phone} {
			wg.Add(1)
			go func() { defer wg.Done(); _, errs[i] = roles.Bootstrap(rctx, p) }()
			if !waiters(e, i+1) {
				t.Errorf("bootstrap %d is not waiting on a lock", i+1)
			}
		}
		if n := e.count(`SELECT count(*) FROM user_roles WHERE role = 'ADMIN'`); n != 0 {
			t.Errorf("%d admins while the first bootstrap is still waiting: the second did not queue behind it", n)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if n := e.count(`SELECT count(*) FROM user_roles WHERE role = 'ADMIN'`); n != 1 || errs[0] != nil || !errors.Is(errs[1], model.ErrAdminExists) {
			t.Errorf("%d admins, errors %v: the first in line must win", n, errs)
		}
	})

	t.Run("an unknown, locked or deleted phone is not found and leaves no trace", func(t *testing.T) {
		reset()
		locked := e.signIn()
		e.exec(`UPDATE users SET status = 'LOCKED' WHERE id = $1`, locked.id)
		for name, phone := range map[string]string{"unknown": "+84900000000", "locked": locked.phone} {
			if _, err := roles.Bootstrap(rctx, phone); !errors.Is(err, model.ErrNotFound) {
				t.Errorf("%s: %v, want ErrNotFound", name, err)
			}
		}
		// The row lock makes a deletion that already started win: the bootstrap waits, then sees DELETED.
		s := e.signIn()
		commit := e.hold(s.id)
		done := make(chan error, 1)
		go func() { _, err := roles.Bootstrap(rctx, s.phone); done <- err }()
		if !waiters(e, 1) {
			t.Error("the bootstrap is not waiting for the deletion")
		}
		commit()
		if err := <-done; !errors.Is(err, model.ErrNotFound) {
			t.Errorf("bootstrap racing a deletion: %v, want ErrNotFound", err)
		}
		if n := e.count(`SELECT count(*) FROM user_roles`) + e.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'role.grant' AND entity_id IN ($1, $2)`, s.id, locked.id); n != 0 {
			t.Errorf("%d role or audit rows after refused bootstraps", n)
		}
	})

	t.Run("revoke removes the role, audits before/after, and the history reads grant then revoke", func(t *testing.T) {
		reset()
		s := e.signIn()
		if _, err := roles.Bootstrap(rctx, s.phone); err != nil {
			t.Fatal(err)
		}
		if _, err := roles.Revoke(rctx, s.phone, "SUPPORT"); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("revoking a role not held: %v, want ErrNotFound", err)
		}
		if _, err := roles.Revoke(rctx, "+84900000000", "ADMIN"); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("revoking from an unknown phone: %v, want ErrNotFound", err)
		}
		if id, err := roles.Revoke(rctx, s.phone, "ADMIN"); err != nil || id != s.id { // the last admin: allowed
			t.Fatalf("Revoke = %q, %v", id, err)
		}
		if n := e.count(`SELECT count(*) FROM user_roles WHERE user_id = $1`, s.id); n != 0 {
			t.Errorf("%d roles left", n)
		}
		var before map[string]string
		var after *string
		if err := e.pool.QueryRow(ctx, `SELECT before, after::text FROM admin_audit_log WHERE action = 'role.revoke' AND entity_id = $1`, s.id).Scan(&before, &after); err != nil {
			t.Fatal(err)
		}
		if before["role"] != "ADMIN" || before["granted_by"] != s.id || before["granted_at"] == "" || after != nil {
			t.Errorf("before %v after %v", before, after)
		}
		if got := strings.Join(audits(s.id), ","); got != "role.grant,role.revoke" {
			t.Errorf("history = %s", got)
		}
		if _, err := roles.Bootstrap(rctx, e.signIn().phone); err != nil { // break-glass: the next admin
			t.Errorf("bootstrap after the last admin was revoked: %v", err)
		}
	})

	t.Run("after a revoke the account can be deleted and the scan stays clean", func(t *testing.T) {
		reset()
		s := e.signIn()
		id, code := e.deletionCode(s) // asked before the role: a role holder cannot even request one
		if _, err := roles.Bootstrap(rctx, s.phone); err != nil {
			t.Fatal(err)
		}
		if err := e.acct.Delete(ctx, s.id, s.sid, id, code); !errors.Is(err, model.ErrRoleHeld) {
			t.Fatalf("deleting an admin: %v, want ErrRoleHeld", err)
		}
		if _, err := roles.Revoke(rctx, s.phone, "ADMIN"); err != nil {
			t.Fatal(err)
		}
		if err := e.acct.Delete(ctx, s.id, s.sid, id, code); err != nil {
			t.Fatal(err)
		}
		if left, err := testdb.Reidentifiable(ctx, e.pool, s.id); err != nil || len(left) != 0 {
			t.Errorf("the id is still in %v (%v)", left, err)
		}
		if _, err := roles.Revoke(context.Background(), s.phone, "ADMIN"); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("revoking a deleted account's role by its old phone: %v", err)
		}
	})

	t.Run("a change whose commit fails leaves neither the role nor an audit row", func(t *testing.T) {
		reset()
		owner := e.pool.Config().ConnConfig.Copy()
		owner.User = "user_migrator"
		db, err := pgx.ConnectConfig(ctx, owner)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close(ctx) }()
		// A deferred trigger fails at COMMIT, after the audit row is written: only an audit row written
		// in the same transaction disappears with it.
		failCommit := func() func() {
			for _, q := range []string{
				`CREATE FUNCTION t_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 't_fail'; END $$`,
				`CREATE CONSTRAINT TRIGGER t_fail AFTER INSERT OR DELETE ON user_roles DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION t_fail()`,
			} {
				if _, err := db.Exec(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			return func() {
				for _, q := range []string{`DROP TRIGGER t_fail ON user_roles`, `DROP FUNCTION t_fail()`} {
					if _, err := db.Exec(ctx, q); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		s := e.signIn()
		undo := failCommit()
		if _, err := roles.Bootstrap(rctx, s.phone); err == nil {
			t.Error("Bootstrap succeeded though its commit fails")
		}
		undo()
		if n := e.count(`SELECT count(*) FROM user_roles`) + e.count(`SELECT count(*) FROM admin_audit_log WHERE entity_id = $1`, s.id); n != 0 {
			t.Errorf("%d role or audit rows after a failed bootstrap", n)
		}
		if _, err := roles.Bootstrap(rctx, s.phone); err != nil {
			t.Fatal(err)
		}
		undo = failCommit()
		if _, err := roles.Revoke(rctx, s.phone, "ADMIN"); err == nil {
			t.Error("Revoke succeeded though its commit fails")
		}
		undo()
		if n := e.count(`SELECT count(*) FROM user_roles WHERE user_id = $1`, s.id); n != 1 {
			t.Errorf("%d roles after a failed revoke, want 1", n)
		}
		if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'role.revoke' AND entity_id = $1`, s.id); n != 0 {
			t.Errorf("%d revoke audit rows after a failed revoke", n)
		}
	})
}
