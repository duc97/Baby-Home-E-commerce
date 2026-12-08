package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
)

func TestEndingSessions(t *testing.T) {
	e := &staffEnv{acctEnv: newAcctEnv(t)}
	e.roles = repository.NewRoles(e.pool)
	e.svc = service.NewStaff(e.roles, e.cache, time.Now)
	dead := func(id, sid string) bool {
		_, err := e.svc.Passkeys(ctx, id, sid)
		return errors.Is(err, model.ErrUnauthenticated)
	}

	t.Run("logout-all ends every session of the caller only; a later sign-in lives", func(t *testing.T) {
		a, s1 := e.admin(time.Minute)
		s2 := e.session(a, time.Minute)
		b, sb := e.admin(time.Minute)
		if err := e.svc.LogoutAll(ctx, a, s1); err != nil {
			t.Fatal(err)
		}
		if !dead(a, s1) || !dead(a, s2) || dead(b, sb) {
			t.Error("logout-all must end both of a's sessions and none of b's")
		}
		time.Sleep(5 * time.Millisecond)
		if dead(a, e.session(a, 0)) {
			t.Error("a session begun after the end is dead")
		}
	})

	t.Run("revoking a role ends the target's sessions", func(t *testing.T) {
		a, as := e.admin(time.Minute)
		s, ss := e.holder("SUPPORT", time.Minute)
		if err := e.revoke(a, as, s, "SUPPORT"); err != nil {
			t.Fatal(err)
		}
		if !dead(s, ss) || dead(a, as) {
			t.Error("the revoked person's session must end, the actor's must not")
		}
	})

	t.Run("the operator's EndSessions ends the account's sessions at once", func(t *testing.T) {
		a, as := e.admin(time.Minute)
		if err := service.EndSessions(ctx, e.cache, a); err != nil || !dead(a, as) {
			t.Errorf("EndSessions: %v, dead %v", err, dead(a, as))
		}
	})
}
