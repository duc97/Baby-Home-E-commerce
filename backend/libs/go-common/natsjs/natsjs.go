// Package natsjs connects a service to NATS JetStream and creates the streams of
// docs/database-design.html §8. Services publish through the outbox relay (outbox.Relay) and never
// call Publish after a commit themselves. NATS is not authenticated yet (B9): the dev stack binds
// it to loopback, but any container on the compose network can publish.
package natsjs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// streams is §8: stream name -> subjects. Which events a stream carries is decided there.
var streams = map[string][]string{
	"ORDERS":   {"order.>"},
	"PAYMENTS": {"payment.>"},
	"USERS":    {"user.>", "consent.>"},
	"CATALOG":  {"catalog.>"},
	"CARTS":    {"cart.>"},
	"CONTENT":  {"content.>"},
	"CONFIG":   {"config.>"},
}

// Connect returns a JetStream handle. It does not fail when NATS is down: the connection retries
// forever in the background and calls fail until it is up, so a service starts (and answers its
// API) without it; the outbox keeps the events meanwhile. Close drains it.
func Connect(url, name string, logger *slog.Logger) (jetstream.JetStream, func(), error) {
	nc, err := nats.Connect(url,
		nats.Name(name),
		nats.RetryOnFailedConnect(true),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(time.Second),
		nats.ReconnectJitter(time.Second, 5*time.Second),
		nats.DisconnectErrHandler(func(_ *nats.Conn, err error) { logger.Warn("nats disconnected", "error", err) }),
		nats.ReconnectHandler(func(c *nats.Conn) { logger.Info("nats reconnected", "url", c.ConnectedUrl()) }),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("nats connect: %w", err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, nil, fmt.Errorf("jetstream: %w", err)
	}
	return js, func() {
		if nc.Drain() != nil { // not connected, so nothing to drain
			nc.Close()
		}
	}, nil
}

// EnsureStream creates the stream or brings it to §8's settings: file storage, 7 days, a 2 minute
// window in which a repeated Nats-Msg-Id is dropped, and NATS_STREAM_REPLICAS copies (unprefixed: it
// describes the NATS cluster, not a service; 3 on k8s, K5). Unset keeps an existing stream's count, so
// a process started without it never shrinks prod's streams; a new one gets 1. Publishers and consumers
// both call it, so start-up order does not matter. No size limit yet (B9): a full disk is the alert,
// never a silently dropped user.deleted.
func EnsureStream(ctx context.Context, js jetstream.JetStream, name string) error {
	subjects, ok := streams[name]
	if !ok {
		return fmt.Errorf("unknown stream %q", name)
	}
	replicas, err := streamReplicas(os.Getenv("NATS_STREAM_REPLICAS"))
	if err != nil {
		return err
	}
	if replicas == 0 {
		replicas = 1
		if s, err := js.Stream(ctx, name); err == nil {
			replicas = s.CachedInfo().Config.Replicas
		} else if !errors.Is(err, jetstream.ErrStreamNotFound) {
			return fmt.Errorf("stream %s: %w", name, err)
		}
	}
	_, err = js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name: name, Subjects: subjects, Storage: jetstream.FileStorage, Replicas: replicas,
		MaxAge: 7 * 24 * time.Hour, Duplicates: 2 * time.Minute,
	})
	if err != nil {
		return fmt.Errorf("stream %s: %w", name, err)
	}
	return nil
}

// streamReplicas parses NATS_STREAM_REPLICAS: empty is 0 (keep what exists), else a count NATS accepts (1–5).
func streamReplicas(v string) (int, error) {
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 5 {
		return 0, fmt.Errorf("NATS_STREAM_REPLICAS=%q: want 1 to 5", v)
	}
	return n, nil
}
