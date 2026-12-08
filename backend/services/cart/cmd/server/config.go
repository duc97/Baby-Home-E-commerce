package main

import (
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

const serviceName = "cart"

// Config is every CART_* variable cart reads (config.Example prints them).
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

	// The services allowed to call cart, one "name:hex-public-key" per line (B4.2); handler.Allow says what each may call.
	TrustedCallers config.Secret `env:"TRUSTED_CALLERS_FILE,file,required"`
	// cart's own Ed25519 seed (64 hex characters): signs its service tokens to catalog.
	ServiceKey config.Secret `env:"SERVICE_KEY_FILE,file,required"`
	// user's JWKS of the shoppers' access tokens: cart verifies the gateway's X-User-Token itself. Fetched in
	// the background; every RPC answers UNAVAILABLE until it has been.
	UserJWKSURL    string        `env:"USER_JWKS_URL,required"`
	CatalogURL     string        `env:"CATALOG_URL,required"`
	CatalogTimeout time.Duration `env:"CATALOG_TIMEOUT" envDefault:"2s"` // one catalog round trip, price and stock asked together

	// NATS JetStream (B6): the user.deleted consumer. Down, the service still serves and the events wait in the stream.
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
