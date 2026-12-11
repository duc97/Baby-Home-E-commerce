package ingest_test

import (
	"context"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/kafka"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/kafka/kafkatest"
	analyticsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/analytics/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/tracking/internal/ingest"
)

func event(typ string) *analyticsv1.BehaviorEvent {
	return &analyticsv1.BehaviorEvent{EventId: "e", EventType: typ, AnonymousId: anon, ReceivedAt: timestamppb.New(time.Now())}
}

// downSink is a Sink whose Kafka is not there: nothing is ever confirmed, so the buffer only fills.
func downSink(t *testing.T, maxBuffered int) *ingest.Sink {
	t.Helper()
	cl, err := kafka.NewClient([]string{"127.0.0.1:1"}, kgo.MaxBufferedRecords(maxBuffered), kgo.RecordDeliveryTimeout(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return ingest.NewSink(cl, maxBuffered)
}

// Kafka gone: writing never blocks, and what does not fit is dropped and counted.
func TestSinkFailsOpenWhenKafkaIsDown(t *testing.T) {
	s := downSink(t, 10)
	before, kafkaBefore := counter(t, "tracking_behavior_dropped_total", "buffer_full"), counter(t, "tracking_behavior_dropped_total", "kafka")
	start := time.Now()
	for range 1000 {
		s.Write(event("add_to_cart"))
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("1000 writes took %v: a write waited for Kafka", d)
	}
	// Every write is answered, dropped now (buffer full) or failed after the delivery timeout (kafka): none is lost
	// uncounted, and no late answer lands in the next test's counts (the client calls back on its own goroutine).
	// How many are dropped at once varies: the client frees a slot whenever a dial fails, more often on a busy machine.
	full := func() int64 { return counter(t, "tracking_behavior_dropped_total", "buffer_full") - before }
	answered := func() int64 { return full() + counter(t, "tracking_behavior_dropped_total", "kafka") - kafkaBefore }
	for end := time.Now().Add(10 * time.Second); answered() < 1000 && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
	if got := answered(); got != 1000 || full() == 0 {
		t.Fatalf("%d of 1000 writes answered, %d dropped at once with room for 10", got, full())
	}
}

// Past half the buffer only product_impression is thinned; nothing else is touched until the buffer is full.
func TestSinkThinsImpressionsFirst(t *testing.T) {
	s := downSink(t, 10)
	for range 6 {
		s.Write(event("add_to_cart")) // 6 buffered: past the mark of 5
	}
	sampledBefore, fullBefore := counter(t, "tracking_behavior_sampled_out_total", ""), counter(t, "tracking_behavior_dropped_total", "buffer_full")
	for range 20 {
		s.Write(event("product_impression"))
	}
	if got := counter(t, "tracking_behavior_sampled_out_total", "") - sampledBefore; got != 18 {
		t.Fatalf("thinned %d of 20 impressions, want 18 (one in 10 kept)", got)
	}
	for range 2 {
		s.Write(event("search")) // 6 + 2 kept impressions + 2 = 10: still fits
	}
	if got := counter(t, "tracking_behavior_dropped_total", "buffer_full") - fullBefore; got != 0 {
		t.Fatalf("%d events dropped while the buffer had room", got)
	}
}

// The real thing: a batch through the handler lands in user-behavior.v1, keyed by anonymous_id.
func TestEndToEndToKafka(t *testing.T) {
	brokers := kafkatest.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cl, err := kafka.NewClient(brokers, kgo.MaxBufferedRecords(100), kgo.ProducerLinger(5*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	if err := kafka.EnsureTopics(ctx, cl, 1, ingest.Topic); err != nil {
		t.Fatal(err)
	}
	h := ingest.New(ingest.NewSink(cl, 100).Write, 500)
	h.Now = func() time.Time { return time.Now() }
	r := &rig{h: h}
	e := click()
	e["occurred_at"] = time.Now().Add(-time.Second).Format(time.RFC3339)
	if code := r.post(batchOf(true, e), ua); code != 202 {
		t.Fatalf("status %d", code)
	}
	reader, err := kafka.NewClient(brokers, kgo.ConsumeTopics(ingest.Topic), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	fetches := reader.PollFetches(ctx)
	if err := fetches.Err(); err != nil {
		t.Fatal(err)
	}
	recs := fetches.Records()
	if len(recs) != 1 || string(recs[0].Key) != anon {
		t.Fatalf("records %d, key %q", len(recs), recs[0].Key)
	}
	var got analyticsv1.BehaviorEvent
	if err := proto.Unmarshal(recs[0].Value, &got); err != nil || got.ProductId != "p1" || got.Position != 3 || got.ListId != "cat-1" || got.SampleOneIn != 0 {
		t.Fatalf("decoded %v err %v", &got, err)
	}
}
