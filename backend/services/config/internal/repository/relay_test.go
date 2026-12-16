package repository_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs/natstest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	configchangedv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/config/v1"
)

// A write reaches JetStream as config.changed with the scope and the version and nothing else: a device that missed it
// gets the same answer from its next reconcile.
func TestAWriteReachesJetStreamAsAVersionOnlyEvent(t *testing.T) {
	f := newFx(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	js, closeNATS, err := natsjs.Connect(natstest.Start(t), "config-test", slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		(&outbox.Relay{Pool: f.pool, JS: js, Streams: []string{"CONFIG"}, Logger: slog.Default(), Interval: 50 * time.Millisecond}).Run(ctx)
	}()
	defer func() { cancel(); <-done; closeNATS() }() // the relay stops before NATS drains and before the pool closes

	if _, err := f.repo.Put(ctx, uuid.New(), put("site-a", 0, `{"fps":15}`)); err != nil {
		t.Fatal(err)
	}
	var cons jetstream.Consumer
	for cons == nil { // the relay creates the stream on its first turn
		if cons, err = js.OrderedConsumer(ctx, "CONFIG", jetstream.OrderedConsumerConfig{FilterSubjects: []string{"config.changed"}}); err != nil {
			select {
			case <-ctx.Done():
				t.Fatal(err)
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	msg, err := cons.Next(jetstream.FetchMaxWait(20 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	var ev configchangedv1.ConfigChanged
	if err := proto.Unmarshal(msg.Data(), &ev); err != nil {
		t.Fatal(err)
	}
	if ev.GetScopeId() != "site-a" || ev.GetVersion() != 1 || ev.GetSchemaVersion() != 1 {
		t.Errorf("event %v", &ev)
	}
}
