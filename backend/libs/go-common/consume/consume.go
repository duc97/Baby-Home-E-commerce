// Package consume runs a durable JetStream consumer whose effect happens at most once per event
// (docs/backend-plan.html §5.3-5.4): the event id goes into processed_events in the same transaction
// as the handler's writes, so a redelivery finds it and only acknowledges. Events are processed one
// at a time and a handler must not rely on their order: when the state is not ready for an event
// it returns RetryAfter and the event comes back later.
package consume

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
)

// Handler applies one event inside tx; the transaction commits only if it returns nil.
type Handler func(ctx context.Context, tx pgx.Tx, msg jetstream.Msg) error

// RetryAfter makes the handler's error mean "not yet": the event is redelivered after d and nothing
// counts against MaxAttempts. Use it when an event arrives before the state it needs. The consumer
// handles one event at a time, so every event behind it waits for d as well: keep d short, or
// know that the consumer's events become due in the order they arrive.
func RetryAfter(d time.Duration) error { return retryAfter(d) }

type retryAfter time.Duration

func (r retryAfter) Error() string { return fmt.Sprintf("not ready, retry in %s", time.Duration(r)) }

// Spec is one consumer.
type Spec struct {
	Stream   string
	Durable  string   // <service>-<purpose>, also the consumer column of processed_events
	Subjects []string // the event types it takes
	Handler  Handler
	// MaxAttempts is how many failed attempts an event gets before it is parked in failed_events
	// and acknowledged (JetStream has no dead-letter queue); 10 when zero. The count is kept in
	// memory, so a restart gives the event more tries and never fewer: nothing is lost.
	MaxAttempts int
}

const (
	maxBackoff   = 5 * time.Minute
	processedFor = "14 days"
)

// Run consumes until ctx ends. Every failure is logged and retried, so NATS being down only delays events.
func Run(ctx context.Context, js jetstream.JetStream, pool *pgxpool.Pool, s Spec, logger *slog.Logger) {
	if s.MaxAttempts == 0 {
		s.MaxAttempts = 10
	}
	c := &consumer{Spec: s, pool: pool, logger: logger, attempts: map[uuid.UUID]int{}}
	go c.cleanup(ctx)
	for ctx.Err() == nil {
		if err := c.consume(ctx, js); err != nil && ctx.Err() == nil {
			logger.Error("consumer stopped", "consumer", s.Durable, "error", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}

type consumer struct {
	Spec
	pool     *pgxpool.Pool
	logger   *slog.Logger
	attempts map[uuid.UUID]int // failed attempts of the events being retried; one goroutine, no lock
}

func (c *consumer) consume(ctx context.Context, js jetstream.JetStream) error {
	if err := natsjs.EnsureStream(ctx, js, c.Stream); err != nil {
		return err
	}
	cons, err := js.CreateOrUpdateConsumer(ctx, c.Stream, jetstream.ConsumerConfig{
		Durable: c.Durable, FilterSubjects: c.Subjects, AckPolicy: jetstream.AckExplicitPolicy,
		AckWait: 30 * time.Second, MaxAckPending: 1, MaxDeliver: -1, // the code decides when to give up, so a crash never drops an event
	})
	if err != nil {
		return err
	}
	it, err := cons.Messages(jetstream.PullMaxMessages(1))
	if err != nil {
		return err
	}
	go func() { <-ctx.Done(); it.Stop() }()
	defer it.Stop()
	for {
		msg, err := it.Next()
		if errors.Is(err, jetstream.ErrMsgIteratorClosed) {
			return nil
		}
		if err != nil {
			return err
		}
		c.handle(ctx, msg)
	}
}

func (c *consumer) handle(ctx context.Context, msg jetstream.Msg) {
	// The span is a child of the one that wrote the outbox row. NATS header names are case-sensitive and the relay writes them lowercase.
	h := msg.Headers()
	ctx = otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier{"traceparent": h.Get("traceparent"), "tracestate": h.Get("tracestate")})
	if id := h.Get("request_id"); logging.ValidRequestID(id) {
		ctx = logging.WithRequestID(ctx, id)
	}
	ctx, span := otel.Tracer("go-common/consume").Start(ctx, c.Durable, trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(attribute.String("messaging.destination.name", msg.Subject())))
	defer span.End()
	id, err := uuid.Parse(msg.Headers().Get(nats.MsgIdHdr))
	if err != nil { // not an outbox event: nothing can make it right
		c.park(ctx, msg, uuid.New(), fmt.Errorf("no valid Nats-Msg-Id: %w", err))
		return
	}
	err = pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		done, err := tx.Exec(ctx, `INSERT INTO processed_events (consumer, event_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, c.Durable, id)
		if err != nil || done.RowsAffected() == 0 { // 0: handled before, only the ack was lost
			return err
		}
		return c.Handler(ctx, tx, msg)
	})
	if ctx.Err() != nil { // shutting down: the transaction rolled back, the event comes back after the restart
		return
	}
	var wait retryAfter
	switch {
	case err == nil:
		delete(c.attempts, id)
		_ = msg.Ack()
	case errors.As(err, &wait):
		_ = msg.NakWithDelay(time.Duration(wait))
	default:
		span.SetStatus(codes.Error, "handler failed")
		c.attempts[id]++
		n := c.attempts[id]
		c.logger.Warn("event failed", "consumer", c.Durable, "event_id", id, "attempt", n, "error", err)
		if n >= c.MaxAttempts {
			c.park(ctx, msg, id, err)
			return
		}
		_ = msg.NakWithDelay(min(time.Second<<min(n, 10), maxBackoff))
	}
}

// park records an event that cannot be processed in failed_events and acknowledges it, so the
// events behind it go on. If the insert fails the event is simply tried again.
func (c *consumer) park(ctx context.Context, msg jetstream.Msg, id uuid.UUID, cause error) {
	_, err := c.pool.Exec(ctx, `INSERT INTO failed_events (id, consumer, event_id, event_type, payload, last_error, attempts)
		VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (consumer, event_id) DO NOTHING`,
		uuid.New(), c.Durable, id, msg.Subject(), msg.Data(), cause.Error(), max(c.attempts[id], 1))
	if err != nil {
		c.logger.Error("cannot record a failed event", "consumer", c.Durable, "event_id", id, "error", err)
		_ = msg.NakWithDelay(maxBackoff)
		return
	}
	c.logger.Error("event parked in failed_events", "consumer", c.Durable, "event_id", id, "subject", msg.Subject(), "error", cause)
	delete(c.attempts, id)
	_ = msg.Ack()
}

// cleanup drops the processed ids old enough that a redelivery is no longer possible: the stream keeps events 7 days.
func (c *consumer) cleanup(ctx context.Context) {
	for {
		if _, err := c.pool.Exec(ctx, `DELETE FROM processed_events WHERE consumer = $1 AND processed_at < now() - interval '`+processedFor+`'`, c.Durable); err != nil && ctx.Err() == nil {
			c.logger.Warn("processed_events cleanup failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}
