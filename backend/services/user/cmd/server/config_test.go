package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/captcha"
)

func TestEnvExampleListsEveryVariable(t *testing.T) {
	out, err := config.Example[Config](serviceName)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"USER_ENV=\n", "USER_HTTP_ADDR=:8080\n", "USER_DATABASE_URL_FILE=\n", "USER_CACHE_URL_FILE=\n",
		"USER_OTP_KEY_FILE=\n", "USER_OTP_BUDGET_PER_HOUR=500\n", "USER_OTP_SENDER=log\n",
		"USER_TURNSTILE_SECRET_FILE=\n", "USER_TURNSTILE_HOSTNAMES=\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("example lacks %q:\n%s", want, out)
		}
	}
}

func TestProbeTargetUsesLoopbackForAWildcardAddress(t *testing.T) {
	if got, err := readyzURL(":9090"); err != nil || got != "http://127.0.0.1:9090/readyz" {
		t.Errorf("readyzURL(:9090) = %q, %v", got, err)
	}
	if _, err := readyzURL("no-port"); err == nil {
		t.Error("readyzURL accepted an address without a port")
	}
}

func secret(t *testing.T, v string) config.Secret {
	t.Helper()
	var s config.Secret
	if err := s.UnmarshalText([]byte(v)); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCheckRefusesWhatWouldBeUnsafe(t *testing.T) {
	good := Config{Env: "prod", OTPBudgetHour: 500, OTPKey: secret(t, strings.Repeat("k", 32)),
		TurnstileSecret: secret(t, "real-secret"), TurnstileHostnames: []string{"shop.example"},
		WebAuthnRPID: "nhabe.example", WebAuthnOrigins: []string{"https://admin.nhabe.example"}}
	if err := good.check(); err != nil {
		t.Fatalf("a good production config: %v", err)
	}
	for name, mutate := range map[string]func(*Config){
		"short OTP key":    func(c *Config) { c.OTPKey = secret(t, "short") },
		"no budget":        func(c *Config) { c.OTPBudgetHour = 0 },
		"test captcha":     func(c *Config) { c.TurnstileSecret = secret(t, captcha.TestSecret) },
		"no hostname":      func(c *Config) { c.TurnstileHostnames = nil },
		"short key in dev": func(c *Config) { c.Env = "dev"; c.OTPKey = secret(t, "short") },
	} {
		c := good
		mutate(&c)
		if err := c.check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	dev := good
	dev.Env, dev.TurnstileSecret, dev.TurnstileHostnames = "dev", secret(t, captcha.TestSecret), nil
	if err := dev.check(); err != nil {
		t.Errorf("dev with the test captcha: %v", err)
	}
}

func TestTheLogSenderStartsOnlyInDev(t *testing.T) {
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	if _, err := newSender("dev", "log", log); err != nil {
		t.Errorf("dev: %v", err)
	}
	for _, env := range []string{"staging", "prod", ""} {
		if _, err := newSender(env, "log", log); err == nil || !strings.Contains(err.Error(), "ENV=dev") {
			t.Errorf("env %q: %v, want a refusal that says only dev may", env, err)
		}
	}
	if _, err := newSender("dev", "zns", log); err == nil {
		t.Error("an unbuilt sender was accepted")
	}
}

func TestAdminSignInConfig(t *testing.T) {
	seed := func(b string) config.Secret { return secret(t, strings.Repeat(b, 32)) }
	good := Config{Env: "prod", OTPBudgetHour: 500, OTPKey: secret(t, strings.Repeat("k", 32)), TurnstileSecret: secret(t, "real"), TurnstileHostnames: []string{"shop.example"},
		JWTKeys: seed("0a"), AdminJWTKeys: seed("0b"), WebAuthnRPID: "nhabe.example", WebAuthnOrigins: []string{"https://admin.nhabe.example"}}
	if err := good.check(); err != nil {
		t.Fatalf("a good staff sign-in config: %v", err)
	}
	for name, mutate := range map[string]func(*Config){
		"no RP ID":                      func(c *Config) { c.WebAuthnRPID = "" },
		"no origin":                     func(c *Config) { c.WebAuthnOrigins = nil },
		"http outside dev":              func(c *Config) { c.WebAuthnOrigins = []string{"http://admin.nhabe.example"} },
		"an origin with a path":         func(c *Config) { c.WebAuthnOrigins = []string{"https://admin.nhabe.example/x"} },
		"an RP ID that is not a parent": func(c *Config) { c.WebAuthnRPID = "other.example" },
		"a suffix that is no domain":    func(c *Config) { c.WebAuthnOrigins = []string{"https://evilnhabe.example"} },
		"the shoppers' key":             func(c *Config) { c.AdminJWTKeys = c.JWTKeys },
	} {
		c := good
		mutate(&c)
		if err := c.check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	dev := good
	dev.Env, dev.WebAuthnRPID, dev.WebAuthnOrigins = "dev", "", nil
	if rp, err := dev.adminConfig(); err != nil || rp.RPID != "localhost" || rp.Origins[0] != "http://localhost:3001" {
		t.Errorf("dev defaults: %+v, %v", rp, err)
	}
}
