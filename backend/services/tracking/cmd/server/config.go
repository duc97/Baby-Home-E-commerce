package main

import (
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

const serviceName = "tracking"

// Config is every TRACKING_* variable tracking reads (config.Example prints them). It has no database and serves no RPC: it
// listens to NATS and writes Kafka.
type Config struct {
	Env       string     `env:"ENV,required"` // dev | staging | prod
	LogLevel  slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	LogFormat string     `env:"LOG_FORMAT"` // empty = auto (text for dev on a terminal)

	AdminAddr string `env:"ADMIN_ADDR" envDefault:":9090"` // probes + log level, never routed by Envoy

	OTLPEndpoint   string `env:"OTLP_ENDPOINT"`   // where metrics are pushed (VictoriaMetrics, e.g. http://victoriametrics:8428); empty = none
	TracesEndpoint string `env:"TRACES_ENDPOINT"` // where spans are pushed (Tempo, e.g. http://tempo:4318); empty = none

	// NATS JetStream: the order, cart and user events. Down, the service still runs and the events wait in their streams.
	NATSURL string `env:"NATS_URL,required"`

	// Kafka (no authentication until B9). The brokers are comma separated; replication is how many brokers keep each partition (1 on a developer's machine).
	KafkaBrokers     []string `env:"KAFKA_BROKERS,required" envSeparator:","`
	KafkaReplication int16    `env:"KAFKA_REPLICATION" envDefault:"1"`
	// ProduceTimeout is how long one write may wait for Kafka's confirmation before the message is retried later.
	ProduceTimeout time.Duration `env:"PRODUCE_TIMEOUT" envDefault:"20s"`

	// The key behind every user code written to Kafka (HMAC-SHA256, at least 32 bytes). It must never change while the AI side
	// holds data: a new key gives every person a new code. The gateway's analyticsId (B8.4) uses the same key.
	PseudonymKey config.Secret `env:"PSEUDONYM_KEY_FILE,file,required"`

	// The browser events (POST /api/v1/events, B8.5), routed to here by Envoy. Open to anyone: the edge limits per address, this per visitor.
	APIAddr string `env:"API_ADDR" envDefault:":8080"`
	// BehaviorBuffer is how many events may wait for Kafka. Past half of it product_impression is thinned; at the limit events are dropped.
	BehaviorBuffer int `env:"BEHAVIOR_BUFFER" envDefault:"50000"`
	// BehaviorRate is how many events one anonymous_id may send in 10 seconds (a page of 24 products shows 24 impressions).
	BehaviorRate int `env:"BEHAVIOR_RATE" envDefault:"500"`
	// This service's runtime tunables, read from config's device listener (http://config:8081) with its device token;
	// empty URL: off, BEHAVIOR_RATE and the compiled defaults apply.
	ConfigDeviceURL string            `env:"CONFIG_DEVICE_URL"`
	ConfigToken     config.SecretFile `env:"CONFIG_TOKEN_FILE"`
	ConfigDeviceID  string            `env:"CONFIG_DEVICE_ID"` // optional: a rotated token belongs to a new device id (infra/README.md)

	ReadyTimeout    time.Duration `env:"READY_TIMEOUT" envDefault:"2s"`
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"20s"`
	DrainDelay      time.Duration `env:"DRAIN_DELAY" envDefault:"0s"`
}

// probeConfig is all the -healthcheck mode needs: it must not depend on the key being present.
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
