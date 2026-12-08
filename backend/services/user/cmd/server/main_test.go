package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/captcha"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/testdb"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func secretFile(t *testing.T, content string) config.Secret {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	var f config.SecretFile
	if err := f.UnmarshalText([]byte(path)); err != nil {
		t.Fatal(err)
	}
	s, err := f.Read()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func waitFor(t *testing.T, url string) *http.Response {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := http.Get(url) // #nosec G107 -- test URL
		if err == nil {
			return resp
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never answered: %v", url, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

const (
	gatewaySeed = "0101010101010101010101010101010101010101010101010101010101010101"
	jwtSeed     = "0202020202020202020202020202020202020202020202020202020202020202"
	adminSeed   = "0303030303030303030303030303030303030303030303030303030303030303"
)

// authConfig is the B4.2 part of a valid Config: the signing keys (shoppers' and staff's), and the gateway as the one trusted caller.
func authConfig(t *testing.T) Config {
	t.Helper()
	pub, err := authn.PublicKeyHex(gatewaySeed)
	if err != nil {
		t.Fatal(err)
	}
	return Config{JWTKeys: secretFile(t, jwtSeed), AdminJWTKeys: secretFile(t, adminSeed), TrustedCallers: secretFile(t, "gateway:"+pub)}
}

// TestServeEndToEnd wires user exactly as main does, against a real Postgres and cache.
func TestServeEndToEnd(t *testing.T) {
	dbURL := testdb.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh")
	cachetest.Run(t, func(t *testing.T, cacheURL config.SecretFile) {
		cfg := authConfig(t)
		cfg = Config{
			JWTKeys: cfg.JWTKeys, AdminJWTKeys: cfg.AdminJWTKeys, TrustedCallers: cfg.TrustedCallers,
			Env: "dev", HTTPAddr: freeAddr(t), AdminAddr: freeAddr(t), DatabaseURL: dbURL, NATSURL: "nats://" + freeAddr(t), CacheURL: cacheURL,
			DBMaxConns: 2, ReadyTimeout: time.Second, ShutdownTimeout: 5 * time.Second,
			OTPKey: secretFile(t, strings.Repeat("k", 64)), OTPBudgetHour: 10, OTPSender: "log",
			TurnstileSecret: secretFile(t, captcha.TestSecret),
		}
		logger, err := logging.New(io.Discard, logging.Config{Service: serviceName, Env: "dev"})
		if err != nil {
			t.Fatal(err)
		}
		var level slog.LevelVar
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- serve(ctx, logger, &level, cfg) }()

		for url, want := range map[string]int{
			"http://" + cfg.AdminAddr + "/readyz": http.StatusOK,
			"http://" + cfg.HTTPAddr + "/readyz":  http.StatusNotFound, // probes are not on the API port
		} {
			resp := waitFor(t, url)
			_ = resp.Body.Close()
			if resp.StatusCode != want {
				t.Errorf("%s = %d, want %d", url, resp.StatusCode, want)
			}
		}

		// Over real gRPC: handler -> service -> cache. An unknown request is simply expired.
		h2c := new(http.Protocols)
		h2c.SetUnencryptedHTTP2(true)
		httpc := &http.Client{Transport: &http.Transport{Protocols: h2c}}
		gateway, _ := authn.NewServiceSigner("gateway", gatewaySeed)
		rpc := userv1connect.NewUserServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(gateway.To("user")))

		// B4.2: a container with no service token cannot forge client_ip (or anything else).
		bare := userv1connect.NewUserServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC())
		_, err = bare.RequestOtp(ctx, connect.NewRequest(&userv1.RequestOtpRequest{Phone: "0901000001", ClientIp: "198.51.100.9", CaptchaToken: "t", Mode: userv1.AuthMode_AUTH_MODE_LOGIN}))
		if connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("RequestOtp without a service token: %v, want Unauthenticated", err)
		}
		// The public keys are served on the internal port, with the cache header.
		resp := waitFor(t, "http://"+cfg.HTTPAddr+"/.well-known/jwks.json")
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "public, max-age=300" || !strings.Contains(string(body), `"Ed25519"`) {
			t.Errorf("jwks = %d %q %s", resp.StatusCode, resp.Header.Get("Cache-Control"), body)
		}
		_, err = rpc.VerifyOtp(ctx, connect.NewRequest(&userv1.VerifyOtpRequest{RequestId: strings.Repeat("a", 32), Phone: "0901000001", Otp: "123456", TermsVersion: "2026-09-01", Mode: userv1.AuthMode_AUTH_MODE_LOGIN}))
		if connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("unknown request over gRPC: %v, want NotFound", err)
		}
		// B4.3 over real gRPC: an unknown refresh token is the one definitive "invalid"; logout is idempotent.
		_, err = rpc.RefreshSession(ctx, connect.NewRequest(&userv1.RefreshSessionRequest{RefreshToken: strings.Repeat("A", 43)}))
		if connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("unknown refresh token over gRPC: %v, want Unauthenticated", err)
		}
		if _, err = rpc.RevokeSession(ctx, connect.NewRequest(&userv1.RevokeSessionRequest{RefreshToken: strings.Repeat("A", 43)})); err != nil {
			t.Errorf("revoking an unknown refresh token: %v, want success", err)
		}
		_, err = rpc.RequestOtp(ctx, connect.NewRequest(&userv1.RequestOtpRequest{Phone: "+14155550123", ClientIp: "203.0.113.7", CaptchaToken: "t", Mode: userv1.AuthMode_AUTH_MODE_LOGIN}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("a number abroad over gRPC: %v, want InvalidArgument", err)
		}

		// B4.5a over real gRPC: the profile RPCs act for the forwarded token's user only.
		issuer, _ := authn.NewIssuer(jwtSeed)
		forward := func(tok string) []connect.Interceptor {
			return []connect.Interceptor{gateway.To("user"), connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
				return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
					if tok != "" {
						req.Header().Set(authn.UserTokenHeader, tok)
					}
					return next(ctx, req)
				}
			})}
		}
		ghost, _ := issuer.Issue("0197e4c2-0000-7000-8000-000000000001", "sid") // signed by user, but no such account
		for name, tok := range map[string]string{"no token": "", "an account that does not exist": ghost} {
			c := userv1connect.NewUserServiceClient(httpc, "http://"+cfg.HTTPAddr, connect.WithGRPC(), connect.WithInterceptors(forward(tok)...))
			if _, err := c.GetProfile(ctx, connect.NewRequest(&userv1.GetProfileRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
				t.Errorf("GetProfile with %s: %v, want Unauthenticated", name, err)
			}
			if _, err := c.AddChild(ctx, connect.NewRequest(&userv1.AddChildRequest{Nickname: "Bé", BirthMonth: "2026-03"})); connect.CodeOf(err) != connect.CodeUnauthenticated {
				t.Errorf("AddChild with %s: %v, want Unauthenticated", name, err)
			}
		}
		if _, err := rpc.ListProvinces(ctx, connect.NewRequest(&userv1.ListProvincesRequest{})); err != nil { // public reference data
			t.Errorf("ListProvinces: %v", err)
		}

		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve returned %v after a clean shutdown", err)
		}
	})
}

func TestServeRefusesAProductionStartWithTheLogSender(t *testing.T) {
	cfg := authConfig(t)
	cfg.Env, cfg.OTPKey = "prod", secretFile(t, strings.Repeat("k", 64))
	cfg.OTPBudgetHour, cfg.OTPSender = 10, "log"
	cfg.TurnstileSecret, cfg.TurnstileHostnames = secretFile(t, "real"), []string{"shop.example"}
	cfg.WebAuthnRPID, cfg.WebAuthnOrigins = "nhabe.example", []string{"https://admin.nhabe.example"}
	logger, _ := logging.New(io.Discard, logging.Config{Service: serviceName, Env: "prod"})
	var level slog.LevelVar
	err := serve(context.Background(), logger, &level, cfg)
	if err == nil || !strings.Contains(err.Error(), "ENV=dev") {
		t.Errorf("serve = %v, want the refusal before any port or connection opens", err)
	}
}

func TestServeRefusesMalformedAuthFiles(t *testing.T) {
	logger, _ := logging.New(io.Discard, logging.Config{Service: serviceName, Env: "dev"})
	var level slog.LevelVar
	for name, tc := range map[string]struct {
		tweak func(*Config)
		want  string
	}{
		"a short signing seed":     {func(c *Config) { c.JWTKeys = secretFile(t, "abcd") }, "USER_JWT_KEYS_FILE"},
		"no signing key":           {func(c *Config) { c.JWTKeys = secretFile(t, "") }, "USER_JWT_KEYS_FILE"},
		"a bad trusted caller":     {func(c *Config) { c.TrustedCallers = secretFile(t, "gateway:abcd") }, "USER_TRUSTED_CALLERS_FILE"},
		"no trusted caller at all": {func(c *Config) { c.TrustedCallers = secretFile(t, "") }, "USER_TRUSTED_CALLERS_FILE"},
	} {
		cfg := authConfig(t)
		cfg.Env, cfg.OTPKey, cfg.OTPBudgetHour, cfg.OTPSender = "dev", secretFile(t, strings.Repeat("k", 64)), 10, "log"
		cfg.TurnstileSecret = secretFile(t, captcha.TestSecret)
		tc.tweak(&cfg)
		if err := serve(context.Background(), logger, &level, cfg); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: serve = %v, want an error naming %s", name, err, tc.want)
		}
	}
}
