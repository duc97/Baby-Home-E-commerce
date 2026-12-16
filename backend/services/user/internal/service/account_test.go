package service_test

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/testdb"
)

// acctEnv is a real Postgres (as user_app) and Redis behind the whole sign-in, session and
// account-deletion path.
type acctEnv struct {
	*profEnv
	otp      *service.OTP
	sender   *fakeSender
	acct     *service.Account
	sessions *service.Sessions
	refresh  *repository.Refresh
	account  *repository.Account
	users    *repository.Users
	raw      *redis.Client
	cache    *cache.Client
}

func newAcctEnv(t *testing.T) *acctEnv {
	t.Helper()
	e := &acctEnv{profEnv: newProfEnv(t), sender: &fakeSender{}}
	url := cachetest.Start(t, cachetest.Servers["redis"])
	c, err := cache.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	e.cache = c
	s, err := url.Read()
	if err != nil {
		t.Fatal(err)
	}
	ropts, err := redis.ParseURL(s.Reveal())
	if err != nil {
		t.Fatal(err)
	}
	e.raw = redis.NewClient(ropts)
	t.Cleanup(func() { _ = e.raw.Close() })
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	e.users, e.refresh, e.account = repository.NewUsers(e.pool), repository.NewRefresh(e.pool), repository.NewAccount(e.pool)
	e.otp, err = service.NewOTP(repository.NewOTPStore(c), e.users, &fakeCaptcha{}, e.sender,
		service.Config{Key: []byte(strings.Repeat("k", 32)), BudgetPerHour: 100000, Clock: time.Now, Tunables: model.DefaultTunables}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	e.sessions = service.NewSessions(e.refresh, time.Now, quiet)
	e.acct = service.NewAccount(e.account, e.otp, time.Now)
	return e
}

// endCooldown stands in for 60 seconds passing between two codes for one phone.
func (e *acctEnv) endCooldown() {
	e.t.Helper()
	keys, err := e.raw.Keys(ctx, "otp:cooldown:*").Result()
	if err != nil {
		e.t.Fatal(err)
	}
	if len(keys) > 0 {
		if err := e.raw.Del(ctx, keys...).Err(); err != nil {
			e.t.Fatal(err)
		}
	}
}

type shopper struct{ id, sid, token, phone string }

// signIn runs the whole sign-in: a code, its verification, a session.
func (e *acctEnv) signIn() shopper {
	e.t.Helper()
	phone := nextPhone()
	if _, err := e.otp.RequestOtp(ctx, modeFor(e.users, phone), phone, testPassword, nextIP(), "token"); err != nil {
		e.t.Fatal(err)
	}
	s := e.sender.last()
	id, _, err := e.otp.VerifyOtp(ctx, modeFor(e.users, phone), s.id, phone, s.code, model.PolicyVersion, "Test Shopper", testPassword)
	if err != nil {
		e.t.Fatal(err)
	}
	token, sid, _, err := e.sessions.Start(ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return shopper{id, sid, token, e164(phone)}
}

// deletionCode asks for the code of a deletion and returns its request id and the code the sender got.
func (e *acctEnv) deletionCode(s shopper) (string, string) {
	e.t.Helper()
	e.endCooldown()
	id, err := e.acct.RequestDeletionOtp(ctx, s.id, s.sid)
	if err != nil {
		e.t.Fatal(err)
	}
	return id, e.sender.last().code
}

func (e *acctEnv) count(sql string, args ...any) (n int) {
	e.t.Helper()
	if err := e.pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *acctEnv) status(id string) string {
	e.t.Helper()
	var st string
	if err := e.pool.QueryRow(ctx, `SELECT status FROM users WHERE id = $1`, id).Scan(&st); err != nil {
		e.t.Fatal(err)
	}
	return st
}

// withRows gives the shopper a row in every table of the user database that can hold their id.
// The first return is another user, to whom the shopper once granted a role.
func (e *acctEnv) withRows(s shopper) (other string) {
	e.t.Helper()
	if _, err := e.svc.SetConsent(ctx, s.id, model.ConsentChildData, true, model.PolicyVersion); err != nil {
		e.t.Fatal(err)
	}
	e.child(s.id)
	e.addr(s.id, "W1")
	if _, err := e.svc.SetPrefs(ctx, s.id, []model.NotificationPref{{Topic: "PROMO", Enabled: true}}); err != nil {
		e.t.Fatal(err)
	}
	other = e.user("ACTIVE")
	e.exec(`INSERT INTO webauthn_credentials (id, user_id, credential_id, public_key, backup_eligible, backup_state, label) VALUES ($1, $2, $3, '\x02', false, false, 'key')`, uuid.New().String(), s.id, []byte(uuid.NewString()))
	e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, 'SUPPORT', $2)`, other, s.id)
	e.exec(`INSERT INTO admin_audit_log (id, actor_user_id, action, entity_type, entity_id) VALUES ($1, $2, 'role.grant', 'user', $3)`, uuid.New().String(), s.id, other)
	return other
}

// hold plays a deletion that has done its work but not committed: the row locked FOR UPDATE, the
// tokens gone, the account scrubbed. commit makes it visible.
func (e *acctEnv) hold(id string) (commit func()) {
	e.t.Helper()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, q := range []string{
		`SELECT id FROM users WHERE id = $1 FOR UPDATE`,
		`DELETE FROM refresh_tokens WHERE user_id = $1`,
		`UPDATE users SET phone_e164 = NULL, full_name = NULL, password_hash = NULL, status = 'DELETED', deleted_at = now() WHERE id = $1`,
	} {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			e.t.Fatal(err)
		}
	}
	return func() {
		if err := tx.Commit(ctx); err != nil {
			e.t.Fatal(err)
		}
	}
}

func TestAccount(t *testing.T) {
	e := newAcctEnv(t)

	t.Run("deleting removes what the matrix says and leaves nothing that names the person", func(t *testing.T) {
		s := e.signIn()
		other := e.withRows(s)
		consents := e.count(`SELECT count(*) FROM user_consents WHERE user_id = $1`, s.id)
		hits, err := testdb.Leftovers(ctx, e.pool, s.id)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"children.user_id", "addresses.user_id", "refresh_tokens.user_id", "webauthn_credentials.user_id",
			"notification_preferences.user_id", "user_consents.user_id", "outbox.aggregate_id", "outbox.payload", "admin_audit_log.actor_user_id", "user_roles.granted_by", "users.id"} {
			if !contains(hits, want) {
				t.Errorf("the seeded user is not in %s before the deletion: the scan proves nothing there (hits %v)", want, hits)
			}
		}

		id, code := e.deletionCode(s)
		if err := e.acct.Delete(ctx, s.id, s.sid, id, code); err != nil {
			t.Fatal(err)
		}

		for _, table := range []string{"children", "addresses", "refresh_tokens", "webauthn_credentials", "notification_preferences"} {
			if n := e.count(`SELECT count(*) FROM `+table+` WHERE user_id = $1`, s.id); n != 0 {
				t.Errorf("%s: %d rows of the deleted user", table, n)
			}
		}
		if n := e.count(`SELECT count(*) FROM user_consents WHERE user_id = $1`, s.id); n != consents {
			t.Errorf("consent rows %d, want the %d kept as evidence", n, consents)
		}
		if n := e.count(`SELECT count(*) FROM user_roles WHERE granted_by = $1 AND user_id = $2`, s.id, other); n != 1 {
			t.Errorf("the role the deleted user granted to someone else: %d rows, want it kept", n)
		}
		var u struct {
			Status                                    string
			Phone, Email, Name, Province, Stage, Hash *string
			DOB, DeletedAt                            *time.Time
			Version                                   int
		}
		if err := e.pool.QueryRow(ctx, `SELECT status, phone_e164, email::text, full_name, province_code, parenting_stage, password_hash, date_of_birth, deleted_at, version FROM users WHERE id = $1`, s.id).
			Scan(&u.Status, &u.Phone, &u.Email, &u.Name, &u.Province, &u.Stage, &u.Hash, &u.DOB, &u.DeletedAt, &u.Version); err != nil {
			t.Fatal(err)
		}
		if u.Status != "DELETED" || u.DeletedAt == nil || u.Phone != nil || u.Email != nil || u.Name != nil || u.Province != nil || u.Stage != nil || u.Hash != nil || u.DOB != nil || u.Version != 1 {
			t.Errorf("the row after the deletion: %+v", u)
		}

		var payload []byte
		var rowID, typ, protoName string
		if err := e.pool.QueryRow(ctx, `SELECT id::text, event_type, headers->>'proto', payload FROM outbox WHERE aggregate_id = $1 AND event_type = 'user.deleted'`, s.id).Scan(&rowID, &typ, &protoName, &payload); err != nil {
			t.Fatalf("no user.deleted in the outbox: %v", err)
		}
		var ev eventsv1.UserDeleted
		if err := proto.Unmarshal(payload, &ev); err != nil || ev.GetUserId() != s.id || ev.GetEventId() != rowID || !ev.GetOccurredAt().IsValid() || protoName != "events.user.v1.UserDeleted" {
			t.Errorf("event %+v (%v), row %s, header %s", &ev, err, rowID, protoName)
		}
		if !ev.GetOccurredAt().AsTime().Equal(*u.DeletedAt) {
			t.Errorf("occurred_at %v is not the account's deleted_at %v", ev.GetOccurredAt().AsTime(), *u.DeletedAt)
		}

		for needle, what := range map[string]string{s.id: "the id", s.phone: "the phone"} {
			left, err := testdb.Reidentifiable(ctx, e.pool, needle)
			if err != nil || len(left) != 0 {
				t.Errorf("%s of the deleted user is still in %v (%v)", what, left, err)
			}
		}
		all, _ := testdb.Leftovers(ctx, e.pool, s.id)
		for k := range testdb.Allowed {
			if table, col, _ := strings.Cut(k, "."); col != "*" && !contains(all, k) {
				t.Errorf("%s is allowed to hold the id but does not: a stale entry of testdb.Allowed (table %s)", k, table)
			}
		}

		// The account is closed for every way in.
		if _, err := e.svc.AddChild(ctx, s.id, model.Child{Nickname: "Bé", BirthMonth: "2026-03"}); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("a write after the deletion: %v", err)
		}
		if _, err := e.svc.Get(ctx, s.id); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("GetProfile after the deletion: %v", err)
		}
		if _, err := e.acct.Export(ctx, s.id, s.sid); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("export after the deletion: %v", err)
		}
		if _, _, _, _, err := e.sessions.Refresh(ctx, s.token); !errors.Is(err, model.ErrInvalidToken) {
			t.Errorf("refresh after the deletion: %v", err)
		}
		if _, err := e.acct.RequestDeletionOtp(ctx, s.id, s.sid); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("a second deletion request: %v", err)
		}
		// The client logs out with the refresh token it still holds: that is a success, and clears its cookies.
		if err := e.sessions.Revoke(ctx, s.token); err != nil {
			t.Errorf("logout after the deletion: %v", err)
		}
	})

	t.Run("the same phone registers again as a new account with none of the old data", func(t *testing.T) {
		s := e.signIn()
		e.withRows(s)
		id, code := e.deletionCode(s)
		if err := e.acct.Delete(ctx, s.id, s.sid, id, code); err != nil {
			t.Fatal(err)
		}
		e.endCooldown()
		phone := "0" + strings.TrimPrefix(s.phone, "+84")
		if _, err := e.otp.RequestOtp(ctx, modeFor(e.users, phone), phone, testPassword, nextIP(), "token"); err != nil {
			t.Fatal(err)
		}
		sent := e.sender.last()
		again, isNew, err := e.otp.VerifyOtp(ctx, modeFor(e.users, phone), sent.id, phone, sent.code, model.PolicyVersion, "Test Shopper", testPassword)
		if err != nil || !isNew || again == s.id {
			t.Fatalf("sign-in with the deleted account's phone = %q, new %v, %v; want a new account", again, isNew, err)
		}
		p := e.profile(again)
		if len(p.Children) != 0 || len(p.Addresses) != 0 || e.count(`SELECT count(*) FROM user_consents WHERE user_id = $1 AND purpose <> 'TERMS'`, again) != 0 {
			t.Errorf("the new account has the old data: %+v", p)
		}
		if e.status(s.id) != "DELETED" {
			t.Error("the old row came back")
		}
	})

	t.Run("a role must be revoked first, and the refusal leaves the code usable", func(t *testing.T) {
		s := e.signIn()
		grantor := e.user("ACTIVE")
		e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, 'SUPPORT', $2)`, s.id, grantor)
		before := len(e.sender.sent)
		if _, err := e.acct.RequestDeletionOtp(ctx, s.id, s.sid); !errors.Is(err, model.ErrRoleHeld) || len(e.sender.sent) != before {
			t.Fatalf("request with a role: %v, %d codes sent", err, len(e.sender.sent)-before)
		}
		e.exec(`DELETE FROM user_roles WHERE user_id = $1`, s.id)
		id, code := e.deletionCode(s)
		e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, 'SUPPORT', $2)`, s.id, grantor)
		if err := e.acct.Delete(ctx, s.id, s.sid, id, code); !errors.Is(err, model.ErrRoleHeld) {
			t.Fatalf("delete with a role: %v", err)
		}
		if e.status(s.id) != "ACTIVE" || e.count(`SELECT count(*) FROM user_roles WHERE user_id = $1`, s.id) != 1 {
			t.Fatal("a refused deletion changed the account or its role")
		}
		e.exec(`DELETE FROM user_roles WHERE user_id = $1`, s.id)
		if err := e.acct.Delete(ctx, s.id, s.sid, id, code); err != nil {
			t.Errorf("the code was used up by the refusal: %v", err)
		}
	})

	t.Run("the repository checks the role again under the lock", func(t *testing.T) {
		s := e.signIn()
		e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, 'ADMIN', $2)`, s.id, e.user("ACTIVE"))
		if err := e.account.Delete(ctx, s.id, s.sid); !errors.Is(err, model.ErrRoleHeld) || e.status(s.id) != "ACTIVE" {
			t.Errorf("Delete of a user with a role: %v, status %s", err, e.status(s.id))
		}
	})

	t.Run("a code is bound to its purpose", func(t *testing.T) {
		s := e.signIn()
		e.endCooldown()
		phone := "0" + strings.TrimPrefix(s.phone, "+84")
		if _, err := e.otp.RequestOtp(ctx, modeFor(e.users, phone), phone, testPassword, nextIP(), "token"); err != nil {
			t.Fatal(err)
		}
		signInCode := e.sender.last()
		if err := e.acct.Delete(ctx, s.id, s.sid, signInCode.id, signInCode.code); !errors.Is(err, model.ErrInvalidCode) {
			t.Errorf("a sign-in code deleted an account: %v", err)
		}
		if e.status(s.id) != "ACTIVE" {
			t.Fatal("the account was deleted with a sign-in code")
		}

		id, code := e.deletionCode(s)
		if h := e.raw.HGet(ctx, "otp:"+id, "purpose").Val(); h != "DELETE_ACCOUNT" {
			t.Errorf("stored purpose %q", h)
		}
		if _, _, err := e.otp.VerifyOtp(ctx, modeFor(e.users, phone), id, phone, code, model.PolicyVersion, "Test Shopper", testPassword); !errors.Is(err, model.ErrInvalidCode) {
			t.Errorf("a deletion code signed someone in: %v", err)
		}
	})

	t.Run("a wrong or missing code leaves the account alone", func(t *testing.T) {
		s := e.signIn()
		id, code := e.deletionCode(s)
		if err := e.acct.Delete(ctx, s.id, s.sid, id, wrongCode(code)); !errors.Is(err, model.ErrInvalidCode) {
			t.Errorf("wrong code: %v", err)
		}
		if err := e.acct.Delete(ctx, s.id, s.sid, strings.Repeat("a", 32), code); !errors.Is(err, model.ErrExpired) {
			t.Errorf("unknown request: %v", err)
		}
		if err := e.acct.Delete(ctx, s.id, s.sid, "x", code); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("malformed request id: %v", err)
		}
		if err := e.raw.Del(ctx, "otp:"+id).Err(); err != nil {
			t.Fatal(err)
		}
		if err := e.acct.Delete(ctx, s.id, s.sid, id, code); !errors.Is(err, model.ErrExpired) {
			t.Errorf("expired code: %v", err)
		}
		if e.status(s.id) != "ACTIVE" {
			t.Error("the account was deleted")
		}
	})

	t.Run("a session that is gone, or a token without one, can do none of it", func(t *testing.T) {
		s, other := e.signIn(), e.signIn()
		id, code := e.deletionCode(s)
		if err := e.sessions.Revoke(ctx, s.token); err != nil {
			t.Fatal(err)
		}
		for name, sid := range map[string]string{"revoked": s.sid, "no sid": "", "not a uuid": "x", "another user's": other.sid, "unknown": uuid.NewString()} {
			if _, err := e.acct.RequestDeletionOtp(ctx, s.id, sid); !errors.Is(err, model.ErrUnauthenticated) {
				t.Errorf("%s: request %v", name, err)
			}
			if err := e.acct.Delete(ctx, s.id, sid, id, code); !errors.Is(err, model.ErrUnauthenticated) {
				t.Errorf("%s: delete %v", name, err)
			}
			if _, err := e.acct.Export(ctx, s.id, sid); !errors.Is(err, model.ErrUnauthenticated) {
				t.Errorf("%s: export %v", name, err)
			}
		}
		if e.status(s.id) != "ACTIVE" {
			t.Error("the account was deleted from a revoked session")
		}
	})

	t.Run("deletion codes and sign-in codes have their own limits", func(t *testing.T) {
		s := e.signIn() // one sign-in code sent
		phone := "0" + strings.TrimPrefix(s.phone, "+84")
		signInRequest := func() error {
			_, err := e.otp.RequestOtp(ctx, modeFor(e.users, phone), phone, testPassword, nextIP(), "token")
			return err
		}
		e.endCooldown()
		if _, err := e.acct.RequestDeletionOtp(ctx, s.id, s.sid); err != nil {
			t.Fatal(err)
		}
		if err := signInRequest(); err != nil { // the deletion code's cooldown is not sign-in's
			t.Fatalf("a sign-in code right after a deletion code: %v", err)
		}
		e.endCooldown()
		if _, err := e.acct.RequestDeletionOtp(ctx, s.id, s.sid); err != nil {
			t.Fatal(err)
		}
		e.endCooldown()
		if _, err := e.acct.RequestDeletionOtp(ctx, s.id, s.sid); !rateLimited(err) {
			t.Fatalf("the 3rd deletion code in the hour: %v, want rate limited", err)
		}
		e.endCooldown()
		if err := signInRequest(); err != nil {
			t.Fatalf("sign-in after the deletion cap was spent: %v", err)
		}
	})

	t.Run("a spent sign-in cap does not stop a deletion code", func(t *testing.T) {
		s := e.signIn() // 1 of 5
		phone := "0" + strings.TrimPrefix(s.phone, "+84")
		for range 4 {
			e.endCooldown()
			if _, err := e.otp.RequestOtp(ctx, modeFor(e.users, phone), phone, testPassword, nextIP(), "token"); err != nil {
				t.Fatal(err)
			}
		}
		e.endCooldown()
		if _, err := e.otp.RequestOtp(ctx, modeFor(e.users, phone), phone, testPassword, nextIP(), "token"); !rateLimited(err) {
			t.Fatalf("the 6th sign-in code: %v, want rate limited", err)
		}
		if _, err := e.acct.RequestDeletionOtp(ctx, s.id, s.sid); err != nil {
			t.Fatalf("a deletion code after sign-in's cap was spent: %v", err)
		}
	})

	t.Run("the export holds all of the caller's data and none of anyone else's", func(t *testing.T) {
		a, b := e.signIn(), e.signIn()
		e.withRows(a)
		e.withRows(b)
		x, err := e.acct.Export(ctx, a.id, a.sid)
		if err != nil {
			t.Fatal(err)
		}
		if x.Phone != a.phone || x.CreatedAt.IsZero() || x.ExportedAt.IsZero() || len(x.Children) != 1 || len(x.Addresses) != 1 || len(x.Prefs) != 3 || len(x.Roles) != 0 {
			t.Errorf("export %+v", x)
		}
		var purposes []string
		for _, c := range x.Consents {
			purposes = append(purposes, fmt.Sprintf("%s/%v/%s/%s", c.Purpose, c.Granted, c.PolicyVersion, c.Source))
		}
		want := []string{"TERMS/true/" + model.PolicyVersion + "/WEB", "CHILD_DATA/true/" + model.PolicyVersion + "/WEB"} // withRows signed in (TERMS) and then granted CHILD_DATA; the user() seed adds none for a signed-in user
		if len(purposes) != 2 || purposes[0] != want[0] || purposes[1] != want[1] {
			t.Errorf("consent history %v, want %v", purposes, want)
		}
		e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, 'SUPPORT', $2)`, a.id, b.id)
		if x, _ = e.acct.Export(ctx, a.id, a.sid); len(x.Roles) != 1 || x.Roles[0].Role != "SUPPORT" {
			t.Errorf("roles %+v", x.Roles)
		}
		dump := fmt.Sprintf("%+v", x)
		for _, leak := range []string{b.id, b.phone} {
			if strings.Contains(dump, leak) {
				t.Errorf("the export of A holds %s of B", leak)
			}
		}
	})

	t.Run("deleting while the account is being written leaves nothing behind", func(t *testing.T) {
		for round := range 30 {
			id := e.user("ACTIVE")
			sid := uuid.NewString()
			if err := e.refresh.Create(ctx, id, sid, uuid.NewString(), []byte(uuid.NewString()), time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			start, bad := make(chan struct{}), make(chan error, 64)
			var wg sync.WaitGroup
			wg.Add(2)
			var delErr error
			go func() {
				defer wg.Done()
				<-start
				delErr = e.account.Delete(ctx, id, sid)
			}()
			go func() {
				defer wg.Done()
				<-start
				for i := range 12 {
					_, err := e.svc.AddChild(ctx, id, model.Child{Nickname: "Bé", BirthMonth: "2026-03"})
					_, err2 := e.svc.SetConsent(ctx, id, model.ConsentMarketing, i%2 == 0, model.PolicyVersion)
					for _, err := range []error{err, err2} {
						if err != nil && !errors.Is(err, model.ErrUnauthenticated) && !errors.Is(err, model.ErrLimitReached) {
							bad <- err
						}
					}
				}
			}()
			close(start)
			wg.Wait()
			close(bad)
			for err := range bad {
				t.Fatalf("round %d: %v", round, err)
			}
			if delErr != nil {
				t.Fatalf("round %d: delete: %v", round, delErr)
			}
			if n := e.count(`SELECT count(*) FROM children WHERE user_id = $1`, id); n != 0 {
				t.Fatalf("round %d: %d children left after the deletion", round, n)
			}
			if n := e.count(`SELECT count(*) FROM user_consents c JOIN users u ON u.id = c.user_id WHERE u.id = $1 AND c.created_at > u.deleted_at`, id); n != 0 {
				t.Fatalf("round %d: %d consent rows written after the deletion", round, n)
			}
		}
	})

	t.Run("no session is born for an account that is being deleted", func(t *testing.T) {
		phone := e164(nextPhone())
		u, _, err := e.users.FindOrCreate(ctx, uuid.NewString(), phone, model.PolicyVersion, &model.NewAccount{})
		if err != nil {
			t.Fatal(err)
		}
		commit := e.hold(u.ID)
		done := make(chan error, 1)
		go func() {
			done <- e.refresh.Create(ctx, u.ID, uuid.NewString(), uuid.NewString(), []byte(uuid.NewString()), time.Now().Add(time.Hour))
		}()
		select {
		case err := <-done:
			t.Fatalf("a session was started while the deletion held the account: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		commit()
		if err := <-done; !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("Create after the deletion committed: %v", err)
		}
		if n := e.count(`SELECT count(*) FROM refresh_tokens WHERE user_id = $1`, u.ID); n != 0 {
			t.Errorf("%d refresh tokens for a deleted account", n)
		}
	})

	t.Run("a refresh that races the deletion neither deadlocks nor survives it", func(t *testing.T) {
		s := e.signIn()
		commit := e.hold(s.id)
		done := make(chan error, 1)
		go func() { _, _, _, _, err := e.sessions.Refresh(ctx, s.token); done <- err }()
		select {
		case err := <-done:
			t.Fatalf("a refresh went through while the deletion held the account: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		commit()
		if err := <-done; !errors.Is(err, model.ErrInvalidToken) {
			t.Errorf("refresh after the deletion committed: %v", err)
		}
		if n := e.count(`SELECT count(*) FROM refresh_tokens WHERE user_id = $1`, s.id); n != 0 {
			t.Errorf("%d refresh tokens for a deleted account", n)
		}
	})

	t.Run("refreshing while the account is deleted never deadlocks", func(t *testing.T) {
		for round := range 40 {
			id := e.user("ACTIVE")
			token, sid, _, err := e.sessions.Start(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			start := make(chan struct{})
			var wg sync.WaitGroup
			wg.Add(2)
			var delErr, refErr error
			go func() { defer wg.Done(); <-start; delErr = e.account.Delete(ctx, id, sid) }()
			go func() { defer wg.Done(); <-start; _, _, _, _, refErr = e.sessions.Refresh(ctx, token) }()
			close(start)
			wg.Wait()
			if delErr != nil || refErr != nil && !errors.Is(refErr, model.ErrInvalidToken) {
				t.Fatalf("round %d: delete %v, refresh %v", round, delErr, refErr)
			}
			if n := e.count(`SELECT count(*) FROM refresh_tokens WHERE user_id = $1`, id); n != 0 {
				t.Fatalf("round %d: %d refresh tokens for a deleted account", round, n)
			}
		}
	})

	t.Run("a sign-in that races the deletion of its account leaves no session of the deleted account", func(t *testing.T) {
		for round := range 20 {
			s := e.signIn()
			phone := "0" + strings.TrimPrefix(s.phone, "+84")
			e.endCooldown()
			if _, err := e.otp.RequestOtp(ctx, modeFor(e.users, phone), phone, testPassword, nextIP(), "token"); err != nil {
				t.Fatal(err)
			}
			sent := e.sender.last()
			start := make(chan struct{})
			var wg sync.WaitGroup
			wg.Add(2)
			var signed shopper
			var signErr, delErr error
			go func() {
				defer wg.Done()
				<-start
				delErr = e.account.Delete(ctx, s.id, s.sid)
			}()
			go func() {
				defer wg.Done()
				<-start
				id, _, err := e.otp.VerifyOtp(ctx, modeFor(e.users, phone), sent.id, phone, sent.code, model.PolicyVersion, "Test Shopper", testPassword)
				if err == nil {
					_, _, _, err = e.sessions.Start(ctx, id)
				}
				signed.id, signErr = id, err
			}()
			close(start)
			wg.Wait()
			if delErr != nil {
				t.Fatalf("round %d: delete: %v", round, delErr)
			}
			if signErr == nil && signed.id != s.id && e.status(signed.id) != "ACTIVE" {
				t.Fatalf("round %d: signed in to an account that is not active", round)
			}
			if n := e.count(`SELECT count(*) FROM refresh_tokens WHERE user_id = $1`, s.id); n != 0 {
				t.Fatalf("round %d: %d refresh tokens for a deleted account (sign-in: %v)", round, n, signErr)
			}
		}
	})

	t.Run("the scan finds a leftover wherever it hides", func(t *testing.T) {
		gone := e.bare("DELETED")
		other := e.bare("ACTIVE")
		e.exec(`INSERT INTO children (id, user_id, nickname, birth_month) VALUES ($1, $2, 'x', '2026-03-01')`, uuid.NewString(), gone)
		e.exec(`INSERT INTO webauthn_credentials (id, user_id, credential_id, public_key, backup_eligible, backup_state, label) VALUES ($1, $2, '\x03', convert_to($3, 'UTF8'), false, false, $3)`, uuid.NewString(), other, gone)
		e.exec(`INSERT INTO outbox (id, aggregate_type, aggregate_id, event_type, payload, headers) VALUES ($1, 'user', $2, 'x', '\x00', jsonb_build_object('note', $3::text))`, uuid.NewString(), other, gone)
		left, err := testdb.Reidentifiable(ctx, e.pool, gone)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"children.user_id", "webauthn_credentials.label", "webauthn_credentials.public_key", "outbox.headers"} {
			if !contains(left, want) {
				t.Errorf("a leftover planted in %s went undetected (found %v)", want, left)
			}
		}
	})
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
