// Package natsjs connects a service to NATS JetStream and creates the streams of
// docs/database-design.html §8. Services publish through the outbox relay (outbox.Relay) and never
// call Publish after a commit themselves. NATS is not authenticated yet (B9): the dev stack binds
// it to loopback, but any container on the compose network can publish.
package natsjs

import (
	"context"
	"fmt"
	"log/slog"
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

// EnsureStream creates the stream or brings it to §8's settings: file storage, one replica, 7 days,
// a 2 minute window in which a repeated Nats-Msg-Id is dropped. Publishers and consumers both call
// it, so start-up order does not matter, and calling it from several instances is harmless. No size
// limit yet (B9): a full disk is the alert, never a silently dropped user.deleted.
func EnsureStream(ctx context.Context, js jetstream.JetStream, name string) error {
	subjects, ok := streams[name]
	if !ok {
		return fmt.Errorf("unknown stream %q", name)
	}
	_, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name: name, Subjects: subjects, Storage: jetstream.FileStorage, Replicas: 1,
		MaxAge: 7 * 24 * time.Hour, Duplicates: 2 * time.Minute,
	})
	if err != nil {
		return fmt.Errorf("stream %s: %w", name, err)
	}
	return nil
}
