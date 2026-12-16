// Package outbox writes the transactional outbox row (docs/backend-plan.html §5.4): the event is
// inserted in the same transaction as the change it announces, so neither exists without the other.
// Nothing here publishes: the relay (B6.2) reads the unsent rows. Rows carry ids and protobuf
// payloads only; a caller must keep personal data out of the message.
package outbox

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

// Execer is what Append needs of a transaction: pgx.Tx and the sqlc DBTX both have it.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Event is a message with an event_id: the row's id is that id, so a consumer sees the same one in
// the payload and in the Nats-Msg-Id the relay will set.
type Event interface {
	proto.Message
	GetEventId() string
}

// Append inserts one outbox row for msg, with the event id as the row id. The headers hold the
// request id and the W3C traceparent when ctx has them, and the full name of the message type.
func Append(ctx context.Context, db Execer, aggregateType, aggregateID, eventType string, msg Event) error {
	eventID, err := uuid.Parse(msg.GetEventId())
	if err != nil {
		return fmt.Errorf("%s has no valid event_id: %w", eventType, err)
	}
	payload, err := proto.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", eventType, err)
	}
	headers := map[string]string{"proto": string(msg.ProtoReflect().Descriptor().FullName())}
	if id := logging.RequestID(ctx); id != "" {
		headers["request_id"] = id
	}
	if trace.SpanContextFromContext(ctx).IsSampled() { // the propagator would also write an unsampled one (flags 00): a consumer span nobody keeps
		otel.GetTextMapPropagator().Inject(ctx, propagation.MapCarrier(headers))
	}
	h, err := json.Marshal(headers)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO outbox (id, aggregate_type, aggregate_id, event_type, payload, headers) VALUES ($1, $2, $3, $4, $5, $6)`,
		eventID, aggregateType, aggregateID, eventType, payload, h); err != nil {
		return fmt.Errorf("append %s to outbox: %w", eventType, err)
	}
	return nil
}
