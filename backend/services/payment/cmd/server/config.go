package main

import (
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

const serviceName = "payment"

// Config is every PAYMENT_* variable payment reads (config.Example prints them).
type Config struct {
	Env            string     `env:"ENV,required"` // dev | staging | prod
	LogLevel       slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	LogFormat      string     `env:"LOG_FORMAT"`      // empty = auto (text for dev on a terminal)
	OTLPEndpoint   string     `env:"OTLP_ENDPOINT"`   // where metrics are pushed (VictoriaMetrics, e.g. http://victoriametrics:8428); empty = none
	TracesEndpoint string     `env:"TRACES_ENDPOINT"` // where spans are pushed (Tempo, e.g. http://tempo:4318); empty = none

	HTTPAddr  string `env:"HTTP_ADDR" envDefault:":8080"`  // internal API: order calls it
	AdminAddr string `env:"ADMIN_ADDR" envDefault:":9090"` // probes + log level, never routed by Envoy

	DatabaseURL  config.SecretFile `env:"DATABASE_URL_FILE,required"` // rendered by Vault Agent
	DBMaxConns   int32             `env:"DB_MAX_CONNS" envDefault:"8"`
	ReadyTimeout time.Duration     `env:"READY_TIMEOUT" envDefault:"2s"`

	// The services allowed to call payment, one "name:hex-public-key" per line (B4.2); handler.Allow says what each may call.
	TrustedCallers config.Secret `env:"TRUSTED_CALLERS_FILE,file,required"`
	// The dev sandbox that stands in for the online payment providers (POST /sandbox/pay/{id}/success|fail on the
	// internal port, no authentication). Refused to start unless ENV is dev.
	Sandbox bool `env:"SANDBOX" envDefault:"false"`

	// VNPay's terminal and secret (B7.2): set together to accept its callbacks. The payment page itself is not served
	// until the whole B7.2 is in.
	VNPayTmnCode string        `env:"VNPAY_TMN_CODE"`
	VNPaySecret  config.Secret `env:"VNPAY_HASH_SECRET_FILE,file"`

	// NATS JetStream (B6): the outbox relay and the order.cancelled consumer. Down, the service still serves and the events wait.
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
