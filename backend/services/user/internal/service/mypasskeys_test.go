package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
)

func TestOwnPasskeys(t *testing.T) {
	e := &staffEnv{acctEnv: newAcctEnv(t)}
	e.roles = repository.NewRoles(e.pool)
	e.svc = service.NewStaff(e.roles, e.cache, time.Now)
	key := func(owner string, n int) (ids []string) {
		for i := 0; i < n; i++ {
			var id string
			if err := e.pool.QueryRow(ctx, `INSERT INTO webauthn_credentials (id, user_id, credential_id, public_key, backup_eligible, backup_state)
				VALUES (gen_random_uuid(), $1, uuid_send(gen_random_uuid()), '\x00', true, false) RETURNING id::text`, owner).Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		return ids
	}

	a, as := e.holder("SUPPORT", time.Minute) // any staff role manages its own keys
	b, _ := e.admin(time.Minute)
	mine, theirs := key(a, 2), key(b, 2)

	got, err := e.svc.Passkeys(ctx, a, as)
	if err != nil || len(got) != 2 || !got[0].BackupEligible {
		t.Fatalf("Passkeys = %+v, %v", got, err)
	}
	if err := e.svc.RevokePasskey(ctx, a, as, theirs[0]); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("revoking someone else's key: %v, want ErrNotFound", err)
	}
	if err := e.svc.RevokePasskey(ctx, a, as, mine[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Passkeys(ctx, a, as); !errors.Is(err, model.ErrUnauthenticated) {
		t.Errorf("the session survived a passkey revoke: %v", err)
	}
	time.Sleep(5 * time.Millisecond)
	as = e.session(a, 0)
	if err := e.svc.RevokePasskey(ctx, a, as, mine[1]); !errors.Is(err, model.ErrLastPasskey) {
		t.Errorf("revoking the last key: %v, want ErrLastPasskey", err)
	}
	if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'passkey.revoke' AND actor_user_id = $1`, a); n != 1 {
		t.Errorf("%d revoke audit rows, want 1", n)
	}
	if err := e.svc.RevokePasskey(ctx, a, as, "nope"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("bad id: %v", err)
	}
}
