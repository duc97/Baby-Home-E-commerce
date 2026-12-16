package main

import (
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

const serviceName = "catalog"

// Config is every CATALOG_* variable catalog reads (config.Example prints them).
type Config struct {
	Env            string     `env:"ENV,required"` // dev | staging | prod
	LogLevel       slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	LogFormat      string     `env:"LOG_FORMAT"`      // empty = auto (text for dev on a terminal)
	OTLPEndpoint   string     `env:"OTLP_ENDPOINT"`   // where metrics are pushed (VictoriaMetrics, e.g. http://victoriametrics:8428); empty = none
	TracesEndpoint string     `env:"TRACES_ENDPOINT"` // where spans are pushed (Tempo, e.g. http://tempo:4318); empty = none

	HTTPAddr  string `env:"HTTP_ADDR" envDefault:":8080"`  // public API, routed by Envoy
	AdminAddr string `env:"ADMIN_ADDR" envDefault:":9090"` // probes + log level, never routed by Envoy

	DatabaseURL  config.SecretFile `env:"DATABASE_URL_FILE,required"` // rendered by Vault Agent
	DBMaxConns   int32             `env:"DB_MAX_CONNS" envDefault:"8"`
	ReadyTimeout time.Duration     `env:"READY_TIMEOUT" envDefault:"2s"`
	// Product cache (B2.6). The URL can hold the cache's password.
	CacheURL config.SecretFile `env:"CACHE_URL_FILE,required"`
	// This service's runtime tunables, read from config's device listener (http://config:8081) with its device token;
	// empty URL: off, the compiled defaults apply.
	ConfigDeviceURL string            `env:"CONFIG_DEVICE_URL"`
	ConfigToken     config.SecretFile `env:"CONFIG_TOKEN_FILE"`
	ConfigDeviceID  string            `env:"CONFIG_DEVICE_ID"` // optional: a rotated token belongs to a new device id (infra/README.md)
	// The services allowed to call catalog, one "name:hex-public-key" per line (B4.2). Public keys,
	// delivered like a secret; handler.Allow says which of them may call what.
	TrustedCallers config.Secret `env:"TRUSTED_CALLERS_FILE,file,required"`

	// user's JWKS of the staff tokens (B4.7a): catalog verifies the admin's X-Staff-Token itself. Fetched in
	// the background; the admin RPCs answer UNAVAILABLE until it has been, nothing else depends on it.
	UserAdminJWKSURL string `env:"USER_ADMIN_JWKS_URL,required"`

	// Reviews (B7.5): catalog asks order whether the shopper bought the product, forwarding the shopper's token, so it
	// verifies that token itself with user's keys (fetched in the background; only CreateReview waits for them).
	// ServiceKey is catalog's own Ed25519 seed (64 hex characters): it signs that call, and order must trust it.
	ServiceKey   config.Secret `env:"SERVICE_KEY_FILE,file,required"`
	UserJWKSURL  string        `env:"USER_JWKS_URL,required"`
	OrderURL     string        `env:"ORDER_URL,required"`
	OrderTimeout time.Duration `env:"ORDER_TIMEOUT" envDefault:"3s"`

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
