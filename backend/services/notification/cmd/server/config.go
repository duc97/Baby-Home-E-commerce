package main

import (
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

const serviceName = "notification"

// Config is every NOTIFICATION_* variable notification reads (config.Example prints them). It serves no RPC, so it has no
// list of trusted callers: only a key to sign its own calls to order and user.
type Config struct {
	Env       string     `env:"ENV,required"` // dev | staging | prod
	LogLevel  slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	LogFormat string     `env:"LOG_FORMAT"` // empty = auto (text for dev on a terminal)

	AdminAddr string `env:"ADMIN_ADDR" envDefault:":9090"` // probes + log level, never routed by Envoy

	TracesEndpoint string `env:"TRACES_ENDPOINT"` // where spans are pushed (Tempo, e.g. http://tempo:4318); empty = none

	DatabaseURL  config.SecretFile `env:"DATABASE_URL_FILE,required"` // rendered by Vault Agent
	DBMaxConns   int32             `env:"DB_MAX_CONNS" envDefault:"8"`
	ReadyTimeout time.Duration     `env:"READY_TIMEOUT" envDefault:"2s"`

	// NATS JetStream: the order and payment events. Down, the service still runs and the events wait.
	NATSURL string `env:"NATS_URL,required"`

	// The key that signs notification's calls to order and user (B4.2), and where they are.
	ServiceKey config.Secret `env:"SERVICE_KEY_FILE,file,required"`
	OrderURL   string        `env:"ORDER_URL,required"`
	UserURL    string        `env:"USER_URL,required"`
	RPCTimeout time.Duration `env:"RPC_TIMEOUT" envDefault:"3s"`

	// The provider is the log sender (dev only) until a real one exists: ENV must be dev, so a deployment never swallows messages.
	SendTimeout time.Duration `env:"SEND_TIMEOUT" envDefault:"10s"`
	// A message is taken for Lease; it must be longer than SendTimeout plus two RPCTimeouts.
	Lease         time.Duration `env:"LEASE" envDefault:"2m"`
	Poll          time.Duration `env:"POLL" envDefault:"5s"`
	MaxAttempts   int32         `env:"MAX_ATTEMPTS" envDefault:"8"`      // failed sends before DEAD
	MaxEventAge   time.Duration `env:"MAX_EVENT_AGE" envDefault:"1h"`    // an older event is skipped (STALE)
	MaxPendingAge time.Duration `env:"MAX_PENDING_AGE" envDefault:"24h"` // a message not sent by then is DEAD (EXPIRED)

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
