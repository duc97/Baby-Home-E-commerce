package service_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/testdb"
)

// A tightened limit is read when it is checked: it applies to the next request and to a code already issued.
func TestOTPFollowsTunables(t *testing.T) {
	dbURL := testdb.Start(t, initScript)
	cachetest.Run(t, func(t *testing.T, cacheURL config.SecretFile) {
		tun := model.DefaultTunables()
		mk := func() *env { return newEnv(t, dbURL, cacheURL, options{tun: func() model.Tunables { return tun }}) }
		ctx := context.Background()

		t.Run("fewer attempts kill a code issued before the change", func(t *testing.T) {
			e, phone := mk(), nextPhone()
			s, _ := e.request(phone)
			tun = model.DefaultTunables()
			tun.MaxAttempts = 3
			for i := range 3 {
				if _, _, err := e.verify(s, phone, wrongCode(s.code)); !errors.Is(err, model.ErrInvalidCode) {
					t.Fatalf("wrong code %d: %v", i+1, err)
				}
			}
			if _, _, err := e.verify(s, phone, s.code); !errors.Is(err, model.ErrExpired) {
				t.Errorf("the right code after 3 wrong ones: %v, want expired", err)
			}
		})

		t.Run("a longer cooldown is kept and reported", func(t *testing.T) {
			e, phone := mk(), nextPhone()
			tun = model.DefaultTunables()
			tun.CooldownSeconds = 120
			if _, err := e.request(phone); err != nil {
				t.Fatal(err)
			}
			_, err := e.request(phone)
			var r model.RateLimited
			if !errors.As(err, &r) || r.After != 120*time.Second {
				t.Fatalf("second request: %v, want rate limited for 120s", err)
			}
			var longest time.Duration // the cache is shared with other tests' keys: one of them is this phone's
			keys, _ := e.raw.Keys(ctx, "otp:cooldown:*").Result()
			for _, k := range keys {
				longest = max(longest, e.raw.TTL(ctx, k).Val())
			}
			if longest <= 60*time.Second {
				t.Errorf("longest cooldown key lives %v, want over the default 60s", longest)
			}
		})

		t.Run("fewer sends an hour to a phone", func(t *testing.T) {
			e, phone := mk(), nextPhone()
			tun = model.DefaultTunables()
			tun.PhoneSendsPerHour = 4
			for range 4 {
				e.endCooldown(t, phone)
				if _, err := e.request(phone); err != nil {
					t.Fatal(err)
				}
			}
			e.endCooldown(t, phone)
			if _, err := e.request(phone); !rateLimited(err) {
				t.Errorf("fifth send: %v, want rate limited", err)
			}
		})

		t.Run("fewer password tries an hour on a phone, apart from the IP limit", func(t *testing.T) {
			e, phone := mk(), nextPhone()
			if _, err := e.request(phone); err != nil { // signs up
				t.Fatal(err)
			}
			s := e.sender.last()
			if _, _, err := e.verify(s, phone, s.code); err != nil {
				t.Fatal(err)
			}
			tun = model.DefaultTunables()
			tun.PasswordTriesPerHour = 5
			for i := range 6 {
				_, err := e.svc.RequestOtp(ctx, model.ModeLogin, phone, "not the password!", nextIP(), "token")
				if (i < 5) != errors.Is(err, model.ErrInvalidCredentials) {
					t.Errorf("try %d: %v", i+1, err)
				}
			}
		})

		t.Run("fewer requests an hour from an IP", func(t *testing.T) {
			e, ip := mk(), nextIP()
			tun = model.DefaultTunables()
			tun.IPRequestsPerHour = 6
			for i := range 7 {
				phone := nextPhone()
				_, err := e.svc.RequestOtp(ctx, modeFor(repository.NewUsers(e.pool), phone), phone, testPassword, ip, "token")
				if (i < 6) == rateLimited(err) {
					t.Errorf("request %d: %v", i+1, err)
				}
			}
		})
	})
}

// Three wrong step-up signatures end the session once the strike limit is tightened to three.
func TestStepUpFollowsTunables(t *testing.T) {
	e := newAdminEnv(t)
	tun := model.DefaultTunables()
	tun.StepUpStrikes = 3
	var err error
	e.auth, err = service.NewAdminAuth(repository.NewPasskeys(e.pool), e.cache, e.otp, e.issuer,
		service.AdminConfig{RPID: rpID, Origins: []string{origin}, Tunables: func() model.Tunables { return tun }}, e.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	uid, sid, au := e.stepSession()
	for i := range 3 {
		id, opts, err := e.auth.BeginStepUp(ctx, uid, sid, "POST", stepPath, bodyHash("{}"))
		if err != nil {
			t.Fatalf("try %d: %v", i, err)
		}
		refused(t, "wrong rp", e.auth.FinishStepUp(ctx, uid, sid, id, au.sign(opts, "evil.test")))
	}
	if _, _, err := e.auth.BeginStepUp(ctx, uid, sid, "POST", stepPath, bodyHash("{}")); !errors.Is(err, model.ErrUnauthenticated) {
		t.Errorf("session still alive: %v", err)
	}
}

// Leaving the tunables out of the wiring fails at startup instead of silently running on defaults.
func TestTunablesAreRequired(t *testing.T) {
	if _, err := service.NewOTP(nil, nil, nil, nil, service.Config{Key: make([]byte, 32), BudgetPerHour: 1}, nil); err == nil {
		t.Error("NewOTP accepted a config without tunables")
	}
	if _, err := service.NewAdminAuth(nil, nil, nil, nil, service.AdminConfig{RPID: rpID, Origins: []string{origin}}, nil, nil); err == nil {
		t.Error("NewAdminAuth accepted a config without tunables")
	}
}
