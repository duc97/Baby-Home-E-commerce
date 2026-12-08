package service_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/testdb"
)

// cleanupLockKey is repository's constant: a test holds it to play "another instance".
const cleanupLockKey = int64(0x7265_6672_6573_6801)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type sessEnv struct {
	t     *testing.T
	pool  *pgxpool.Pool
	svc   *service.Sessions
	clock *clock
	logs  *syncBuf
}

// newSessEnv's clock starts at the real time: a family's UUIDv7 carries the real one, and the
// one-week cap is measured from it.
func newSessEnv(t *testing.T, dbURL config.SecretFile) *sessEnv {
	t.Helper()
	pool, err := postgres.Open(context.Background(), dbURL, postgres.Options{MaxConns: 16})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	e := &sessEnv{t: t, pool: pool, clock: &clock{t: time.Now()}, logs: &syncBuf{}}
	e.svc = service.NewSessions(repository.NewRefresh(pool), e.clock.now, slog.New(slog.NewJSONHandler(e.logs, nil)))
	return e
}

// user creates an ACTIVE account and returns its id. It also puts the clock back to the real
// time: each test moves it as it likes, and the one-week cap is measured from real UUIDv7 times.
func (e *sessEnv) user() string {
	e.t.Helper()
	e.clock.mu.Lock()
	e.clock.t = time.Now()
	e.clock.mu.Unlock()
	id, _ := uuid.NewV7()
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO users (id, phone_e164) VALUES ($1, $2)`, id.String(), e164(nextPhone())); err != nil {
		e.t.Fatal(err)
	}
	return id.String()
}

// live counts the user's tokens that could still be refreshed (not used, not revoked).
func (e *sessEnv) live(user string) int {
	e.t.Helper()
	var n int
	err := e.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM refresh_tokens WHERE user_id = $1 AND used_at IS NULL AND revoked_at IS NULL`, user).Scan(&n)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *sessEnv) start(user string) (string, time.Time) {
	e.t.Helper()
	tok, _, exp, err := e.svc.Start(context.Background(), user)
	if err != nil {
		e.t.Fatal(err)
	}
	return tok, exp
}

func (e *sessEnv) refresh(tok string) (string, time.Time, error) {
	_, _, next, exp, err := e.svc.Refresh(context.Background(), tok)
	return next, exp, err
}

func (e *sessEnv) mustRefresh(tok string) string {
	e.t.Helper()
	next, _, err := e.refresh(tok)
	if err != nil {
		e.t.Fatalf("refresh: %v", err)
	}
	return next
}

func (e *sessEnv) wantInvalid(tok string, what string) {
	e.t.Helper()
	if _, _, err := e.refresh(tok); !errors.Is(err, model.ErrInvalidToken) {
		e.t.Errorf("%s: refresh = %v, want ErrInvalidToken", what, err)
	}
}

func TestSessions(t *testing.T) {
	e := newSessEnv(t, testdb.Start(t, initScript))
	ctx := context.Background()

	t.Run("the token is 43 base64url characters and only its hash is stored", func(t *testing.T) {
		u := e.user()
		tok, _ := e.start(u)
		if len(tok) != 43 || strings.ContainsAny(tok, "+/=") {
			t.Fatalf("token %q", tok)
		}
		h := sha256.Sum256([]byte(tok))
		var n int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM refresh_tokens WHERE user_id = $1 AND token_hash = $2`, u, h[:]).Scan(&n); err != nil || n != 1 {
			t.Errorf("the stored hash does not match sha256(token): %d, %v", n, err)
		}
	})

	t.Run("every token of a session reports the same family: the sid of its access tokens", func(t *testing.T) {
		tok, fam, _, err := e.svc.Start(ctx, e.user())
		if err != nil || fam == "" {
			t.Fatalf("Start: %q, %v", fam, err)
		}
		for range 2 {
			_, got, next, _, err := e.svc.Refresh(ctx, tok)
			if err != nil || got != fam {
				t.Fatalf("Refresh family = %q, %v, want %q", got, err, fam)
			}
			tok = next
		}
	})

	t.Run("theft: a replay one second later revokes the family; an access token already issued still verifies", func(t *testing.T) {
		issuer, err := authn.NewIssuer(strings.Repeat("0c", 32))
		if err != nil {
			t.Fatal(err)
		}
		jwks := httptest.NewServer(issuer.JWKSHandler())
		t.Cleanup(jwks.Close)
		verifier := authn.NewVerifier(ctx, authn.VerifierConfig{URL: jwks.URL})
		access, _ := issuer.Issue("owner", "fam")

		u := e.user()
		t0, _ := e.start(u)
		t1 := e.mustRefresh(t0) // the owner
		e.clock.add(time.Second)
		e.wantInvalid(t0, "the thief replays T0")
		if n := e.live(u); n != 0 {
			t.Errorf("%d tokens still live after the reuse", n)
		}
		e.wantInvalid(t1, "the owner's T1 after the family was revoked")

		for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if _, _, r := verifier.Verify(ctx, access); r == authn.Valid {
				break
			} else if time.Now().After(deadline) {
				t.Fatalf("the access token no longer verifies: %v", r)
			}
		}

		var found bool
		for _, line := range strings.Split(strings.TrimSpace(e.logs.String()), "\n") {
			if !strings.Contains(line, "reused") {
				continue
			}
			var rec struct {
				Level     string
				FamilyID  string `json:"family_id"`
				TokenID   string `json:"token_id"`
				SinceUsed int64  `json:"since_used"`
			}
			if err := json.Unmarshal([]byte(line), &rec); err != nil || rec.Level != "WARN" || rec.FamilyID == "" || rec.TokenID == "" {
				t.Errorf("reuse log: %s (%v)", line, err)
			}
			if rec.SinceUsed >= int64(time.Second) && rec.SinceUsed < int64(2*time.Second) {
				found = true // the replay of T0, one second after it was used
			}
			for _, leak := range []string{u, t0, t1} {
				if strings.Contains(line, leak) {
					t.Errorf("the reuse log carries %q", leak)
				}
			}
		}
		if !found {
			t.Error("no reuse WARN with since_used of about 1 s")
		}
	})

	// The reuse-revoke must not miss a child a concurrent refresh inserts. Without the family
	// lock a replay of T0 revokes {T0,T1} while T1's refresh inserts T2, which then survives.
	t.Run("race: replay of T0 against refresh of T1 leaves nothing usable", func(t *testing.T) {
		rounds := 300
		if testing.Short() {
			rounds = 30
		}
		survived := 0
		for range rounds {
			u := e.user()
			t0, _ := e.start(u)
			t1 := e.mustRefresh(t0)
			gate := make(chan struct{})
			var wg sync.WaitGroup
			for _, tok := range []string{t0, t1} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-gate
					_, _, _ = e.refresh(tok)
				}()
			}
			close(gate)
			wg.Wait()
			if e.live(u) != 0 {
				survived++
			}
		}
		if survived != 0 {
			t.Errorf("a usable token survived in %d of %d rounds", survived, rounds)
		}
	})

	t.Run("parallel refresh of one token: one success, then the family is revoked", func(t *testing.T) {
		for range 20 {
			u := e.user()
			t0, _ := e.start(u)
			gate := make(chan struct{})
			var wg sync.WaitGroup
			var mu sync.Mutex
			ok := 0
			for range 8 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-gate
					if _, _, err := e.refresh(t0); err == nil {
						mu.Lock()
						ok++
						mu.Unlock()
					} else if !errors.Is(err, model.ErrInvalidToken) {
						t.Error(err)
					}
				}()
			}
			close(gate)
			wg.Wait()
			if ok != 1 {
				t.Fatalf("%d refreshes succeeded, want exactly 1", ok)
			}
			if n := e.live(u); n != 0 {
				t.Fatalf("%d tokens live after the losers reused T0", n)
			}
		}
	})

	t.Run("an expired token is invalid and changes nothing", func(t *testing.T) {
		u := e.user()
		t0, _ := e.start(u)
		e.clock.add(31 * 24 * time.Hour)
		e.wantInvalid(t0, "after 31 days")
		if n := e.live(u); n != 1 {
			t.Errorf("live = %d: an expired token must not revoke anything", n)
		}
	})

	// DELETED takes the same branch (status != ACTIVE); its row needs scrubbed columns, so only LOCKED is set up.
	for _, status := range []string{"LOCKED"} {
		t.Run("a "+status+" account is invalid and its family revoked", func(t *testing.T) {
			u := e.user()
			t0, _ := e.start(u)
			if _, err := e.pool.Exec(ctx, `UPDATE users SET status = $2 WHERE id = $1`, u, status); err != nil {
				t.Fatal(err)
			}
			e.wantInvalid(t0, status)
			var revoked int
			if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM refresh_tokens WHERE user_id = $1 AND revoked_at IS NOT NULL`, u).Scan(&revoked); err != nil || revoked != 1 {
				t.Errorf("revoked = %d, %v: the family must be revoked, and committed", revoked, err)
			}
		})
	}

	t.Run("one-week cap: the token near the cap ends at the cap, and nothing refreshes after it", func(t *testing.T) {
		u := e.user()
		tok, exp0 := e.start(u)
		login := exp0.Add(-model.RefreshTTL)
		set := func(d time.Duration) { e.clock.add(login.Add(d).Sub(e.clock.now())) }
		var exp time.Time
		for _, day := range []time.Duration{2, 4, 6} { // each inside the week of the sign-in
			set(day * 24 * time.Hour)
			var err error
			if tok, exp, err = e.refresh(tok); err != nil {
				t.Fatalf("day %d: %v", day, err)
			}
		}
		if want := login.Add(model.RefreshFamilyCap); exp.Sub(want).Abs() > time.Second {
			t.Errorf("the token near the cap expires %v, want the cap %v", exp, want)
		}
		set(6*24*time.Hour + 12*time.Hour)
		tok, _, err := e.refresh(tok) // still inside the cap
		if err != nil {
			t.Fatal(err)
		}
		set(8 * 24 * time.Hour)
		e.wantInvalid(tok, "after the cap")
	})

	t.Run("logout revokes the family, is idempotent, and refresh after it is invalid", func(t *testing.T) {
		u := e.user()
		t0, _ := e.start(u)
		t1 := e.mustRefresh(t0)
		if err := e.svc.Revoke(ctx, t1); err != nil {
			t.Fatal(err)
		}
		if n := e.live(u); n != 0 {
			t.Errorf("%d live after logout", n)
		}
		e.wantInvalid(t1, "after logout")
		if err := e.svc.Revoke(ctx, t1); err != nil {
			t.Errorf("logout twice: %v", err)
		}
		for _, tok := range []string{strings.Repeat("A", 43), "", "short", strings.Repeat("!", 43)} {
			if err := e.svc.Revoke(ctx, tok); err != nil {
				t.Errorf("logout with %q: %v, want success", tok, err)
			}
		}
	})

	t.Run("logout of one session leaves the user's other session alone", func(t *testing.T) {
		u := e.user()
		a, _ := e.start(u)
		b, _ := e.start(u)
		if err := e.svc.Revoke(ctx, a); err != nil {
			t.Fatal(err)
		}
		e.mustRefresh(b)
	})

	t.Run("unknown token is invalid", func(*testing.T) {
		e.wantInvalid(strings.Repeat("A", 43), "unknown")
	})

	t.Run("a locked account can still log out", func(t *testing.T) {
		u := e.user()
		a, _ := e.start(u)
		if _, err := e.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE id = $1`, u); err != nil {
			t.Fatal(err)
		}
		if err := e.svc.Revoke(ctx, a); err != nil || e.live(u) != 0 {
			t.Errorf("revoke: %v, live %d", err, e.live(u))
		}
	})
}

// A token that cannot be one never reaches the database.
func TestMalformedTokensDoNotTouchTheStore(t *testing.T) {
	s := service.NewSessions(noStore{t}, time.Now, slog.New(slog.DiscardHandler))
	for _, tok := range []string{"", strings.Repeat("A", 42), strings.Repeat("A", 44), strings.Repeat("+", 43), strings.Repeat("A", 42) + "=", strings.Repeat("A", 42) + "é"} {
		if _, _, _, _, err := s.Refresh(context.Background(), tok); !errors.Is(err, model.ErrInvalidToken) {
			t.Errorf("%q: %v, want ErrInvalidToken", tok, err)
		}
	}
}

type noStore struct{ t *testing.T }

func (n noStore) Create(context.Context, string, string, string, []byte, time.Time) error {
	n.t.Error("store used")
	return nil
}

func (n noStore) Rotate(context.Context, []byte, time.Time, string, []byte) (string, string, time.Time, error) {
	n.t.Error("store used")
	return "", "", time.Time{}, nil
}

func (n noStore) Revoke(context.Context, []byte, time.Time) error {
	n.t.Error("store used")
	return nil
}

func (n noStore) DeleteExpired(context.Context, int) (int, bool, error) {
	n.t.Error("store used")
	return 0, false, nil
}

func TestRefreshCleanup(t *testing.T) {
	e := newSessEnv(t, testdb.Start(t, initScript))
	ctx := context.Background()
	u := e.user()
	family := uuid.NewString()
	insert := func(expires time.Duration, parent string) string {
		id := uuid.NewString()
		h := sha256.Sum256([]byte(id))
		var p *string
		if parent != "" {
			p = &parent
		}
		_, err := e.pool.Exec(ctx, `INSERT INTO refresh_tokens (id, family_id, user_id, token_hash, parent_id, expires_at)
			VALUES ($1, $2, $3, $4, $5, now() + $6::interval)`, id, family, u, h[:], p, expires.String())
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	has := func(id string) bool {
		var n int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM refresh_tokens WHERE id = $1`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}

	parent := insert(-48*time.Hour, "")   // an expired parent ...
	child := insert(24*time.Hour, parent) // ... with a live child: the child stays
	recent := insert(-12*time.Hour, "")   // expired less than a day ago: kept
	var old []string
	for range 25 {
		old = append(old, insert(-72*time.Hour, ""))
	}

	// another instance is cleaning: nothing happens, and it is not an error
	conn, err := e.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, cleanupLockKey); err != nil {
		t.Fatal(err)
	}
	if n, err := e.svc.Cleanup(ctx, 10); err != nil || n != 0 || !has(old[0]) {
		t.Errorf("while locked: deleted %d, %v, kept %v", n, err, has(old[0]))
	}
	_ = tx.Rollback(ctx)
	conn.Release()

	n, err := e.svc.Cleanup(ctx, 10) // 26 rows in batches of 10: 10, 10, 6
	if err != nil || n != 26 {
		t.Errorf("deleted %d, %v, want 26", n, err)
	}
	if has(parent) || has(old[0]) || has(old[24]) {
		t.Error("an expired row survived")
	}
	if !has(child) || !has(recent) {
		t.Error("a live child or a row expired less than a day ago was deleted")
	}
	if n, err := e.svc.Cleanup(ctx, 10); err != nil || n != 0 {
		t.Errorf("second run deleted %d, %v", n, err)
	}
}
