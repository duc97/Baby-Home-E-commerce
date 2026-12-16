package main

import (
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/ratelimit"
)

const serviceName = "gateway"

// Config is every GATEWAY_* variable the gateway reads (config.Example prints them). Secrets
// arrive as files (*_FILE).
type Config struct {
	Env            string     `env:"ENV,required"` // dev | staging | prod
	LogLevel       slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	LogFormat      string     `env:"LOG_FORMAT"`                   // empty = auto (text for dev on a terminal)
	OTLPEndpoint   string     `env:"OTLP_ENDPOINT"`                // where metrics are pushed (VictoriaMetrics, e.g. http://victoriametrics:8428); empty = none
	TracesEndpoint string     `env:"TRACES_ENDPOINT"`              // where spans are pushed (Tempo, e.g. http://tempo:4318); empty = none
	TraceRatio     float64    `env:"TRACE_RATIO" envDefault:"0.1"` // share of requests traced: only the gateway starts traces, the others follow it

	HTTPAddr string `env:"HTTP_ADDR" envDefault:":8080"` // /api/*, routed by Envoy
	// The staff app's API (/admin/api/*, B4.6b2), its own listener so the public routes cannot reach it.
	// Not the ops listener below: that one has an unauthenticated PUT /admin/log-level. Envoy routes
	// /admin/api/* to this port and nothing else to it.
	StaffAPIAddr string `env:"STAFF_API_ADDR" envDefault:":8082"`
	// WARNING: the ops listener (probes + log level), unauthenticated and never routed by Envoy.
	// It is not the staff app's API, whatever its name says.
	AdminAddr string `env:"ADMIN_ADDR" envDefault:":9090"`

	// MediaBaseURL is where product images are served, for the URLs the API returns: "/media" is the edge's own route.
	MediaBaseURL   string        `env:"MEDIA_BASE_URL" envDefault:"/media"`
	CatalogURL     string        `env:"CATALOG_URL,required"`
	CatalogTimeout time.Duration `env:"CATALOG_TIMEOUT" envDefault:"800ms"` // per call; catalog is told the deadline too
	// The staff writes (B4.7a) run longer than a read: a create is a transaction of a few statements per SKU.
	CatalogAdminTimeout time.Duration `env:"CATALOG_ADMIN_TIMEOUT" envDefault:"5s"`
	// Bulkhead: calls to catalog in flight at once. Size it below what catalog's DB pool can serve.
	CatalogMaxInFlight int `env:"CATALOG_MAX_IN_FLIGHT" envDefault:"200"`

	// The user service, for the OTP sign-in (B4.1). Its calls include a captcha check and a send, hence the longer deadline.
	UserURL         string        `env:"USER_URL,required"`
	UserTimeout     time.Duration `env:"USER_TIMEOUT" envDefault:"5s"`
	UserMaxInFlight int           `env:"USER_MAX_IN_FLIGHT" envDefault:"50"`

	// The cart service (B5.1): a cart change asks catalog for price and stock first, hence more than a read.
	CartURL         string        `env:"CART_URL,required"`
	CartTimeout     time.Duration `env:"CART_TIMEOUT" envDefault:"3s"`
	CartMaxInFlight int           `env:"CART_MAX_IN_FLIGHT" envDefault:"100"`

	// order places an order in up to 20 s (its own saga timeout), so this one must be longer.
	OrderURL          string        `env:"ORDER_URL,required"`
	OrderTimeout      time.Duration `env:"ORDER_TIMEOUT" envDefault:"25s"`
	OrderAdminTimeout time.Duration `env:"ORDER_ADMIN_TIMEOUT" envDefault:"5s"` // the promotion API: a few statements, not the checkout saga
	OrderMaxInFlight  int           `env:"ORDER_MAX_IN_FLIGHT" envDefault:"50"`

	// The content service (B8.1): the articles are a read of a few indexed rows.
	ContentURL         string        `env:"CONTENT_URL,required"`
	ContentTimeout     time.Duration `env:"CONTENT_TIMEOUT" envDefault:"800ms"`
	ContentMaxInFlight int           `env:"CONTENT_MAX_IN_FLIGHT" envDefault:"100"`
	// The editors' writes (B8.1 PR2): a transaction of a few statements, hence longer than a read.
	ContentAdminTimeout time.Duration `env:"CONTENT_ADMIN_TIMEOUT" envDefault:"5s"`

	// The config service (operators' writes on the staff-api); empty: those routes are not served.
	ConfigURL          string        `env:"CONFIG_URL"`
	ConfigAdminTimeout time.Duration `env:"CONFIG_ADMIN_TIMEOUT" envDefault:"5s"`
	// The gateway's own runtime tunables, read from config's device listener (http://config:8081) with the service's device
	// token; empty URL: off, the compiled defaults apply.
	ConfigDeviceURL string            `env:"CONFIG_DEVICE_URL"`
	ConfigToken     config.SecretFile `env:"CONFIG_TOKEN_FILE"`
	ConfigDeviceID  string            `env:"CONFIG_DEVICE_ID"` // optional: a rotated token belongs to a new device id (infra/README.md)

	// payment, for the payment gateways' callbacks (/api/v1/webhooks/*); empty: those routes are not served.
	PaymentURL     string        `env:"PAYMENT_URL"`
	PaymentTimeout time.Duration `env:"PAYMENT_TIMEOUT" envDefault:"5s"`

	// Access tokens (B4.2). The gateway verifies them against user's published keys, fetched in the
	// background and kept in memory; ServiceKey is this service's own Ed25519 seed (one hex line)
	// that signs its calls to user and catalog.
	UserJWKSURL string `env:"USER_JWKS_URL,required"` // http://user:8080/.well-known/jwks.json
	// The staff tokens' keys (B4.6c), audience admin: user's second key set, used by the staff management routes.
	UserAdminJWKSURL string        `env:"USER_ADMIN_JWKS_URL,required"` // http://user:8080/.well-known/admin-jwks.json
	ServiceKey       config.Secret `env:"SERVICE_KEY_FILE,file,required"`
	// CSRF token keys (B4.4): one hex 32-byte key per line, the first signs and all verify.
	CSRFKeys config.Secret `env:"CSRF_KEYS_FILE,file,required"`

	// Rate limit counters (B3.6). The URL can hold the cache's password.
	CacheURL config.SecretFile `env:"CACHE_URL_FILE,required"`
	// Feature flags (B2.9). The server may be down: flags then answer their default. The token
	// is a Unleash client token, a file rendered by Vault Agent.
	UnleashURL   string            `env:"UNLEASH_URL,required"` // http://unleash:4242/api
	UnleashToken config.SecretFile `env:"UNLEASH_TOKEN_FILE,required"`
	// X-Edge-Secret values, one per line, that Envoy and the storefront send with the shopper's
	// CF-Connecting-IP. Required outside dev: without it every SSR request counts as the
	// storefront's one address.
	EdgeSecret config.SecretFile `env:"EDGE_SECRET_FILE"`

	// Longer than ORDER_TIMEOUT: a createOrder in flight when the gateway stops still gets its answer.
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"27s"`
	DrainDelay      time.Duration `env:"DRAIN_DELAY" envDefault:"0s"`
}

// probeConfig is all the -healthcheck mode needs.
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

// edgeSecrets reads EdgeSecret; dev may run without one.
func edgeSecrets(cfg Config) ([][]byte, error) {
	if cfg.EdgeSecret.Path() == "" {
		if cfg.Env == "dev" {
			return nil, nil
		}
		return nil, fmt.Errorf("GATEWAY_EDGE_SECRET_FILE is required outside dev")
	}
	s, err := cfg.EdgeSecret.Read()
	if err != nil {
		return nil, err
	}
	return ratelimit.Secrets(s.Reveal())
}
