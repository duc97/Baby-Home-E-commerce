package consume_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/consume"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs/natstest"
)

// The tables as docs/database-design.html §1.1 has them, and one the handlers write to.
const ddl = `
CREATE TABLE processed_events (consumer text NOT NULL, event_id uuid NOT NULL, processed_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (consumer, event_id));
CREATE TABLE failed_events (id uuid PRIMARY KEY, consumer text NOT NULL, event_id uuid NOT NULL, event_type text NOT NULL, payload bytea NOT NULL,
  last_error text NOT NULL, attempts int NOT NULL, failed_at timestamptz NOT NULL DEFAULT now(), resolved_at timestamptz, UNIQUE (consumer, event_id));
CREATE TABLE effects (event_id uuid NOT NULL)`

type env struct {
	ctx  context.Context
	pool *pgxpool.Pool
	js   jetstream.JetStream
}

func setup(t *testing.T) env {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	c, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.BasicWaitStrategies())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	url, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, ddl); err != nil {
		t.Fatal(err)
	}
	js, closeConn, err := natsjs.Connect(natstest.Start(t), "test", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeConn)
	if err := natsjs.EnsureStream(ctx, js, "USERS"); err != nil {
		t.Fatal(err)
	}
	return env{ctx, pool, js}
}

func (e env) run(t *testing.T, s consume.Spec) {
	t.Helper()
	s.Stream, s.Durable, s.Subjects = "USERS", "test-consumer", []string{"user.deleted"}
	ctx, cancel := context.WithCancel(e.ctx)
	t.Cleanup(cancel)
	go consume.Run(ctx, e.js, e.pool, s, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// shortWindow narrows the stream's dedup window, so that a repeat can reach the consumer as one arriving late does. The
// consumer sets the stream up when it starts, so this comes after it.
func (e env) shortWindow(t *testing.T) {
	t.Helper()
	eventually(t, "the consumer", func() bool { _, err := e.js.Consumer(e.ctx, "USERS", "test-consumer"); return err == nil })
	s, _ := e.js.Stream(e.ctx, "USERS")
	cfg := s.CachedInfo().Config
	cfg.Duplicates = 100 * time.Millisecond
	if _, err := e.js.UpdateStream(e.ctx, cfg); err != nil {
		t.Fatal(err)
	}
}

func (e env) publish(t *testing.T, id uuid.UUID) {
	t.Helper()
	m := &nats.Msg{Subject: "user.deleted", Data: []byte("x"), Header: nats.Header{}}
	if id != uuid.Nil {
		m.Header.Set(nats.MsgIdHdr, id.String())
	}
	if _, err := e.js.PublishMsg(e.ctx, m); err != nil {
		t.Fatal(err)
	}
}

func (e env) count(t *testing.T, sql string) (n int) {
	t.Helper()
	if err := e.pool.QueryRow(e.ctx, sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// effect is a handler whose write is the row in effects.
func effect(_ context.Context, tx pgx.Tx, msg jetstream.Msg) error {
	_, err := tx.Exec(context.Background(), `INSERT INTO effects VALUES ($1)`, msg.Headers().Get(nats.MsgIdHdr))
	return err
}

func TestAnEventPublishedThreeTimesHasItsEffectOnce(t *testing.T) {
	e := setup(t)
	id := uuid.New()
	e.run(t, consume.Spec{Handler: effect})
	e.shortWindow(t)
	for range 3 {
		e.publish(t, id)
		time.Sleep(300 * time.Millisecond) // past the stream's dedup window: the consumer sees every repeat
	}
	e.publish(t, uuid.New()) // behind the repeats: once it is done they have been seen
	eventually(t, "both events handled", func() bool { return e.count(t, `SELECT count(*) FROM processed_events`) == 2 })
	time.Sleep(500 * time.Millisecond)
	if n := e.count(t, `SELECT count(*) FROM effects`); n != 2 {
		t.Fatalf("%d effects, want 2 (one per distinct event)", n)
	}
}

// What the handler wrote and the processed id commit together: a failure leaves neither, and the retry applies the event once.
func TestAFailedAttemptLeavesNothingBehind(t *testing.T) {
	e := setup(t)
	var calls atomic.Int32
	e.run(t, consume.Spec{Handler: func(ctx context.Context, tx pgx.Tx, msg jetstream.Msg) error {
		if err := effect(ctx, tx, msg); err != nil {
			return err
		}
		if calls.Add(1) == 1 {
			return errors.New("boom")
		}
		return nil
	}})
	e.publish(t, uuid.New())
	eventually(t, "the retry", func() bool { return e.count(t, `SELECT count(*) FROM processed_events`) == 1 })
	if n := e.count(t, `SELECT count(*) FROM effects`); n != 1 || calls.Load() != 2 {
		t.Fatalf("%d effects after %d calls, want 1 after 2", n, calls.Load())
	}
}

// A handler that is never ready is retried without limit; only errors count toward MaxAttempts.
func TestRetryAfterDoesNotCountAsAFailure(t *testing.T) {
	e := setup(t)
	var calls atomic.Int32
	e.run(t, consume.Spec{MaxAttempts: 1, Handler: func(ctx context.Context, tx pgx.Tx, msg jetstream.Msg) error {
		if calls.Add(1) < 4 {
			return consume.RetryAfter(100 * time.Millisecond)
		}
		return effect(ctx, tx, msg)
	}})
	e.publish(t, uuid.New())
	eventually(t, "the event handled", func() bool { return e.count(t, `SELECT count(*) FROM effects`) == 1 })
	if n := e.count(t, `SELECT count(*) FROM failed_events`); n != 0 {
		t.Fatalf("%d parked events, want none", n)
	}
}

func TestAnEventThatAlwaysFailsIsParkedAndTheNextOneIsHandled(t *testing.T) {
	e := setup(t)
	bad := uuid.New()
	e.run(t, consume.Spec{MaxAttempts: 3, Handler: func(ctx context.Context, tx pgx.Tx, msg jetstream.Msg) error {
		if msg.Headers().Get(nats.MsgIdHdr) == bad.String() {
			return errors.New("always")
		}
		return effect(ctx, tx, msg)
	}})
	e.publish(t, bad)
	time.Sleep(200 * time.Millisecond)
	e.publish(t, uuid.New())
	eventually(t, "the event parked", func() bool {
		return e.count(t, `SELECT count(*) FROM failed_events WHERE attempts = 3 AND resolved_at IS NULL`) == 1
	})
	eventually(t, "the next event handled", func() bool { return e.count(t, `SELECT count(*) FROM effects`) == 1 })
	if n := e.count(t, `SELECT count(*) FROM processed_events`); n != 1 {
		t.Fatalf("%d processed ids, want only the good event's", n)
	}
}

func TestAMessageWithoutAnIDIsParkedAtOnce(t *testing.T) {
	e := setup(t)
	e.run(t, consume.Spec{Handler: effect})
	e.publish(t, uuid.Nil)
	eventually(t, "the message parked", func() bool { return e.count(t, `SELECT count(*) FROM failed_events`) == 1 })
}

// The relay writes the trace headers in lowercase and NATS header names are case-sensitive: the consumer's span must still be a child of
// the span that wrote the outbox row, and the handler must run inside it.
func TestTheConsumerSpanIsAChildOfTheSpanThatWroteTheEvent(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })

	producer, span := otel.Tracer("test").Start(context.Background(), "writer")
	headers := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(producer, headers)
	span.End()

	e := setup(t)
	var inHandler atomic.Bool
	e.run(t, consume.Spec{Handler: func(ctx context.Context, tx pgx.Tx, msg jetstream.Msg) error {
		inHandler.Store(trace.SpanContextFromContext(ctx).TraceID() == span.SpanContext().TraceID())
		return effect(ctx, tx, msg)
	}})
	m := &nats.Msg{Subject: "user.deleted", Data: []byte("x"), Header: nats.Header{}}
	m.Header.Set(nats.MsgIdHdr, uuid.NewString())
	m.Header.Set("traceparent", headers["traceparent"])
	if _, err := e.js.PublishMsg(e.ctx, m); err != nil {
		t.Fatal(err)
	}
	var got sdktrace.ReadOnlySpan // testcontainers records spans of its own into the same provider: pick ours by name
	eventually(t, "the consumer span", func() bool {
		for _, s := range rec.Ended() {
			if s.Name() == "test-consumer" {
				got = s
			}
		}
		return got != nil
	})
	if got == nil || got.Parent().SpanID() != span.SpanContext().SpanID() || got.SpanKind() != trace.SpanKindConsumer || !inHandler.Load() {
		t.Errorf("consumer span = %v, handler inside the trace = %v", got, inHandler.Load())
	}
}
