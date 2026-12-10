package ingest

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/protobuf/proto"

	analyticsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/analytics/v1"
)

// SampleOneIn is how many product_impression events one kept event stands for while the buffer is past its high-water mark.
const SampleOneIn = 10

var (
	dropped   = must(meter.Int64Counter("tracking_behavior_dropped_total", metric.WithDescription("behavior events lost after being accepted, by reason (buffer_full, kafka, encode)")))
	sampled   = must(meter.Int64Counter("tracking_behavior_sampled_out_total", metric.WithDescription("product_impression events left out while the buffer was past its high-water mark")))
	writeTime = must(meter.Float64Histogram("tracking_behavior_write_seconds", metric.WithUnit("s"), metric.WithDescription("from receiving a batch to Kafka's confirmation")))
)

// Sink writes events to Kafka and never blocks: past half the buffer, product_impression (the most frequent and least valuable
// event) is thinned to one in SampleOneIn, the thinning recorded in the event; a full buffer, or a failed write, drops the event and
// counts it. Give it a client of its own, so a flood cannot hold up the order events' producer.
type Sink struct {
	cl     *kgo.Client
	high   int
	thin   atomic.Uint64
	buffer func() int // the records waiting for Kafka (the client's count; a test may stand in)
}

// NewSink is a Sink on cl, which must have been made with kgo.MaxBufferedRecords(maxBuffered).
func NewSink(cl *kgo.Client, maxBuffered int) *Sink {
	return &Sink{cl: cl, high: maxBuffered / 2, buffer: func() int { return int(cl.BufferedProduceRecords()) }}
}

// Write is a Handler's Write.
func (s *Sink) Write(ev *analyticsv1.BehaviorEvent) {
	if ev.EventType == "product_impression" && s.buffer() > s.high {
		if s.thin.Add(1)%SampleOneIn != 0 {
			count(sampled, 1, "overload")
			return
		}
		ev.SampleOneIn = SampleOneIn
	}
	value, err := proto.Marshal(ev)
	if err != nil {
		count(dropped, 1, "encode")
		return
	}
	received := ev.ReceivedAt.AsTime()
	s.cl.TryProduce(context.Background(), &kgo.Record{Topic: Topic, Key: []byte(ev.AnonymousId), Value: value}, func(_ *kgo.Record, err error) {
		switch {
		case errors.Is(err, kgo.ErrMaxBuffered):
			count(dropped, 1, "buffer_full")
		case err != nil:
			count(dropped, 1, "kafka")
		default:
			writeTime.Record(context.Background(), time.Since(received).Seconds(), metric.WithAttributes(attribute.String("topic", Topic)))
		}
	})
}
