package service_test

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"sync"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

const stepPath = "/admin/api/v1/catalog/products/p1/skus/s1/price"

func bodyHash(body string) string {
	h := sha256.Sum256([]byte(body))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// stepSession signs a fresh admin in and returns its user id, session id and authenticator.
func (e *adminEnv) stepSession() (uid, sid string, au *authenticator) {
	e.t.Helper()
	s, au := e.enrolled()
	got, err := e.login(au)
	if err != nil {
		e.t.Fatal(err)
	}
	_, sid, _ = e.issuer.Verify(got.AccessToken)
	return s.id, sid, au
}

// signed runs begin and finish for the request and returns the step-up id.
func (e *adminEnv) signed(uid, sid string, au *authenticator, method, path, body string) string {
	e.t.Helper()
	id, opts, err := e.auth.BeginStepUp(ctx, uid, sid, method, path, bodyHash(body))
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.auth.FinishStepUp(ctx, uid, sid, id, au.get(opts)); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func TestStepUp(t *testing.T) {
	e := newAdminEnv(t)
	const body = `{"price":"100000"}`

	t.Run("a signed step-up is spent once, by the request it was bound to", func(t *testing.T) {
		uid, sid, au := e.stepSession()
		id := e.signed(uid, sid, au, "POST", stepPath, body)
		if err := e.auth.ConsumeStepUp(ctx, uid, sid, id, "POST", stepPath, bodyHash(body)); err != nil {
			t.Fatal(err)
		}
		if err := e.auth.ConsumeStepUp(ctx, uid, sid, id, "POST", stepPath, bodyHash(body)); !errors.Is(err, model.ErrStepUp) {
			t.Errorf("second use: %v", err)
		}
	})

	t.Run("another method, path or body byte is refused, and the step-up is gone", func(t *testing.T) {
		uid, sid, au := e.stepSession()
		for name, c := range map[string][3]string{"method": {"PATCH", stepPath, body}, "path": {"POST", stepPath + "x", body}, "body": {"POST", stepPath, body + " "}} {
			id := e.signed(uid, sid, au, "POST", stepPath, body)
			if err := e.auth.ConsumeStepUp(ctx, uid, sid, id, c[0], c[1], bodyHash(c[2])); !errors.Is(err, model.ErrStepUp) {
				t.Errorf("%s: %v", name, err)
			}
			if err := e.auth.ConsumeStepUp(ctx, uid, sid, id, "POST", stepPath, bodyHash(body)); !errors.Is(err, model.ErrStepUp) {
				t.Errorf("%s: the right request after the wrong one: %v", name, err)
			}
		}
	})

	t.Run("an unsigned step-up cannot be consumed", func(t *testing.T) {
		uid, sid, _ := e.stepSession()
		id, _, err := e.auth.BeginStepUp(ctx, uid, sid, "POST", stepPath, bodyHash(body))
		if err != nil {
			t.Fatal(err)
		}
		if err := e.auth.ConsumeStepUp(ctx, uid, sid, id, "POST", stepPath, bodyHash(body)); !errors.Is(err, model.ErrStepUp) {
			t.Errorf("%v", err)
		}
	})

	t.Run("another session or admin cannot use it", func(t *testing.T) {
		uid, sid, au := e.stepSession()
		uid2, sid2, _ := e.stepSession()
		id := e.signed(uid, sid, au, "POST", stepPath, body)
		for name, who := range map[string][2]string{"session": {uid, sid2}, "admin": {uid2, sid}} {
			if err := e.auth.ConsumeStepUp(ctx, who[0], who[1], id, "POST", stepPath, bodyHash(body)); err == nil {
				t.Errorf("%s: consumed", name)
			}
		}
	})

	t.Run("a logged-out session cannot consume", func(t *testing.T) {
		uid, sid, au := e.stepSession()
		id := e.signed(uid, sid, au, "POST", stepPath, body)
		if err := e.cache.Del(ctx, "admin:session:"+sid); err != nil {
			t.Fatal(err)
		}
		if err := e.auth.ConsumeStepUp(ctx, uid, sid, id, "POST", stepPath, bodyHash(body)); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("%v", err)
		}
	})

	t.Run("two consumes at once: one wins", func(t *testing.T) {
		uid, sid, au := e.stepSession()
		id := e.signed(uid, sid, au, "POST", stepPath, body)
		var wg sync.WaitGroup
		var mu sync.Mutex
		wins := 0
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if e.auth.ConsumeStepUp(ctx, uid, sid, id, "POST", stepPath, bodyHash(body)) == nil {
					mu.Lock()
					wins++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if wins != 1 {
			t.Errorf("%d consumes won", wins)
		}
	})

	t.Run("a signature without user verification is refused", func(t *testing.T) {
		uid, sid, au := e.stepSession()
		au.uv = false
		id, opts, err := e.auth.BeginStepUp(ctx, uid, sid, "POST", stepPath, bodyHash(body))
		if err != nil {
			t.Fatal(err)
		}
		refused(t, "uv=false", e.auth.FinishStepUp(ctx, uid, sid, id, au.get(opts)))
	})

	t.Run("a bad request description is refused", func(t *testing.T) {
		uid, sid, _ := e.stepSession()
		for name, c := range map[string][3]string{"verb": {"DELETE", stepPath, bodyHash(body)}, "path": {"POST", "/api/graphql", bodyHash(body)}, "hash": {"POST", stepPath, "short"}} {
			if _, _, err := e.auth.BeginStepUp(ctx, uid, sid, c[0], c[1], c[2]); !errors.Is(err, model.ErrInvalidArgument) {
				t.Errorf("%s: %v", name, err)
			}
		}
	})

	t.Run("five wrong signatures in a row end the session", func(t *testing.T) {
		uid, sid, au := e.stepSession()
		for i := 0; i < model.StepUpStrikes; i++ {
			id, opts, err := e.auth.BeginStepUp(ctx, uid, sid, "POST", stepPath, bodyHash(body))
			if err != nil {
				t.Fatalf("try %d: %v", i, err)
			}
			refused(t, "wrong rp", e.auth.FinishStepUp(ctx, uid, sid, id, au.sign(opts, "evil.test")))
		}
		if _, _, err := e.auth.BeginStepUp(ctx, uid, sid, "POST", stepPath, bodyHash(body)); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("session still alive: %v", err)
		}
	})
}
