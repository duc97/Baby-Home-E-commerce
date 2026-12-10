package pipeline_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs/natstest"
	cartv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/cart/v1"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/tracking/internal/pipeline"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// fakeKafka fails the first `fail` writes, then stores records.
type fakeKafka struct {
	mu    sync.Mutex
	fail  int
	calls int
	recs  []*kgo.Record
}

func (k *fakeKafka) ProduceSync(_ context.Context, rs ...*kgo.Record) kgo.ProduceResults {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.calls++
	if k.fail > 0 {
		k.fail--
		return kgo.ProduceResults{{Err: errors.New("broker down")}}
	}
	k.recs = append(k.recs, rs...)
	return kgo.ProduceResults{{}}
}

func (k *fakeKafka) topics() (out []string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, r := range k.recs {
		out = append(out, r.Topic)
	}
	return out
}

type fakeConsents struct{ allow, known, newer bool }

func (c fakeConsents) Allows(string, string, time.Time) bool { return c.allow }
func (c fakeConsents) Known(string, string) bool             { return c.known }
func (c fakeConsents) Newer(string, string, time.Time) bool  { return c.newer }

func processor(k *fakeKafka, c fakeConsents) *pipeline.Processor {
	return &pipeline.Processor{Producer: k, Consents: c, Key: make([]byte, pipeline.MinKeyBytes), ProduceTimeout: time.Second, Now: time.Now, Logger: quiet}
}

func order(t testing.TB, user string, at time.Time) []byte {
	t.Helper()
	b, err := proto.Marshal(&orderv1.OrderCancelled{EventId: uuid.NewString(), OccurredAt: timestamppb.New(at), OrderId: uuid.NewString(), UserId: user})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestWhatIsSkippedOrRetriedOrDeadLettered(t *testing.T) {
	ctx := context.Background()
	old := time.Now().Add(-time.Hour)
	user := uuid.NewString()

	t.Run("an event of a deleted account is skipped, not failed", func(t *testing.T) {
		k := &fakeKafka{}
		if err := processor(k, fakeConsents{allow: true}).Handle(ctx, "order.cancelled", "m", order(t, "", old)); err != nil || k.calls != 0 {
			t.Errorf("err %v, %d writes", err, k.calls)
		}
	})
	t.Run("no consent skips an old event", func(t *testing.T) {
		k := &fakeKafka{}
		if err := processor(k, fakeConsents{}).Handle(ctx, "order.cancelled", "m", order(t, user, old)); err != nil || k.calls != 0 {
			t.Errorf("err %v, %d writes", err, k.calls)
		}
	})
	t.Run("a withdrawal on record is final even for a recent event: it is skipped, not retried", func(t *testing.T) {
		k := &fakeKafka{}
		if err := processor(k, fakeConsents{known: true}).Handle(ctx, "order.cancelled", "m", order(t, user, time.Now())); err != nil || k.calls != 0 {
			t.Errorf("err %v, %d writes", err, k.calls)
		}
	})
	t.Run("no answer at all yet for a recent event is retried: it may be on its way", func(t *testing.T) {
		k := &fakeKafka{}
		err := processor(k, fakeConsents{}).Handle(ctx, "order.cancelled", "m", order(t, user, time.Now()))
		if err == nil || pipeline.IsPermanent(err) || k.calls != 0 {
			t.Errorf("err %v, %d writes", err, k.calls)
		}
	})
	t.Run("a dead Kafka is an error to retry, never a dead letter", func(t *testing.T) {
		k := &fakeKafka{fail: 1}
		err := processor(k, fakeConsents{allow: true}).Handle(ctx, "order.cancelled", "m", order(t, user, old))
		if err == nil || pipeline.IsPermanent(err) || len(k.recs) != 0 {
			t.Errorf("err %v, %d records", err, len(k.recs))
		}
	})
	t.Run("garbage and unknown subjects go to the dead-letter topic with their bytes; a failing dead-letter write is an error", func(t *testing.T) {
		for _, c := range []struct {
			subject string
			data    []byte
		}{{"order.confirmed", []byte("not a protobuf \xff\xff")}, {"order.shipped", order(t, user, old)}, {"order.cancelled", nil}, {"consent.changed", nil}} {
			k := &fakeKafka{}
			if err := processor(k, fakeConsents{allow: true}).Handle(ctx, c.subject, "m", c.data); err != nil {
				t.Fatalf("%s: %v", c.subject, err)
			}
			if got := k.topics(); len(got) != 1 || got[0] != pipeline.TopicDLQ || string(k.recs[0].Value) != string(c.data) {
				t.Errorf("%s: topics %v", c.subject, got)
			}
		}
		k := &fakeKafka{fail: 1}
		if err := processor(k, fakeConsents{allow: true}).Handle(ctx, "order.shipped", "m", []byte("x")); err == nil {
			t.Error("a dead-letter write that failed was reported as done")
		}
	})
	t.Run("a consent answer older than the one held is not written over it; the sign-up terms are not shared", func(t *testing.T) {
		k := &fakeKafka{}
		ev := func(p userv1.ConsentPurpose) []byte {
			b, _ := proto.Marshal(&userv1.ConsentChanged{EventId: uuid.NewString(), OccurredAt: timestamppb.New(old), UserId: user, Purpose: p, Granted: true})
			return b
		}
		if err := processor(k, fakeConsents{newer: true}).Handle(ctx, "consent.changed", "m", ev(userv1.ConsentPurpose_CONSENT_PURPOSE_PERSONALIZATION)); err != nil {
			t.Fatal(err)
		}
		if err := processor(k, fakeConsents{}).Handle(ctx, "consent.changed", "m", ev(userv1.ConsentPurpose_CONSENT_PURPOSE_TERMS)); err != nil {
			t.Fatal(err)
		}
		if k.calls != 0 {
			t.Errorf("%d writes, want none", k.calls)
		}
	})
}

// The message is acknowledged only after Kafka confirmed it: while Kafka fails, NATS keeps and redelivers it, and it is
// written exactly once when Kafka is back.
func TestAMessageIsAcknowledgedOnlyAfterKafkaConfirmedIt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	js, closeNATS, err := natsjs.Connect(natstest.Start(t), "test", quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer closeNATS()
	if err := natsjs.EnsureStream(ctx, js, "CARTS"); err != nil {
		t.Fatal(err)
	}
	k := &fakeKafka{fail: 2}
	go pipeline.Run(ctx, js, pipeline.Spec{Stream: "CARTS", Durable: "tracking-carts", Subjects: []string{"cart.wishlist_changed"}}, processor(k, fakeConsents{allow: true}))

	data, _ := proto.Marshal(&cartv1.WishlistChanged{EventId: uuid.NewString(), OccurredAt: timestamppb.New(time.Now().Add(-time.Hour)), UserId: uuid.NewString(),
		ProductId: uuid.NewString(), Action: cartv1.WishlistAction_WISHLIST_ACTION_ADDED})
	if _, err := js.PublishMsg(ctx, &nats.Msg{Subject: "cart.wishlist_changed", Data: data, Header: nats.Header{nats.MsgIdHdr: {uuid.NewString()}}}); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); len(k.topics()) == 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not written after %d tries", k.calls)
		}
	}
	time.Sleep(2 * time.Second) // an acknowledged message is not delivered again
	if got := k.topics(); len(got) != 1 || k.calls != 3 {
		t.Errorf("topics %v after %d writes, want one record after 3", got, k.calls)
	}
}
