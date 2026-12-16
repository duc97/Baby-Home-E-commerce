package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/captcha"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/sender"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
)

const serviceName = "user"

// Config is every USER_* variable user reads (config.Example prints them). Secrets arrive as files.
type Config struct {
	Env            string     `env:"ENV,required"` // dev | staging | prod
	LogLevel       slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	LogFormat      string     `env:"LOG_FORMAT"`      // empty = auto (text for dev on a terminal)
	OTLPEndpoint   string     `env:"OTLP_ENDPOINT"`   // where metrics are pushed (VictoriaMetrics, e.g. http://victoriametrics:8428); empty = none
	TracesEndpoint string     `env:"TRACES_ENDPOINT"` // where spans are pushed (Tempo, e.g. http://tempo:4318); empty = none

	HTTPAddr  string `env:"HTTP_ADDR" envDefault:":8080"`  // internal API: the gateway calls it
	AdminAddr string `env:"ADMIN_ADDR" envDefault:":9090"` // probes + log level, never routed by Envoy

	DatabaseURL  config.SecretFile `env:"DATABASE_URL_FILE,required"` // rendered by Vault Agent
	DBMaxConns   int32             `env:"DB_MAX_CONNS" envDefault:"8"`
	ReadyTimeout time.Duration     `env:"READY_TIMEOUT" envDefault:"2s"`
	// OTP codes and their limits (B4.1). The URL can hold the cache's password.
	CacheURL config.SecretFile `env:"CACHE_URL_FILE,required"`
	// HMAC key for phone hashes and codes: at least 32 bytes, read once at startup. Changing it
	// invalidates the OTPs in flight (5 minutes) and nothing else.
	OTPKey        config.Secret `env:"OTP_KEY_FILE,file,required"`
	OTPBudgetHour int           `env:"OTP_BUDGET_PER_HOUR" envDefault:"500"` // every OTP the system may send per hour
	OTPSender     string        `env:"OTP_SENDER" envDefault:"log"`          // log (dev only); zns/sms are not built yet
	// This service's runtime tunables (stricter-only abuse limits), read from config's device listener (http://config:8081)
	// with its device token; empty URL: off, the compiled defaults apply.
	ConfigDeviceURL string            `env:"CONFIG_DEVICE_URL"`
	ConfigToken     config.SecretFile `env:"CONFIG_TOKEN_FILE"`
	ConfigDeviceID  string            `env:"CONFIG_DEVICE_ID"` // optional: a rotated token belongs to a new device id (infra/README.md)

	// Access-token signing keys (B4.2): one 64-hex-character Ed25519 seed per line, the first signs,
	// all are published at /.well-known/jwks.json. Rotation: docs/backend-steps.html B4.2.
	JWTKeys config.Secret `env:"JWT_KEYS_FILE,file,required"`
	// The services allowed to call user, one "name:hex-public-key" per line; handler.Allow says what each may call.
	TrustedCallers config.Secret `env:"TRUSTED_CALLERS_FILE,file,required"`

	// Staff sign-in with a passkey (B4.6b), required: the gateway's staff-api listener serves it (B4.6b2). The keys are
	// their own set, never the shoppers' ones: staff tokens carry the audience "admin" and are
	// published at /.well-known/admin-jwks.json. The RP ID is the admin app's domain and the origins
	// its URLs (https outside dev, whose defaults are localhost and http://localhost:3001).
	AdminJWTKeys    config.Secret `env:"ADMIN_JWT_KEYS_FILE,file,required"`
	WebAuthnRPID    string        `env:"WEBAUTHN_RP_ID"`
	WebAuthnOrigins []string      `env:"WEBAUTHN_ORIGINS"`

	TurnstileSecret    config.Secret `env:"TURNSTILE_SECRET_FILE,file,required"`
	TurnstileHostnames []string      `env:"TURNSTILE_HOSTNAMES"` // hostnames the widget runs on; required outside dev

	// NATS JetStream (B6): the outbox relay publishes to it. Down, the service still serves and the events wait in the outbox.
	NATSURL string `env:"NATS_URL,required"`

	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"20s"`
	DrainDelay      time.Duration `env:"DRAIN_DELAY" envDefault:"0s"`
}

// probeConfig is all the -healthcheck mode needs: it must not depend on secrets being present.
type probeConfig struct {
	AdminAddr string `env:"ADMIN_ADDR" envDefault:":9090"`
}

// readyzURL turns a listen address into the URL a process inside the same container can
// reach: a wildcard host (":9090", "0.0.0.0:9090") becomes 127.0.0.1.
func readyzURL(listenAddr string) (string, error) {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return "", fmt.Errorf("admin address %q: %w", listenAddr, err)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/readyz", nil
}

// adminConfig is the relying party, with the dev defaults, or what is wrong with it: the RP ID must
// be each origin's host or a parent domain of it (the browser refuses the ceremony otherwise).
func (c Config) adminConfig() (service.AdminConfig, error) {
	cfg := service.AdminConfig{RPID: c.WebAuthnRPID, Origins: c.WebAuthnOrigins}
	if c.Env == "dev" && cfg.RPID == "" && len(cfg.Origins) == 0 {
		cfg = service.AdminConfig{RPID: "localhost", Origins: []string{"http://localhost:3001"}}
	}
	if cfg.RPID == "" || len(cfg.Origins) == 0 {
		return cfg, errors.New("USER_WEBAUTHN_RP_ID and USER_WEBAUTHN_ORIGINS are required outside dev")
	}
	for _, o := range cfg.Origins {
		u, err := url.Parse(o)
		switch {
		case err != nil || u.Host == "" || u.Path != "" && u.Path != "/":
			return cfg, fmt.Errorf("USER_WEBAUTHN_ORIGINS: %q is not an origin", o)
		case u.Scheme != "https" && (c.Env != "dev" || u.Scheme != "http"):
			return cfg, fmt.Errorf("USER_WEBAUTHN_ORIGINS: %q must be https outside dev", o)
		case u.Hostname() != cfg.RPID && !strings.HasSuffix(u.Hostname(), "."+cfg.RPID):
			return cfg, fmt.Errorf("USER_WEBAUTHN_RP_ID %q is not the host of %q or a parent domain of it", cfg.RPID, o)
		}
	}
	return cfg, nil
}

// check refuses a configuration that would let production send nothing, send nowhere, or let
// anyone through the captcha.
func (c Config) check() error {
	var errs []error
	if c.OTPBudgetHour < 1 {
		errs = append(errs, fmt.Errorf("USER_OTP_BUDGET_PER_HOUR must be at least 1, got %d", c.OTPBudgetHour))
	}
	if len(c.OTPKey.Reveal()) < 32 {
		errs = append(errs, errors.New("USER_OTP_KEY_FILE must hold at least 32 bytes, e.g. `openssl rand -hex 32`"))
	}
	if c.Env != "dev" {
		if c.TurnstileSecret.Reveal() == captcha.TestSecret {
			errs = append(errs, errors.New("USER_TURNSTILE_SECRET_FILE holds Cloudflare's always-pass test secret: only dev may"))
		}
		if len(c.TurnstileHostnames) == 0 {
			errs = append(errs, errors.New("USER_TURNSTILE_HOSTNAMES is required outside dev"))
		}
	}
	if _, err := c.adminConfig(); err != nil {
		errs = append(errs, err)
	}
	if a := publicKeyOf(c.AdminJWTKeys); a != "" && a == publicKeyOf(c.JWTKeys) {
		errs = append(errs, errors.New("USER_ADMIN_JWT_KEYS_FILE signs with the shoppers' key: staff tokens need their own key set"))
	}
	return errors.Join(errs...)
}

func publicKeyOf(seeds config.Secret) string { k, _ := authn.PublicKeyHex(seeds.Reveal()); return k }

// newSender picks the OTP channel. The log sender prints codes, so it is dev only; the real
// channels (ZNS, then SMS as the fallback: sender.Chain) wait for their contracts, and until
// they exist a non-dev start fails instead of quietly sending nothing.
func newSender(env, name string, logger *slog.Logger) (sender.Sender, error) {
	switch {
	case name == "log" && env == "dev":
		return sender.NewLog(logger), nil
	case name == "log":
		return nil, errors.New("USER_OTP_SENDER=log prints codes to the log: only ENV=dev may use it, and no ZNS/SMS sender is built yet")
	default:
		return nil, fmt.Errorf("USER_OTP_SENDER=%q is not a known sender", name)
	}
}
