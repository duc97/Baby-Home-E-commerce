package service_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/sender"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/testdb"
)

const initScript = "../../../../../infra/postgres/init/02-service-databases.sh"

// The database is shared by every subtest, so each one takes its own phones, IPs and budget hour.
var seq atomic.Int64

func nextPhone() string        { return fmt.Sprintf("090%07d", seq.Add(1)) } // 090 is a MobiFone prefix
func e164(phone string) string { return "+84" + phone[1:] }
func nextIP() string           { n := seq.Add(1); return fmt.Sprintf("10.%d.%d.%d", n>>16&255, n>>8&255, n&255) }

type sent struct{ phone, code, id string }

type fakeSender struct {
	mu   sync.Mutex
	sent []sent
	err  error
}

func (f *fakeSender) Send(_ context.Context, phone, code, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, sent{phone, code, id})
	return nil
}

func (f *fakeSender) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

func (f *fakeSender) last() sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sent[len(f.sent)-1]
}

type fakeCaptcha struct {
	calls atomic.Int32
	err   error
}

func (f *fakeCaptcha) Verify(context.Context, string, string) error {
	f.calls.Add(1)
	return f.err
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); defer c.mu.Unlock(); c.t = c.t.Add(d) }

type env struct {
	svc     *service.OTP
	sender  *fakeSender
	captcha *fakeCaptcha
	clock   *clock
	raw     *redis.Client
	pool    *pgxpool.Pool
}

type options struct {
	budget int
	send   service.Sender
	cache  *config.SecretFile    // overrides the cache the test runs on
	tun    func() model.Tunables // the limits the store and the service read; nil: the defaults
}

func newEnv(t *testing.T, dbURL, cacheURL config.SecretFile, opts options) *env {
	t.Helper()
	if opts.budget == 0 {
		opts.budget = 1000
	}
	cacheFile := cacheURL
	if opts.cache != nil {
		cacheFile = *opts.cache
	}
	ctx := context.Background()
	pool, err := postgres.Open(ctx, dbURL, postgres.Options{MaxConns: 8})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	c, err := cache.Open(cacheFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	s, err := cacheURL.Read()
	if err != nil {
		t.Fatal(err)
	}
	ropts, err := redis.ParseURL(s.Reveal())
	if err != nil {
		t.Fatal(err)
	}
	raw := redis.NewClient(ropts)
	t.Cleanup(func() { _ = raw.Close() })

	e := &env{sender: &fakeSender{}, captcha: &fakeCaptcha{}, raw: raw, pool: pool,
		clock: &clock{t: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(seq.Add(1)) * 24 * time.Hour)}}
	var snd service.Sender = e.sender
	if opts.send != nil {
		snd = opts.send
	}
	if opts.tun == nil {
		opts.tun = model.DefaultTunables
	}
	e.svc, err = service.NewOTP(repository.NewOTPStore(c), repository.NewUsers(pool), e.captcha, snd,
		service.Config{Key: []byte(strings.Repeat("k", 32)), BudgetPerHour: opts.budget, Clock: e.clock.now, Tunables: opts.tun},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// request asks for a code for phone from a fresh IP and returns what the sender got.
func (e *env) request(phone string) (sent, error) {
	_, err := e.svc.RequestOtp(context.Background(), modeFor(repository.NewUsers(e.pool), phone), phone, testPassword, nextIP(), "token")
	if err != nil {
		return sent{}, err
	}
	return e.sender.last(), nil
}

func (e *env) verify(s sent, phone, code string) (string, bool, error) {
	return e.svc.VerifyOtp(context.Background(), modeFor(repository.NewUsers(e.pool), phone), s.id, phone, code, model.PolicyVersion, "Test Shopper", testPassword)
}

// endCooldown stands in for 60 seconds passing: the cache keeps its own time.
func (e *env) endCooldown(t *testing.T, phone string) {
	t.Helper()
	keys, err := e.raw.Keys(context.Background(), "otp:cooldown:*").Result()
	if err != nil {
		t.Fatal(err)
	}
	_ = phone // cooldown keys are keyed by hash; deleting all of them is safe, every subtest uses its own phones
	if len(keys) > 0 {
		if err := e.raw.Del(context.Background(), keys...).Err(); err != nil {
			t.Fatal(err)
		}
	}
}

func wrongCode(code string) string {
	if code == "000000" {
		return "000001"
	}
	return "000000"
}

func rateLimited(err error) bool {
	var r model.RateLimited
	return errors.As(err, &r)
}

func TestOTP(t *testing.T) {
	dbURL := testdb.Start(t, initScript)
	cachetest.Run(t, func(t *testing.T, cacheURL config.SecretFile) {
		run := func(name string, f func(t *testing.T, mk func(options) *env)) {
			t.Run(name, func(t *testing.T) {
				f(t, func(o options) *env { return newEnv(t, dbURL, cacheURL, o) })
			})
		}

		run("sign-up: name and password are checked before the code is consumed and are stored", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			ctx := context.Background()
			phone := nextPhone()
			if _, err := e.svc.RequestOtp(ctx, model.ModeSignUp, phone, "", nextIP(), "token"); err != nil {
				t.Fatal(err)
			}
			s := e.sender.last()
			for name, tc := range map[string]struct {
				name, password string
				want           error
			}{
				"short password": {"Mai", "123456789", model.ErrWeakPassword},
				"no password":    {"Mai", "", model.ErrWeakPassword},
				"no name":        {"  ", testPassword, model.ErrInvalidArgument},
				"long name":      {strings.Repeat("a", 101), testPassword, model.ErrInvalidArgument},
			} {
				if _, _, err := e.svc.VerifyOtp(ctx, model.ModeSignUp, s.id, phone, s.code, model.PolicyVersion, tc.name, tc.password); !errors.Is(err, tc.want) {
					t.Errorf("%s: %v, want %v", name, err, tc.want)
				}
			}
			// The same code still works: none of the refusals used it up.
			id, isNew, err := e.svc.VerifyOtp(ctx, model.ModeSignUp, s.id, phone, s.code, model.PolicyVersion, "  Mai Lan ", testPassword)
			if err != nil || !isNew {
				t.Fatalf("sign-up = %q new %v, %v", id, isNew, err)
			}
			var name, hash string
			if err := e.pool.QueryRow(ctx, `SELECT full_name, password_hash FROM users WHERE id = $1`, id).Scan(&name, &hash); err != nil {
				t.Fatal(err)
			}
			if name != "Mai Lan" || !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, testPassword) {
				t.Errorf("stored name %q hash %q", name, hash)
			}
		})

		run("login: the password comes first, one answer for unknown phone, wrong and missing password", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			ctx := context.Background()
			if _, err := e.svc.RequestOtp(ctx, model.ModeLogin, nextPhone(), testPassword, nextIP(), "token"); !errors.Is(err, model.ErrInvalidCredentials) {
				t.Fatalf("unknown phone: %v, want ErrInvalidCredentials", err)
			}
			if got := e.sender.count(); got != 0 {
				t.Fatalf("%d codes sent to an unknown phone", got)
			}
			phone := nextPhone()
			if _, err := e.request(phone); err != nil { // signs up
				t.Fatal(err)
			}
			s := e.sender.last()
			if _, _, err := e.verify(s, phone, s.code); err != nil {
				t.Fatal(err)
			}
			e.endCooldown(t, phone)
			before := e.sender.count()
			for name, pw := range map[string]string{"wrong": "not the password!", "empty": ""} {
				if _, err := e.svc.RequestOtp(ctx, model.ModeLogin, phone, pw, nextIP(), "token"); err == nil || (name == "wrong" && !errors.Is(err, model.ErrInvalidCredentials)) {
					t.Errorf("%s password: %v", name, err)
				}
			}
			if e.sender.count() != before {
				t.Error("a code was sent after a wrong password")
			}
			// An account that never had a password (made by an older version) cannot log in until it resets.
			old := nextPhone()
			e.exec(`INSERT INTO users (id, phone_e164) VALUES ($1, $2)`, "0192f5a0-0000-7000-8000-"+fmt.Sprintf("%012d", seq.Add(1)), e164(old))
			if _, err := e.svc.RequestOtp(ctx, model.ModeLogin, old, testPassword, nextIP(), "token"); !errors.Is(err, model.ErrInvalidCredentials) {
				t.Errorf("account without a password: %v, want ErrInvalidCredentials", err)
			}
			if _, err := e.svc.RequestOtp(ctx, model.ModeLogin, phone, testPassword, nextIP(), "token"); err != nil {
				t.Errorf("right password: %v", err)
			}
		})

		run("login: password attempts per phone are limited, right or wrong", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			ctx := context.Background()
			phone := nextPhone()
			for i := 0; i < model.IPRequestsPerHr; i++ {
				if _, err := e.svc.RequestOtp(ctx, model.ModeLogin, phone, "wrong password!", nextIP(), "token"); !errors.Is(err, model.ErrInvalidCredentials) {
					t.Fatalf("attempt %d: %v", i+1, err)
				}
			}
			if _, err := e.svc.RequestOtp(ctx, model.ModeLogin, phone, "wrong password!", nextIP(), "token"); !rateLimited(err) {
				t.Errorf("the next attempt: %v, want rate limited", err)
			}
		})

		run("modes: sign-up of a registered phone is refused, a login code never creates an account", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			ctx := context.Background()
			phone := nextPhone()
			if _, err := e.request(phone); err != nil {
				t.Fatal(err)
			}
			s := e.sender.last()
			if _, isNew, err := e.verify(s, phone, s.code); err != nil || !isNew {
				t.Fatalf("sign-up verify = new %v, %v", isNew, err)
			}
			e.endCooldown(t, phone)
			if _, err := e.svc.RequestOtp(ctx, model.ModeSignUp, phone, "", nextIP(), "token"); !errors.Is(err, model.ErrAccountExists) {
				t.Fatalf("sign-up of a registered phone: %v, want ErrAccountExists", err)
			}
			// A sign-up code presented as a login for a phone nobody registered: the account is not made.
			other := nextPhone()
			if _, err := e.svc.RequestOtp(ctx, model.ModeSignUp, other, "", nextIP(), "token"); err != nil {
				t.Fatal(err)
			}
			s = e.sender.last()
			if _, _, err := e.svc.VerifyOtp(ctx, model.ModeLogin, s.id, other, s.code, model.PolicyVersion, "", ""); !errors.Is(err, model.ErrAccountNotFound) {
				t.Fatalf("login verify with a sign-up code: %v, want ErrAccountNotFound", err)
			}
		})

		run("reset: a code for a known phone sets a new password and ends every session", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			ctx := context.Background()
			phone := nextPhone()
			if _, err := e.request(phone); err != nil {
				t.Fatal(err)
			}
			s := e.sender.last()
			id, _, err := e.verify(s, phone, s.code)
			if err != nil {
				t.Fatal(err)
			}
			e.exec(`INSERT INTO refresh_tokens (id, family_id, user_id, token_hash, expires_at) VALUES (gen_random_uuid(), gen_random_uuid(), $1, sha256(gen_random_uuid()::text::bytea), now() + interval '1 day')`, id)
			// An unknown phone gets an id and no code, so the answer does not tell.
			before := e.sender.count()
			if rid, err := e.svc.RequestOtp(ctx, model.ModeReset, nextPhone(), "", nextIP(), "token"); err != nil || len(rid) != 32 || e.sender.count() != before {
				t.Fatalf("unknown phone: %q, %v, %d sends", rid, err, e.sender.count()-before)
			}
			e.endCooldown(t, phone)
			if _, err := e.svc.RequestOtp(ctx, model.ModeReset, phone, "", nextIP(), "token"); err != nil {
				t.Fatal(err)
			}
			r := e.sender.last()
			if err := e.svc.ResetPassword(ctx, r.id, phone, r.code, "short"); !errors.Is(err, model.ErrWeakPassword) {
				t.Fatalf("weak new password: %v", err)
			}
			if err := e.svc.ResetPassword(ctx, r.id, phone, r.code, "a brand new password"); err != nil {
				t.Fatal(err)
			}
			if err := e.svc.ResetPassword(ctx, r.id, phone, r.code, "a brand new password"); !errors.Is(err, model.ErrExpired) {
				t.Errorf("the code worked twice: %v", err)
			}
			var live int
			if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM refresh_tokens WHERE user_id = $1 AND revoked_at IS NULL`, id).Scan(&live); err != nil || live != 0 {
				t.Errorf("%d live sessions after a reset, %v", live, err)
			}
			e.endCooldown(t, phone)
			if _, err := e.svc.RequestOtp(ctx, model.ModeLogin, phone, testPassword, nextIP(), "token"); !errors.Is(err, model.ErrInvalidCredentials) {
				t.Errorf("the old password after a reset: %v", err)
			}
			if _, err := e.svc.RequestOtp(ctx, model.ModeLogin, phone, "a brand new password", nextIP(), "token"); err != nil {
				t.Errorf("the new password: %v", err)
			}
		})

		run("sign up then sign in again", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			phone := nextPhone()
			s, err := e.request(phone)
			if err != nil {
				t.Fatal(err)
			}
			if s.phone != e164(phone) || len(s.code) != 6 || len(s.id) != 32 {
				t.Fatalf("sender got %+v", s)
			}
			id, isNew, err := e.verify(s, phone, s.code)
			if err != nil || !isNew || id == "" {
				t.Fatalf("first verify = %q, %v, %v", id, isNew, err)
			}
			if _, _, err := e.verify(s, phone, s.code); !errors.Is(err, model.ErrExpired) {
				t.Errorf("a used code worked again: %v", err)
			}
			e.endCooldown(t, phone)
			s2, err := e.request(phone)
			if err != nil {
				t.Fatal(err)
			}
			id2, isNew2, err := e.verify(s2, phone, s2.code)
			if err != nil || isNew2 || id2 != id {
				t.Errorf("second sign-in = %q, %v, %v; want %q, false", id2, isNew2, err, id)
			}
		})

		run("the stored hash holds no phone number", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			phone := nextPhone()
			s, err := e.request(phone)
			if err != nil {
				t.Fatal(err)
			}
			h, err := e.raw.HGetAll(context.Background(), "otp:"+s.id).Result()
			if err != nil {
				t.Fatal(err)
			}
			if len(h) != 4 || h["phone_hash"] == "" || h["code_hmac"] == "" || h["attempts"] != "0" || h["purpose"] != "SIGN_IN" {
				t.Fatalf("fields = %v, want phone_hash, code_hmac, attempts, purpose", h)
			}
			for k, v := range h {
				if strings.Contains(v, phone[1:]) || strings.Contains(v, s.code) {
					t.Errorf("field %s holds the phone or the code: %q", k, v)
				}
			}
			if ttl := e.raw.TTL(context.Background(), "otp:"+s.id).Val(); ttl <= 0 || ttl > 5*time.Minute {
				t.Errorf("ttl = %v, want within 5 minutes", ttl)
			}
		})

		run("five wrong codes kill the request", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			phone := nextPhone()
			s, _ := e.request(phone)
			for i := range 5 {
				if _, _, err := e.verify(s, phone, wrongCode(s.code)); !errors.Is(err, model.ErrInvalidCode) {
					t.Fatalf("wrong code %d: %v", i+1, err)
				}
			}
			if _, _, err := e.verify(s, phone, s.code); !errors.Is(err, model.ErrExpired) {
				t.Errorf("the right code after 5 wrong ones: %v, want expired", err)
			}
		})

		run("parallel guesses cannot exceed five", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			phone := nextPhone()
			s, _ := e.request(phone)
			var wrong, gone atomic.Int32
			var wg sync.WaitGroup
			for range 20 {
				wg.Go(func() {
					_, _, err := e.verify(s, phone, wrongCode(s.code))
					switch {
					case errors.Is(err, model.ErrInvalidCode):
						wrong.Add(1)
					case errors.Is(err, model.ErrExpired):
						gone.Add(1)
					}
				})
			}
			wg.Wait()
			if wrong.Load() != 5 || gone.Load() != 15 {
				t.Errorf("%d wrong, %d expired; want exactly 5 and 15", wrong.Load(), gone.Load())
			}
		})

		run("a second request within the cooldown is refused", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			phone := nextPhone()
			if _, err := e.request(phone); err != nil {
				t.Fatal(err)
			}
			_, err := e.request(phone)
			var r model.RateLimited
			if !errors.As(err, &r) || r.After != 60*time.Second {
				t.Errorf("second request: %v, want rate limited for 60s", err)
			}
			if e.sender.count() != 1 {
				t.Errorf("%d codes sent, want 1", e.sender.count())
			}
		})

		run("parallel requests for one phone send once", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			phone := nextPhone()
			var ok atomic.Int32
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					if _, err := e.request(phone); err == nil {
						ok.Add(1)
					}
				})
			}
			wg.Wait()
			if ok.Load() != 1 || e.sender.count() != 1 {
				t.Errorf("%d requests succeeded and %d codes were sent, want 1 and 1", ok.Load(), e.sender.count())
			}
		})

		run("a phone gets five codes an hour", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			phone := nextPhone()
			for i := range 5 {
				e.endCooldown(t, phone)
				if _, err := e.request(phone); err != nil {
					t.Fatalf("request %d: %v", i+1, err)
				}
			}
			e.endCooldown(t, phone)
			if _, err := e.request(phone); !rateLimited(err) {
				t.Errorf("sixth request: %v, want rate limited", err)
			}
		})

		run("an IP flood is stopped before the captcha is asked", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			ip := nextIP()
			e.captcha.err = model.ErrCaptcha
			for i := range model.IPRequestsPerHr {
				if _, err := e.svc.RequestOtp(context.Background(), model.ModeSignUp, nextPhone(), testPassword, ip, "t"); !errors.Is(err, model.ErrCaptcha) {
					t.Fatalf("request %d: %v, want captcha refused", i+1, err)
				}
			}
			if _, err := e.svc.RequestOtp(context.Background(), model.ModeSignUp, nextPhone(), testPassword, ip, "t"); !rateLimited(err) {
				t.Errorf("request over the IP limit: %v, want rate limited", err)
			}
			if got := e.captcha.calls.Load(); got != model.IPRequestsPerHr {
				t.Errorf("captcha asked %d times, want %d: the limit must come first", got, model.IPRequestsPerHr)
			}
		})

		run("an IPv6 client counts by its /64", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			prefix := fmt.Sprintf("2001:db8:%x:1", seq.Add(1))
			for i := range model.IPRequestsPerHr {
				if _, err := e.svc.RequestOtp(context.Background(), model.ModeSignUp, nextPhone(), testPassword, fmt.Sprintf("%s::%d", prefix, i+1), "t"); err != nil {
					t.Fatalf("request %d: %v", i+1, err)
				}
			}
			if _, err := e.svc.RequestOtp(context.Background(), model.ModeSignUp, nextPhone(), testPassword, prefix+"::ffff", "t"); !rateLimited(err) {
				t.Errorf("another address of the same /64: %v, want rate limited", err)
			}
		})

		run("an unreachable captcha refuses and sends nothing", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			e.captcha.err = errors.New("cloudflare down")
			if _, err := e.request(nextPhone()); !errors.Is(err, model.ErrTryLater) {
				t.Errorf("got %v, want try later (not unavailable: that opens the gateway's breaker)", err)
			}
			if e.sender.count() != 0 {
				t.Error("a code was sent")
			}
		})

		run("the hourly budget stops at its limit and a new hour starts afresh", func(t *testing.T, mk func(options) *env) {
			e := mk(options{budget: 5})
			for i := range 5 {
				if _, err := e.request(nextPhone()); err != nil {
					t.Fatalf("request %d: %v", i+1, err)
				}
			}
			if _, err := e.request(nextPhone()); !rateLimited(err) {
				t.Errorf("request over the budget: %v, want rate limited", err)
			}
			if e.sender.count() != 5 {
				t.Errorf("%d codes sent, want 5", e.sender.count())
			}
			e.clock.add(time.Hour)
			if _, err := e.request(nextPhone()); err != nil {
				t.Errorf("first request of the next hour: %v", err)
			}
		})

		run("a dead cache refuses and sends nothing", func(t *testing.T, mk func(options) *env) {
			dead := cachetest.File(t, "redis://127.0.0.1:1/0")
			e := mk(options{cache: &dead})
			if _, err := e.request(nextPhone()); !errors.Is(err, model.ErrUnavailable) {
				t.Errorf("got %v, want unavailable", err)
			}
			if _, _, err := e.svc.VerifyOtp(context.Background(), model.ModeSignUp, strings.Repeat("a", 32), nextPhone(), "123456", model.PolicyVersion, "Test Shopper", testPassword); !errors.Is(err, model.ErrUnavailable) {
				t.Errorf("verify with a dead cache: %v, want unavailable", err)
			}
			if e.sender.count() != 0 {
				t.Error("a code was sent")
			}
		})

		run("Zalo without an account falls back to SMS", func(t *testing.T, mk func(options) *env) {
			zns := &fakeSender{err: sender.ErrNoZaloAccount}
			sms := &fakeSender{}
			chain, err := sender.NewChain(slog.New(slog.NewTextHandler(io.Discard, nil)), zns, sms)
			if err != nil {
				t.Fatal(err)
			}
			e := mk(options{send: chain})
			if _, err := e.svc.RequestOtp(context.Background(), model.ModeSignUp, nextPhone(), testPassword, nextIP(), "t"); err != nil {
				t.Fatal(err)
			}
			if zns.count() != 0 || sms.count() != 1 {
				t.Errorf("zns %d, sms %d; want 0 and 1", zns.count(), sms.count())
			}
		})

		run("a failed send is an error and not refunded", func(t *testing.T, mk func(options) *env) {
			e := mk(options{budget: 2})
			e.sender.err = errors.New("provider down")
			for range 2 {
				if _, err := e.request(nextPhone()); !errors.Is(err, model.ErrTryLater) {
					t.Fatalf("got %v, want try later", err)
				}
			}
			e.sender.err = nil
			if _, err := e.request(nextPhone()); !rateLimited(err) {
				t.Errorf("after two failed sends: %v, want the budget spent", err)
			}
		})

		run("the hourly send cap bounds the guesses on one phone", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			phone := nextPhone()
			for range 5 { // 5 sends x 5 attempts = 25 guesses an hour, the most anyone gets
				e.endCooldown(t, phone)
				s, err := e.request(phone)
				if err != nil {
					t.Fatal(err)
				}
				for range 5 {
					_, _, _ = e.verify(s, phone, wrongCode(s.code))
				}
			}
			e.endCooldown(t, phone)
			if _, err := e.request(phone); !rateLimited(err) {
				t.Errorf("sixth request in the hour: %v, want rate limited", err)
			}
		})

		run("a counter that cannot be written refuses even the right code", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			phone := nextPhone()
			s, _ := e.request(phone)
			// HINCRBY fails on a non-integer: it stands in for a write refused by a full cache.
			if err := e.raw.HSet(context.Background(), "otp:"+s.id, "attempts", "x").Err(); err != nil {
				t.Fatal(err)
			}
			if _, _, err := e.verify(s, phone, s.code); !errors.Is(err, model.ErrUnavailable) {
				t.Errorf("right code with a broken counter: %v, want unavailable (count first, then compare)", err)
			}
		})

		run("a wrong phone on someone's request locks no one out", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			attacker, victim := nextPhone(), nextPhone()
			for range 2 {
				e.endCooldown(t, attacker)
				s, err := e.request(attacker)
				if err != nil {
					t.Fatal(err)
				}
				for range 5 {
					if _, _, err := e.verify(s, victim, s.code); !errors.Is(err, model.ErrInvalidCode) {
						t.Fatalf("victim's phone on the attacker's request: %v, want wrong code", err)
					}
				}
			}
			if keys := append(e.raw.Keys(context.Background(), "otp:fail:*").Val(), e.raw.Keys(context.Background(), "otp:block:*").Val()...); len(keys) != 0 {
				t.Errorf("%v exist: there is no per-phone failure counter or block to lock someone out with", keys)
			}
			e.endCooldown(t, victim)
			s, err := e.request(victim)
			if err != nil {
				t.Fatalf("the victim cannot request a code: %v", err)
			}
			if _, _, err := e.verify(s, victim, s.code); err != nil {
				t.Errorf("the victim cannot sign in: %v", err)
			}
		})

		run("parallel first sign-ins make one account", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			phone := nextPhone()
			var codes []sent
			for range 2 {
				e.endCooldown(t, phone)
				s, err := e.request(phone)
				if err != nil {
					t.Fatal(err)
				}
				codes = append(codes, s)
			}
			ids, news := make([]string, 2), make([]bool, 2)
			errs := make([]error, 2)
			var wg sync.WaitGroup
			for i := range codes {
				wg.Go(func() { ids[i], news[i], errs[i] = e.verify(codes[i], phone, codes[i].code) })
			}
			wg.Wait()
			// Both asked to sign up the same phone: one account is made, and the other sign-up is told it exists.
			won, lost := 0, 0
			for i := range errs {
				switch {
				case errs[i] == nil && news[i]:
					won++
				case errors.Is(errs[i], model.ErrAccountExists):
					lost++
				}
			}
			if won != 1 || lost != 1 {
				t.Errorf("ids %v, new %v, errors %v; want exactly one sign-up and one ErrAccountExists", ids, news, errs)
			}
			if n := e.count(`SELECT count(*) FROM users WHERE phone_e164 = $1`, e164(phone)); n != 1 {
				t.Errorf("%d accounts for one phone", n)
			}
		})

		run("a terms version that is not the current one is refused before the code is spent", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			phone := nextPhone()
			s, _ := e.request(phone)
			for _, v := range []string{"", "  ", "2025-01-01", "2026-09-01 ", "2099-01-01"} {
				if _, _, err := e.svc.VerifyOtp(context.Background(), modeFor(repository.NewUsers(e.pool), phone), s.id, phone, s.code, v, "Test Shopper", testPassword); !errors.Is(err, model.ErrPolicyOutdated) {
					t.Errorf("terms %q: %v, want policy outdated", v, err)
				}
			}
			var users, consents, events int
			for q, n := range map[string]*int{
				"SELECT count(*) FROM users WHERE phone_e164 = '" + e164(phone) + "'":                                              &users,
				"SELECT count(*) FROM user_consents c JOIN users u ON u.id = c.user_id WHERE u.phone_e164 = '" + e164(phone) + "'": &consents,
				"SELECT count(*) FROM outbox o JOIN users u ON u.id = o.aggregate_id WHERE u.phone_e164 = '" + e164(phone) + "'":   &events,
			} {
				if err := e.pool.QueryRow(context.Background(), q).Scan(n); err != nil {
					t.Fatal(err)
				}
			}
			if users+consents+events != 0 {
				t.Errorf("a refused sign-in left %d users, %d consents, %d events", users, consents, events)
			}
			// The same code still works with the right version, and the attempts were not used up.
			if id, isNew, err := e.verify(s, phone, s.code); err != nil || !isNew || id == "" {
				t.Errorf("the code after the refusals: %q %v %v", id, isNew, err)
			}
		})

		run("a locked account is refused once its password is proven, and when it locks while a code is out", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			ctx := context.Background()
			phone := nextPhone()
			if _, err := e.request(phone); err != nil { // signs up
				t.Fatal(err)
			}
			s := e.sender.last()
			id, _, err := e.verify(s, phone, s.code)
			if err != nil {
				t.Fatal(err)
			}
			e.endCooldown(t, phone)
			if _, err := e.request(phone); err != nil { // a login code is out
				t.Fatal(err)
			}
			s = e.sender.last()
			e.exec(`UPDATE users SET status = 'LOCKED' WHERE id = $1`, id)
			if _, _, err := e.verify(s, phone, s.code); !errors.Is(err, model.ErrAccountLocked) {
				t.Errorf("verify after the lock: %v, want account locked", err)
			}
			e.endCooldown(t, phone)
			if _, err := e.svc.RequestOtp(ctx, model.ModeLogin, phone, testPassword, nextIP(), "token"); !errors.Is(err, model.ErrAccountLocked) {
				t.Errorf("login request of a locked account: %v, want account locked", err)
			}
			if _, err := e.svc.RequestOtp(ctx, model.ModeLogin, phone, "not the password", nextIP(), "token"); !errors.Is(err, model.ErrInvalidCredentials) {
				t.Errorf("a wrong password must not reveal the lock: %v", err)
			}
		})

		run("a number abroad is refused without sending", func(t *testing.T, mk func(options) *env) {
			e := mk(options{})
			for _, p := range []string{"+14155550123", "0123456789", "+84", "09012"} {
				if _, err := e.request(p); !errors.Is(err, model.ErrInvalidArgument) {
					t.Errorf("%q: %v, want invalid argument", p, err)
				}
			}
			if e.sender.count() != 0 || e.captcha.calls.Load() != 0 {
				t.Error("a refused number reached the captcha or the sender")
			}
		})
	})
}

func (e *env) count(q string, args ...any) (n int) {
	if err := e.pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		panic(err)
	}
	return n
}

func (e *env) exec(q string, args ...any) {
	if _, err := e.pool.Exec(context.Background(), q, args...); err != nil {
		panic(err)
	}
}

// testPassword is the password every test account is created with.
const testPassword = "correct horse battery"

// modeFor picks the mode a legacy-style test needs: a phone with no account signs up, one with an account logs in.
func modeFor(u interface {
	Credentials(context.Context, string) (model.Credentials, bool, error)
}, phone string) model.AuthMode {
	e164, err := model.NormalizePhone(phone)
	if err != nil { // the call under test refuses it whatever the mode
		return model.ModeSignUp
	}
	_, found, err := u.Credentials(context.Background(), e164)
	if err != nil {
		panic(err)
	}
	if found {
		return model.ModeLogin
	}
	return model.ModeSignUp
}
