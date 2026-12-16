package main

import (
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

const serviceName = "order"

// Config is every ORDER_* variable order reads (config.Example prints them).
type Config struct {
	Env            string     `env:"ENV,required"` // dev | staging | prod
	LogLevel       slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	LogFormat      string     `env:"LOG_FORMAT"`      // empty = auto (text for dev on a terminal)
	OTLPEndpoint   string     `env:"OTLP_ENDPOINT"`   // where metrics are pushed (VictoriaMetrics, e.g. http://victoriametrics:8428); empty = none
	TracesEndpoint string     `env:"TRACES_ENDPOINT"` // where spans are pushed (Tempo, e.g. http://tempo:4318); empty = none

	// Over these a voucher change waits for a second ADMIN (docs/admin-security-plan.html §5, P3b): a fixed discount in VND per use, a percent times 100,
	// a usage limit (a voucher without a limit always waits).
	ApprovalFixedVND  int64 `env:"APPROVAL_FIXED_VND" envDefault:"500000"`
	ApprovalPercentBP int64 `env:"APPROVAL_PERCENT_BP" envDefault:"5000"`
	ApprovalUses      int32 `env:"APPROVAL_USES" envDefault:"1000"`
	ApprovalBudgetVND int64 `env:"APPROVAL_BUDGET_VND" envDefault:"50000000"`

	HTTPAddr  string `env:"HTTP_ADDR" envDefault:":8080"`  // internal API: the gateway calls it
	AdminAddr string `env:"ADMIN_ADDR" envDefault:":9090"` // probes + log level, never routed by Envoy

	DatabaseURL  config.SecretFile `env:"DATABASE_URL_FILE,required"` // rendered by Vault Agent
	DBMaxConns   int32             `env:"DB_MAX_CONNS" envDefault:"8"`
	ReadyTimeout time.Duration     `env:"READY_TIMEOUT" envDefault:"2s"`

	// The services allowed to call order, one "name:hex-public-key" per line (B4.2); handler.Allow says what each may call.
	TrustedCallers config.Secret `env:"TRUSTED_CALLERS_FILE,file,required"`
	// order's own Ed25519 seed (64 hex characters): signs its service tokens to catalog, user and payment.
	ServiceKey config.Secret `env:"SERVICE_KEY_FILE,file,required"`
	// user's JWKS of the shoppers' access tokens: order verifies the gateway's X-User-Token itself. Fetched in
	// the background; every RPC answers UNAVAILABLE until it has been.
	UserJWKSURL string `env:"USER_JWKS_URL,required"`
	// user's JWKS of the staff tokens (aud=admin): the promotion API checks the X-Staff-Token and its ADMIN role itself.
	// Not in readiness: until it is fetched only the staff API answers UNAVAILABLE, checkout does not care.
	UserAdminJWKSURL string `env:"USER_ADMIN_JWKS_URL,required"`
	// The services order asks while placing an order. Each timeout bounds one call to it; together they
	// stay under the idempotency key's 30-second hold (service.sagaTimeout is 20).
	CatalogURL     string        `env:"CATALOG_URL,required"`
	CatalogTimeout time.Duration `env:"CATALOG_TIMEOUT" envDefault:"5s"`
	UserURL        string        `env:"USER_URL,required"`
	UserTimeout    time.Duration `env:"USER_TIMEOUT" envDefault:"3s"`
	PaymentURL     string        `env:"PAYMENT_URL,required"`
	PaymentTimeout time.Duration `env:"PAYMENT_TIMEOUT" envDefault:"3s"`

	// The config service's device listener and this service's device token (scope svc-order); both empty = runtime tunables off.
	ConfigDeviceURL string            `env:"CONFIG_DEVICE_URL"`
	ConfigToken     config.SecretFile `env:"CONFIG_TOKEN_FILE"`
	ConfigDeviceID  string            `env:"CONFIG_DEVICE_ID"` // optional: a rotated token belongs to a new device id (infra/README.md)

	// NATS JetStream (B6): the outbox relay and the consumers of user.deleted and the payment events. Down, the service still serves and the events wait.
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
