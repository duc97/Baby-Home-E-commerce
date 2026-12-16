package service_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/testdb"
)

const (
	rpID   = "admin.nhabe.test"
	origin = "https://admin.nhabe.test"
)

// adminEnv is the staff sign-in on a real Postgres and cache, with a clock the test moves.
type adminEnv struct {
	*acctEnv
	auth   *service.AdminAuth
	issuer *authn.Issuer
	roles  *repository.Roles
	logs   *bytes.Buffer
	mu     sync.Mutex
	off    time.Duration // the clock runs with real time, shifted by what the test advanced
}

func newAdminEnv(t *testing.T) *adminEnv {
	t.Helper()
	e := &adminEnv{acctEnv: newAcctEnv(t), logs: &bytes.Buffer{}}
	var err error
	if e.issuer, err = authn.NewAdminIssuer(strings.Repeat("0b", 32)); err != nil {
		t.Fatal(err)
	}
	e.auth, err = service.NewAdminAuth(repository.NewPasskeys(e.pool), e.cache, e.otp, e.issuer,
		service.AdminConfig{RPID: rpID, Origins: []string{origin}, Tunables: model.DefaultTunables}, e.clock, slog.New(slog.NewTextHandler(e.logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	e.roles = repository.NewRoles(e.pool)
	return e
}

func (e *adminEnv) clock() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return time.Now().Add(e.off) }

func (e *adminEnv) advance(d time.Duration) { e.mu.Lock(); e.off += d; e.mu.Unlock() }

// staff is a signed-in shopper who holds the ADMIN role and an enrollment code from the operator.
func (e *adminEnv) staff() (s shopper, code string) {
	e.t.Helper()
	s = e.signIn()
	e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, 'ADMIN', $1)`, s.id)
	code, err := service.NewEnrollCode(ctx, e.cache, s.id)
	if err != nil {
		e.t.Fatal(err)
	}
	return s, code
}

// begin starts a registration and returns the ceremony and the options; the OTP it sent is the sender's last.
func (e *adminEnv) begin(code string) (string, []byte, error) {
	e.endCooldown()
	return e.auth.BeginRegistration(ctx, code)
}

// enroll runs a whole registration with a new authenticator.
func (e *adminEnv) enroll(code string) (*authenticator, error) {
	e.t.Helper()
	au := newAuthenticator(e.t, origin, rpID)
	id, opts, err := e.begin(code)
	if err != nil {
		return nil, err
	}
	return au, e.auth.FinishRegistration(ctx, id, e.sender.last().code, au.create(opts))
}

func (e *adminEnv) login(au *authenticator) (service.AdminSession, error) {
	e.t.Helper()
	id, opts, err := e.auth.BeginLogin(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.auth.FinishLogin(ctx, id, au.get(opts))
}

func (e *adminEnv) enrolled() (shopper, *authenticator) {
	e.t.Helper()
	s, code := e.staff()
	au, err := e.enroll(code)
	if err != nil {
		e.t.Fatal(err)
	}
	return s, au
}

func refused(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, model.ErrAdminAuth) {
		t.Errorf("%s: %v, want the one sign-in failed answer", what, err)
	}
}

func TestStaffEnrollmentAndSignIn(t *testing.T) {
	e := newAdminEnv(t)

	t.Run("a passkey signs a staff member in, with a token that only the staff verifier takes", func(t *testing.T) {
		s, au := e.enrolled()
		if n := e.count(`SELECT count(*) FROM webauthn_credentials WHERE user_id = $1`, s.id); n != 1 {
			t.Fatalf("%d passkeys stored, want 1", n)
		}
		got, err := e.login(au)
		if err != nil {
			t.Fatal(err)
		}
		if uid, sid, r := e.issuer.Verify(got.AccessToken); r != authn.Valid || uid != s.id || sid == "" {
			t.Errorf("token: %q %q %v", uid, sid, r)
		}
		if shopper, _ := authn.NewIssuer(strings.Repeat("0b", 32)); shopper != nil {
			if _, _, r := shopper.Verify(got.AccessToken); r == authn.Valid {
				t.Error("a shopper's verifier took a staff token")
			}
		}
		if len(got.Roles) != 1 || got.Roles[0] != "ADMIN" || got.Session == "" || !got.AccessExpires.After(time.Now()) {
			t.Errorf("session = %+v", got)
		}
		// the audit rows name ids only: no phone anywhere in them, and the passkey's id in hex
		var rows []string
		r, _ := e.pool.Query(ctx, `SELECT action || ' ' || actor_user_id::text || ' ' || coalesce(after::text, '') FROM admin_audit_log WHERE entity_id = $1 ORDER BY created_at, id`, s.id)
		for r.Next() {
			var row string
			_ = r.Scan(&row)
			rows = append(rows, row)
		}
		r.Close()
		joined := strings.Join(rows, "\n")
		for _, want := range []string{"passkey.register " + s.id, "admin.login " + s.id, hex.EncodeToString(au.credID)} {
			if !strings.Contains(joined, want) {
				t.Errorf("audit lacks %q:\n%s", want, joined)
			}
		}
		if strings.Contains(joined, s.phone) || strings.Contains(joined, s.phone[3:]) {
			t.Errorf("a phone is in the audit rows:\n%s", joined)
		}
		if hits, err := testdb.Leftovers(ctx, e.pool, s.phone); err != nil || strings.Contains(strings.Join(hits, " "), "admin_audit_log") || strings.Contains(strings.Join(hits, " "), "webauthn") {
			t.Errorf("the phone is found in %v, %v", hits, err)
		}
	})

	t.Run("the passkey's names are neutral and the user handle is 16 bytes", func(t *testing.T) {
		s, code := e.staff()
		_, opts, err := e.begin(code)
		if err != nil {
			t.Fatal(err)
		}
		au := newAuthenticator(t, origin, rpID)
		au.create(opts)
		if len(au.handle) != 16 || hex.EncodeToString(au.handle) != strings.ReplaceAll(s.id, "-", "") {
			t.Errorf("user handle %x is not the 16 bytes of %s", au.handle, s.id)
		}
		name := "nhabe-admin-" + hex.EncodeToString(au.handle[12:])
		if strings.Count(string(opts), name) != 2 || strings.Contains(string(opts), s.phone) {
			t.Errorf("name and displayName must both be %q, and no phone: %s", name, opts)
		}
	})

	t.Run("a role without a passkey gets nothing, and an unknown passkey is refused", func(t *testing.T) {
		e.staff()
		_, err := e.login(newAuthenticator(t, origin, rpID))
		refused(t, "an authenticator the server never saw", err)
	})

	t.Run("enrollment needs the code and the OTP, each alone fails", func(t *testing.T) {
		var s shopper
		for name, c := range map[string]string{"no code": "", "a made-up code": "ABCDEFGHIJKLMNOPQRSTUVWXYZ", "a short code": "ABC"} {
			_, _, err := e.begin(c)
			refused(t, name, err)
		}
		// a ceremony of its own for each OTP mistake (it is single use, and a phone gets 2 codes an hour)
		for name, otp := range map[string]func() string{
			"a wrong OTP": func() string { return "000000" },
			"no OTP":      func() string { return "" },
			"a sign-in OTP of the same phone": func() string {
				if _, err := e.otp.SendCode(ctx, model.PurposeSignIn, s.phone); err != nil {
					t.Fatal(err)
				}
				return e.sender.last().code
			},
		} {
			var code string
			s, code = e.staff()
			au := newAuthenticator(t, origin, rpID)
			id, opts, err := e.begin(code)
			if err != nil {
				t.Fatal(err)
			}
			refused(t, name, e.auth.FinishRegistration(ctx, id, otp(), au.create(opts)))
			if n := e.count(`SELECT count(*) FROM webauthn_credentials WHERE user_id = $1`, s.id); n != 0 {
				t.Errorf("%s: %d passkeys stored", name, n)
			}
		}
	})

	t.Run("the code survives a cancelled ceremony, is used up by a success, and expires", func(t *testing.T) {
		_, code := e.staff()
		if _, _, err := e.begin(code); err != nil { // begun, never finished
			t.Fatal(err)
		}
		au, err := e.enroll(code)
		if err != nil {
			t.Fatalf("the code after a cancelled ceremony: %v", err)
		}
		_, _, err = e.begin(code)
		refused(t, "the code after a success", err)
		if _, err := e.login(au); err != nil {
			t.Error(err)
		}

		_, code = e.staff()
		if err := e.raw.PExpire(ctx, "admin:enroll:"+sha(strings.ToUpper(code)), time.Millisecond).Err(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
		_, _, err = e.begin(code)
		refused(t, "an expired code", err)

		_, code = e.staff() // the code is consumed between begin and finish: only one finish wins
		au = newAuthenticator(t, origin, rpID)
		id, opts, _ := e.begin(code)
		cred := au.create(opts)
		otp := e.sender.last().code
		if err := e.raw.Del(ctx, "admin:enroll:"+sha(strings.ToUpper(code))).Err(); err != nil {
			t.Fatal(err)
		}
		refused(t, "a code used up meanwhile", e.auth.FinishRegistration(ctx, id, otp, cred))
	})

	t.Run("a registration or sign-in ceremony works once", func(t *testing.T) {
		_, code := e.staff()
		au := newAuthenticator(t, origin, rpID)
		id, opts, _ := e.begin(code)
		cred := au.create(opts)
		otp := e.sender.last().code
		if err := e.auth.FinishRegistration(ctx, id, otp, cred); err != nil {
			t.Fatal(err)
		}
		refused(t, "the same registration again", e.auth.FinishRegistration(ctx, id, otp, cred))

		id, opts, _ = e.auth.BeginLogin(ctx)
		resp := au.get(opts)
		if _, err := e.auth.FinishLogin(ctx, id, resp); err != nil {
			t.Fatal(err)
		}
		_, err := e.auth.FinishLogin(ctx, id, resp)
		refused(t, "the same assertion again", err)
		_, err = e.auth.FinishLogin(ctx, "0123456789abcdef0123456789abcdef", resp)
		refused(t, "an unknown ceremony", err)
		// without a counter the ceremony is all that stops a replay
		nc := newAuthenticator(t, origin, rpID)
		nc.noCount = true
		_, code = e.staff()
		cid, copts, _ := e.begin(code)
		if err := e.auth.FinishRegistration(ctx, cid, e.sender.last().code, nc.create(copts)); err != nil {
			t.Fatal(err)
		}
		id, opts, _ = e.auth.BeginLogin(ctx)
		resp = nc.get(opts)
		if _, err := e.auth.FinishLogin(ctx, id, resp); err != nil {
			t.Fatal(err)
		}
		_, err = e.auth.FinishLogin(ctx, id, resp)
		refused(t, "a replay to a key with no counter", err)
		// a login ceremony is not a registration one
		id, _, _ = e.auth.BeginLogin(ctx)
		refused(t, "a login ceremony as a registration", e.auth.FinishRegistration(ctx, id, otp, cred))
	})
}

func TestStaffSignInRefusals(t *testing.T) {
	e := newAdminEnv(t)
	s, au := e.enrolled()

	t.Run("user verification is required", func(t *testing.T) {
		au.uv = false
		_, err := e.login(au)
		refused(t, "an assertion without UV", err)
		au.uv = true

		// at registration too
		_, code := e.staff()
		no := newAuthenticator(t, origin, rpID)
		no.uv = false
		id, opts, _ := e.begin(code)
		refused(t, "a registration without UV", e.auth.FinishRegistration(ctx, id, e.sender.last().code, no.create(opts)))
	})

	t.Run("a changed backup-eligible flag is refused, a changed backup state is recorded", func(t *testing.T) {
		au.be = false
		_, err := e.login(au)
		refused(t, "BE flipped", err)
		au.be, au.bs = true, false
		if _, err := e.login(au); err != nil {
			t.Fatal(err)
		}
		var bs bool
		if err := e.pool.QueryRow(ctx, `SELECT backup_state FROM webauthn_credentials WHERE user_id = $1`, s.id).Scan(&bs); err != nil || bs {
			t.Errorf("backup_state = %v, %v after a login that reported false", bs, err)
		}
		au.bs = true
	})

	t.Run("a sign count that does not grow is refused as a possible clone and logged", func(t *testing.T) {
		if _, err := e.login(au); err != nil {
			t.Fatal(err)
		}
		au.count -= 2 // the next get is one below the stored count
		_, err := e.login(au)
		refused(t, "a counter that went backwards", err)
		if !strings.Contains(e.logs.String(), "possible clone") {
			t.Error("no clone warning in the log")
		}
		au.count += 10
		if _, err := e.login(au); err != nil {
			t.Errorf("a counter ahead of the stored one: %v", err)
		}
	})

	t.Run("another origin or relying party is refused", func(t *testing.T) {
		for name, mutate := range map[string]func(*authenticator){
			"origin": func(a *authenticator) { a.origin = "https://evil.test" },
			"rpID":   func(a *authenticator) { a.rpID = "evil.test" },
		} {
			evil := *au
			mutate(&evil)
			_, err := e.login(&evil)
			refused(t, name, err)
		}
	})

	t.Run("a user handle that is not 16 bytes is refused", func(t *testing.T) {
		for name, h := range map[string][]byte{"8 bytes": au.handle[:8], "32 bytes": append(append([]byte{}, au.handle...), au.handle...), "none": {}} {
			odd := *au
			odd.handleOverride = h
			_, err := e.login(&odd)
			refused(t, name, err)
		}
	})

	t.Run("a locked account is refused", func(t *testing.T) {
		e.exec(`UPDATE users SET status = 'LOCKED' WHERE id = $1`, s.id)
		_, err := e.login(au)
		refused(t, "a locked account", err)
		e.exec(`UPDATE users SET status = 'ACTIVE' WHERE id = $1`, s.id)
	})

	t.Run("a role revoked after the passkey was made is refused at sign-in", func(t *testing.T) {
		e.exec(`DELETE FROM user_roles WHERE user_id = $1`, s.id) // by hand: the passkey stays, so only the role check can stop it
		_, err := e.login(au)
		refused(t, "no role", err)
	})
}

func TestStaffRevokeKillsPasskeys(t *testing.T) {
	e := newAdminEnv(t)
	rctx := logging.WithRequestID(ctx, "cli-test")
	s, au := e.enrolled()
	e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, 'SUPPORT', $1)`, s.id)

	if _, err := e.roles.Revoke(rctx, s.phone, "ADMIN"); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM webauthn_credentials WHERE user_id = $1`, s.id); n != 1 {
		t.Fatalf("%d passkeys after revoking one of two roles, want 1", n)
	}
	if _, err := e.login(au); err != nil {
		t.Fatalf("the passkey while a role is left: %v", err)
	}
	if _, err := e.roles.Revoke(rctx, s.phone, "SUPPORT"); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM webauthn_credentials WHERE user_id = $1`, s.id); n != 0 {
		t.Errorf("%d passkeys after the last role was revoked", n)
	}
	var before string
	if err := e.pool.QueryRow(ctx, `SELECT before::text FROM admin_audit_log WHERE action = 'passkey.revoke_all' AND entity_id = $1`, s.id).Scan(&before); err != nil || before != `{"credentials": 1}` {
		t.Errorf("passkey.revoke_all audit: %q, %v", before, err)
	}
	_, err := e.login(au)
	refused(t, "the passkey of a user with no role", err)

	// the account can now be closed, and nothing of the passkey is left to identify the person
	id, otp := e.deletionCode(s)
	if err := e.acct.Delete(ctx, s.id, s.sid, id, otp); err != nil {
		t.Fatal(err)
	}
	if left, err := testdb.Reidentifiable(ctx, e.pool, s.id); err != nil || len(left) != 0 {
		t.Errorf("a closed staff account is still found in %v, %v", left, err)
	}

	// a new grant does not bring an old passkey back: it needs a new enrollment
	s2, au2 := e.enrolled()
	if _, err := e.roles.Revoke(rctx, s2.phone, "ADMIN"); err != nil {
		t.Fatal(err)
	}
	e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, 'ADMIN', $1)`, s2.id)
	_, err = e.login(au2)
	refused(t, "the old passkey after a new grant", err)
}

func TestStaffSessions(t *testing.T) {
	e := newAdminEnv(t)
	s, au := e.enrolled()
	signed, err := e.login(au)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("a refresh gives a new token and keeps the session", func(t *testing.T) {
		got, err := e.auth.Refresh(ctx, signed.Session)
		if err != nil {
			t.Fatal(err)
		}
		if uid, _, r := e.issuer.Verify(got.AccessToken); r != authn.Valid || uid != s.id || got.Session != "" || len(got.Roles) != 1 {
			t.Errorf("refresh = %+v (%q, %v)", got, uid, r)
		}
		refused(t, "garbage", errOf(e.auth.Refresh(ctx, "nope")))
		refused(t, "an unknown token", errOf(e.auth.Refresh(ctx, strings.Repeat("A", 43))))
	})

	t.Run("a session is idle for 30 minutes and ends 8 hours after sign-in", func(t *testing.T) {
		e.advance(20 * time.Minute)
		got, err := e.auth.Refresh(ctx, signed.Session)
		if err != nil {
			t.Fatal(err)
		}
		if d := got.SessionExpires.Sub(e.clock()); d > model.AdminSessionIdle || d < model.AdminSessionIdle-time.Second {
			t.Errorf("idle window after a refresh = %v", d)
		}
		e.advance(7*time.Hour + 30*time.Minute) // 7h50 after sign-in: 10 minutes of the 8 hours are left
		got, err = e.auth.Refresh(ctx, signed.Session)
		if err != nil {
			t.Fatal(err)
		}
		if d := got.SessionExpires.Sub(e.clock()); d > 11*time.Minute || d < 9*time.Minute {
			t.Errorf("window near the cap = %v, want about 10 minutes", d)
		}
		e.advance(11 * time.Minute)
		refused(t, "past the 8 hours", errOf(e.auth.Refresh(ctx, signed.Session)))
	})

	t.Run("a revoked role ends the session at the next refresh", func(t *testing.T) {
		s2, au2 := e.enrolled()
		got, err := e.login(au2)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.roles.Revoke(logging.WithRequestID(ctx, "cli-test"), s2.phone, "ADMIN"); err != nil {
			t.Fatal(err)
		}
		refused(t, "after the revoke", errOf(e.auth.Refresh(ctx, got.Session)))
		if n, _ := e.raw.Exists(ctx, "admin:session:"+sha(got.Session)).Result(); n != 0 {
			t.Error("the session is still in the cache")
		}
	})

	t.Run("logout kills the session, and is idempotent", func(t *testing.T) {
		_, au3 := e.enrolled()
		got, err := e.login(au3)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.auth.Logout(ctx, got.Session); err != nil {
			t.Fatal(err)
		}
		refused(t, "after logout", errOf(e.auth.Refresh(ctx, got.Session)))
		if err := e.auth.Logout(ctx, got.Session); err != nil {
			t.Errorf("second logout: %v", err)
		}
		if err := e.auth.Logout(ctx, "junk"); err != nil {
			t.Errorf("logout of junk: %v", err)
		}
	})

	t.Run("a cache that is down fails closed", func(t *testing.T) {
		_ = e.raw.Close()
		_ = e.cache.Close()
		_, _, err := e.auth.BeginLogin(ctx)
		if !errors.Is(err, model.ErrUnavailable) {
			t.Errorf("BeginLogin with the cache closed: %v, want ErrUnavailable", err)
		}
	})
}

// review fixes: stale sessions, duplicate authenticators, counters, clone audit, DB failures, log hygiene
func TestStaffReviewFixes(t *testing.T) {
	e := newAdminEnv(t)

	t.Run("a session from before a revoke and re-grant does not revive", func(t *testing.T) {
		s, au := e.enrolled()
		got, err := e.login(au)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
		e.exec(`DELETE FROM user_roles WHERE user_id = $1`, s.id)
		e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, 'ADMIN', $1)`, s.id)
		refused(t, "a stale session after a new grant", errOf(e.auth.Refresh(ctx, got.Session)))
		if n, _ := e.raw.Exists(ctx, "admin:session:"+sha(got.Session)).Result(); n != 0 {
			t.Error("the stale session is still in the cache")
		}
	})

	t.Run("an enrolled authenticator is excluded, and a duplicate credential is the one answer", func(t *testing.T) {
		s, au := e.enrolled()
		code, err := service.NewEnrollCode(ctx, e.cache, s.id)
		if err != nil {
			t.Fatal(err)
		}
		_, opts, err := e.begin(code)
		if err != nil || !strings.Contains(string(opts), b64.EncodeToString(au.credID)) {
			t.Errorf("excludeCredentials lacks the enrolled passkey: %v %s", err, opts)
		}
		_, code2 := e.staff() // another account, the same authenticator
		id, opts, _ := e.begin(code2)
		refused(t, "a credential id enrolled already", e.auth.FinishRegistration(ctx, id, e.sender.last().code, au.create(opts)))
	})

	t.Run("a lower sign count never lowers the stored one", func(t *testing.T) {
		s, au := e.enrolled()
		for range 3 {
			if _, err := e.login(au); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := repository.NewPasskeys(e.pool).Login(ctx, s.id, model.Passkey{CredentialID: au.credID, SignCount: 1}); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := e.pool.QueryRow(ctx, `SELECT sign_count FROM webauthn_credentials WHERE user_id = $1`, s.id).Scan(&n); err != nil || n != 3 {
			t.Errorf("sign_count = %d, %v; want 3", n, err)
		}
	})

	t.Run("a clone warning is audited with ids only, and the sign-in is refused", func(t *testing.T) {
		s, au := e.enrolled()
		if _, err := e.login(au); err != nil {
			t.Fatal(err)
		}
		au.count -= 2
		_, err := e.login(au)
		refused(t, "a clone", err)
		var after string
		if err := e.pool.QueryRow(ctx, `SELECT actor_user_id::text || after::text FROM admin_audit_log WHERE action = 'admin.clone_warning' AND entity_id = $1`, s.id).Scan(&after); err != nil ||
			!strings.Contains(after, s.id) || !strings.Contains(after, hex.EncodeToString(au.credID)) {
			t.Errorf("clone audit row: %q, %v", after, err)
		}
	})

	t.Run("a database failure at sign-in is unavailable, not a bad assertion", func(t *testing.T) {
		_, au := e.enrolled()
		down, err := service.NewAdminAuth(failingList{repository.NewPasskeys(e.pool)}, e.cache, e.otp, e.issuer,
			service.AdminConfig{RPID: rpID, Origins: []string{origin}, Tunables: model.DefaultTunables}, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal(err)
		}
		id, opts, _ := down.BeginLogin(ctx)
		if _, err := down.FinishLogin(ctx, id, au.get(opts)); !errors.Is(err, model.ErrUnavailable) {
			t.Errorf("FinishLogin with the database failing: %v, want ErrUnavailable", err)
		}
	})

	t.Run("refusals log the error class and a short message", func(t *testing.T) {
		e.logs.Reset()
		id, _, _ := e.auth.BeginLogin(ctx)
		_, _ = e.auth.FinishLogin(ctx, id, []byte(`{"id":"`+strings.Repeat("Z", 500)+`"}`))
		if l := e.logs.String(); !strings.Contains(l, "error_type=") || strings.Contains(l, strings.Repeat("Z", 150)) {
			t.Errorf("log line: %s", l)
		}
	})
}

// slowRoles is the store whose first Roles call stops until the test lets it go: a Refresh stuck between reading its session
// and renewing it.
type slowRoles struct {
	*repository.Passkeys
	reached, release chan struct{}
	once             *sync.Once
}

func (s slowRoles) Roles(ctx context.Context, userID string) ([]string, time.Time, error) {
	s.once.Do(func() { close(s.reached); <-s.release })
	return s.Passkeys.Roles(ctx, userID)
}

// A logout that lands while a Refresh is between its read and its write must end the session: renewing it afterwards would
// bring a signed-out staff session back for up to the idle time.
func TestStaffRefreshDoesNotResurrectALoggedOutSession(t *testing.T) {
	e := newAdminEnv(t)
	_, au := e.enrolled()
	signed, err := e.login(au)
	if err != nil {
		t.Fatal(err)
	}
	slow := slowRoles{Passkeys: repository.NewPasskeys(e.pool), reached: make(chan struct{}), release: make(chan struct{}), once: &sync.Once{}}
	stuck, err := service.NewAdminAuth(slow, e.cache, e.otp, e.issuer, service.AdminConfig{RPID: rpID, Origins: []string{origin}, Tunables: model.DefaultTunables}, e.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := stuck.Refresh(ctx, signed.Session); done <- err }()
	<-slow.reached
	if err := e.auth.Logout(ctx, signed.Session); err != nil {
		t.Fatal(err)
	}
	close(slow.release)
	refused(t, "the refresh that was already under way", <-done)
	refused(t, "the session after the logout", errOf(e.auth.Refresh(ctx, signed.Session)))
}

// failingList is the store with a database that cannot list passkeys.
type failingList struct{ *repository.Passkeys }

func (failingList) List(context.Context, string) ([]model.Passkey, error) {
	return nil, errors.New("connection refused")
}

func errOf[T any](_ T, err error) error { return err }

func sha(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
