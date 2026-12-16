package telemetry

import (
	"context"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

var counters sync.Map // name -> metric.Int64Counter

// Count adds one to the counter name, with string labels given as key, value pairs. Keep the values to a small fixed set
// (never a user id, a phone or a raw path): every distinct combination is a series. Before Start it goes nowhere.
func Count(ctx context.Context, name string, labels ...string) {
	c, ok := counters.Load(name)
	if !ok {
		n, _ := otel.Meter("nhabe").Int64Counter(name)
		c, _ = counters.LoadOrStore(name, n)
	}
	attrs := make([]attribute.KeyValue, 0, len(labels)/2)
	for i := 0; i+1 < len(labels); i += 2 {
		attrs = append(attrs, attribute.String(labels[i], labels[i+1]))
	}
	c.(metric.Int64Counter).Add(ctx, 1, metric.WithAttributes(attrs...))
}

// Gauge reports get() as the gauge name at every collection, with string labels as in Count. Register it once per series, at
// startup; before Start it goes nowhere.
func Gauge(name string, get func() int64, labels ...string) {
	attrs := make([]attribute.KeyValue, 0, len(labels)/2)
	for i := 0; i+1 < len(labels); i += 2 {
		attrs = append(attrs, attribute.String(labels[i], labels[i+1]))
	}
	_, _ = otel.Meter("nhabe").Int64ObservableGauge(name, metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
		o.Observe(get(), metric.WithAttributes(attrs...))
		return nil
	}))
}
