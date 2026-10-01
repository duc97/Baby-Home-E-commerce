package logging

import "context"

type ctxKey int

const (
	requestIDKey ctxKey = iota
	traceKey
)

type traceIDs struct {
	traceID, spanID string
}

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

// WithTrace stores the trace/span ids. OpenTelemetry (B10) will supply them; until then
// the fields are logged as empty strings.
func WithTrace(ctx context.Context, traceID, spanID string) context.Context {
	return context.WithValue(ctx, traceKey, traceIDs{traceID, spanID})
}

func idsFrom(ctx context.Context) ids {
	if ctx == nil {
		return ids{}
	}
	t, _ := ctx.Value(traceKey).(traceIDs)
	return ids{requestID: RequestID(ctx), traceID: t.traceID, spanID: t.spanID}
}
