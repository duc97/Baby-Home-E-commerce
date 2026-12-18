package natsjs_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs/natstest"
)

func setup(t *testing.T) (context.Context, jetstream.JetStream) {
	t.Helper()
	url := natstest.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	js, closeConn, err := natsjs.Connect(url, "test", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeConn)
	if err := natsjs.EnsureStream(ctx, js, "USERS"); err != nil {
		t.Fatal(err)
	}
	return ctx, js
}

// A durable consumer that is not running when 100 events are published still gets all 100.
func TestADurableConsumerGetsEveryEventPublishedWhileItWasStopped(t *testing.T) {
	ctx, js := setup(t)
	cons, err := js.CreateOrUpdateConsumer(ctx, "USERS", jetstream.ConsumerConfig{Durable: "t-all", AckPolicy: jetstream.AckExplicitPolicy})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 100 {
		if _, err := js.PublishMsg(ctx, &nats.Msg{Subject: "user.deleted", Data: []byte("x"), Header: nats.Header{nats.MsgIdHdr: {fmt.Sprint(i)}}}); err != nil {
			t.Fatal(err)
		}
	}
	var got atomic.Int32
	cc, err := cons.Consume(func(m jetstream.Msg) { got.Add(1); _ = m.Ack() })
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Stop()
	for got.Load() < 100 && ctx.Err() == nil {
		time.Sleep(20 * time.Millisecond)
	}
	if n := got.Load(); n != 100 {
		t.Fatalf("got %d events, want 100", n)
	}
}

// The same Nats-Msg-Id published twice inside the window is stored once.
func TestARepeatedMessageIDIsStoredOnce(t *testing.T) {
	ctx, js := setup(t)
	msg := &nats.Msg{Subject: "user.deleted", Data: []byte("x"), Header: nats.Header{nats.MsgIdHdr: {"same"}}}
	for range 2 {
		if _, err := js.PublishMsg(ctx, msg); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := js.Stream(ctx, "USERS")
	info, err := s.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.State.Msgs != 1 {
		t.Fatalf("stream holds %d messages, want 1", info.State.Msgs)
	}
}

func TestEnsureStreamRefusesAnUnknownName(t *testing.T) {
	ctx, js := setup(t)
	if err := natsjs.EnsureStream(ctx, js, "NOPE"); err == nil {
		t.Fatal("want an error")
	}
}

func TestEnsureStreamUsesTheConfiguredReplicaCount(t *testing.T) {
	ctx, js := setup(t)
	t.Setenv("NATS_STREAM_REPLICAS", "many")
	if err := natsjs.EnsureStream(ctx, js, "CARTS"); err == nil {
		t.Fatal("a replica count that is not a number was accepted")
	}
	t.Setenv("NATS_STREAM_REPLICAS", "3") // one test server: NATS itself must refuse R3, which shows the count reached it
	if err := natsjs.EnsureStream(ctx, js, "CARTS"); err == nil {
		t.Fatal("3 replicas on a single server was accepted: the count was not sent")
	}
	t.Setenv("NATS_STREAM_REPLICAS", "1")
	if err := natsjs.EnsureStream(ctx, js, "CARTS"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NATS_STREAM_REPLICAS", "") // unset: the existing stream keeps its count
	if err := natsjs.EnsureStream(ctx, js, "CARTS"); err != nil {
		t.Fatal(err)
	}
	s, err := js.Stream(ctx, "CARTS")
	if err != nil || s.CachedInfo().Config.Replicas != 1 {
		t.Fatalf("stream after an unset count: %v, %v", s, err)
	}
}
