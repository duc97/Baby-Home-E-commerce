package outbox_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
)

// The table as docs/database-design.html §1.1 has it.
const ddl = `CREATE TABLE outbox (
  id uuid PRIMARY KEY, aggregate_type text NOT NULL, aggregate_id uuid NOT NULL, event_type text NOT NULL,
  payload bytea NOT NULL, headers jsonb NOT NULL DEFAULT '{}', created_at timestamptz NOT NULL DEFAULT now(), sent_at timestamptz)`

// dsn starts a Postgres with the outbox table and returns its connection string.
func dsn(t *testing.T) string {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	c, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.BasicWaitStrategies())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	url, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	db, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close(ctx) }()
	if _, err := db.Exec(ctx, ddl); err != nil {
		t.Fatal(err)
	}
	return url
}

func conn(t *testing.T) *pgx.Conn {
	t.Helper()
	db, err := pgx.Connect(context.Background(), dsn(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	return db
}

func TestAppend(t *testing.T) {
	db := conn(t)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	tid, _ := trace.TraceIDFromHex("0af7651916cd43dd8448eb211c80319c")
	sid, _ := trace.SpanIDFromHex("b7ad6b7169203331")
	ctx := trace.ContextWithSpanContext(logging.WithRequestID(context.Background(), "req-1"),
		trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid, TraceFlags: trace.FlagsSampled}))
	id, _ := uuid.NewV7()
	user := uuid.NewString()
	msg := &eventsv1.ConsentChanged{EventId: id.String(), UserId: user, Purpose: eventsv1.ConsentPurpose_CONSENT_PURPOSE_MARKETING, Granted: true, PolicyVersion: "2026-09-01"}

	if err := outbox.Append(ctx, db, "user", user, "consent.changed", msg); err != nil {
		t.Fatal(err)
	}
	var (
		gotID, aggID, typ string
		payload           []byte
		headers           []byte
		sent              *string
	)
	if err := db.QueryRow(ctx, `SELECT id::text, aggregate_id::text, event_type, payload, headers, sent_at::text FROM outbox`).Scan(&gotID, &aggID, &typ, &payload, &headers, &sent); err != nil {
		t.Fatal(err)
	}
	var back eventsv1.ConsentChanged
	if err := proto.Unmarshal(payload, &back); err != nil {
		t.Fatal(err)
	}
	if gotID != id.String() || back.GetEventId() != gotID || aggID != user || typ != "consent.changed" || sent != nil || !proto.Equal(&back, msg) {
		t.Errorf("row = %s %s %s sent=%v payload=%v", gotID, aggID, typ, sent, &back)
	}
	var h map[string]string
	if err := json.Unmarshal(headers, &h); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"proto": "events.user.v1.ConsentChanged", "request_id": "req-1", "traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"}
	if len(h) != len(want) || h["proto"] != want["proto"] || h["request_id"] != want["request_id"] || h["traceparent"] != want["traceparent"] {
		t.Errorf("headers = %v, want %v", h, want)
	}

	// Without a request or a sampled trace only the type is there, a valid but unsampled span included.
	id2, _ := uuid.NewV7()
	unsampled := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid}))
	if err := outbox.Append(unsampled, db, "user", user, "consent.changed", &eventsv1.ConsentChanged{EventId: id2.String()}); err != nil {
		t.Fatal(err)
	}
	var h2 string
	if err := db.QueryRow(context.Background(), `SELECT headers::text FROM outbox WHERE id = $1`, id2).Scan(&h2); err != nil || strings.Contains(h2, "request_id") || strings.Contains(h2, "traceparent") {
		t.Errorf("headers = %q, %v", h2, err)
	}
}

func TestAppendRefusesWhatIsNotAnEventAndRollsBackWithItsTransaction(t *testing.T) {
	db := conn(t)
	ctx := context.Background()
	user := uuid.NewString()
	if err := outbox.Append(ctx, db, "user", user, "consent.changed", &eventsv1.ConsentChanged{EventId: "not-a-uuid"}); err == nil {
		t.Error("a message without a UUID event_id was appended")
	}
	id, _ := uuid.NewV7()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := outbox.Append(ctx, tx, "user", user, "consent.changed", &eventsv1.ConsentChanged{EventId: id.String()}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM outbox`).Scan(&n); err != nil || n != 0 {
		t.Errorf("rows = %d, %v; the row outlived its transaction", n, err)
	}
}
