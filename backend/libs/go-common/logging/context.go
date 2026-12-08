package logging

import (
	"context"

	"go.opentelemetry.io/otel/trace"
)

type ctxKey int

const requestIDKey ctxKey = iota

type ids struct {
	requestID, traceID, spanID string
}

// WithRequestID stores the request id that every log line of this request carries.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

// RequestID returns the request id, or "" outside a request.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// idsFrom reads the trace ids from the context's span, only when the trace is sampled: an id of a trace nobody kept
// would send the reader to a trace that does not exist (the request id still ties such lines together).
func idsFrom(ctx context.Context) ids {
	if ctx == nil {
		return ids{}
	}
	out := ids{requestID: RequestID(ctx)}
	if sc := trace.SpanContextFromContext(ctx); sc.IsSampled() {
		out.traceID, out.spanID = sc.TraceID().String(), sc.SpanID().String()
	}
	return out
}
