package pipeline_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/kafka"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/kafka/kafkatest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs/natstest"
	analyticsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/analytics/v1"
	cartv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/cart/v1"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/tracking/internal/consent"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/tracking/internal/pipeline"
)

// rig is tracking as main wires it, on a real NATS and a real Kafka: the consent table is read from user-consent.v1 and the
// three consumers run.
type rig struct {
	t       *testing.T
	ctx     context.Context
	js      jetstream.JetStream
	brokers []string
	table   *consent.Table
	p       *pipeline.Processor
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	t.Cleanup(cancel)
	brokers := kafkatest.Start(t)
	js, closeNATS, err := natsjs.Connect(natstest.Start(t), "test", quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeNATS)
	producer, err := kafka.NewClient(brokers, kgo.RecordDeliveryTimeout(20*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(producer.Close)
	if err := kafka.EnsureTopics(ctx, producer, 1, pipeline.TopicCommerce, pipeline.TopicConsent, pipeline.TopicPrivacy, pipeline.TopicDLQ); err != nil {
		t.Fatal(err)
	}
	tail, err := kafka.NewClient(brokers, kgo.ConsumeTopics(pipeline.TopicConsent), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tail.Close)
	r := &rig{t: t, ctx: ctx, js: js, brokers: brokers, table: consent.NewTable()}
	r.p = &pipeline.Processor{Producer: producer, Consents: r.table, Key: bytes.Repeat([]byte{7}, pipeline.MinKeyBytes), ProduceTimeout: 20 * time.Second, Now: time.Now, Logger: quiet}
	ready := make(chan struct{})
	go func() { _ = r.table.Load(ctx, tail, pipeline.TopicConsent, func() { close(ready) }) }()
	select {
	case <-ready:
	case <-time.After(30 * time.Second):
		t.Fatal("the consent table never became ready")
	}
	for _, s := range []pipeline.Spec{
		{Stream: "ORDERS", Durable: "tracking-orders", Subjects: []string{"order.confirmed", "order.cancelled", "order.delivered", "order.returned"}},
		{Stream: "CARTS", Durable: "tracking-carts", Subjects: []string{"cart.wishlist_changed"}},
		{Stream: "USERS", Durable: "tracking-users", Subjects: []string{"consent.changed", "user.deleted"}},
	} {
		go pipeline.Run(ctx, js, s, r.p)
	}
	return r
}

func (r *rig) publish(subject string, m proto.Message) {
	r.t.Helper()
	data, err := proto.Marshal(m)
	if err != nil {
		r.t.Fatal(err)
	}
	r.publishRaw(subject, data)
}

func (r *rig) publishRaw(subject string, data []byte) {
	r.t.Helper()
	if _, err := r.js.PublishMsg(r.ctx, &nats.Msg{Subject: subject, Data: data, Header: nats.Header{nats.MsgIdHdr: {uuid.NewString()}}}); err != nil {
		r.t.Fatal(err)
	}
}

// grant publishes the user's answer to PERSONALIZATION as of `at` and waits until the table, which reads it back from Kafka, has it.
func (r *rig) answer(user string, granted bool, at time.Time) {
	r.t.Helper()
	r.publish("consent.changed", &userv1.ConsentChanged{EventId: uuid.NewString(), OccurredAt: timestamppb.New(at), UserId: user,
		Purpose: userv1.ConsentPurpose_CONSENT_PURPOSE_PERSONALIZATION, Granted: granted})
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if r.table.Allows(r.p.Pseudonym(user), "PERSONALIZATION", time.Now()) == granted {
			return
		}
		if time.Now().After(end) {
			r.t.Fatalf("the table never saw granted=%v", granted)
		}
	}
}

// read returns n records of the topic, from its start, or fails after a while.
func (r *rig) read(topic string, n int) []*kgo.Record {
	r.t.Helper()
	cl, err := kafka.NewClient(r.brokers, kgo.ConsumeTopics(topic), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		r.t.Fatal(err)
	}
	defer cl.Close()
	var out []*kgo.Record
	ctx, cancel := context.WithTimeout(r.ctx, 40*time.Second)
	defer cancel()
	for len(out) < n {
		f := cl.PollFetches(ctx)
		if ctx.Err() != nil {
			r.t.Fatalf("%s: %d records, want %d", topic, len(out), n)
		}
		f.EachRecord(func(rec *kgo.Record) { out = append(out, rec) })
	}
	return out
}

func commerce(t *testing.T, recs []*kgo.Record) (out []*analyticsv1.CommerceEvent) {
	t.Helper()
	for _, rec := range recs {
		ev := &analyticsv1.CommerceEvent{}
		if err := proto.Unmarshal(rec.Value, ev); err != nil {
			t.Fatal(err)
		}
		out = append(out, ev)
	}
	return out
}

func TestOrderAndWishlistEventsReachKafkaWithTheirOwnIDsAndNoRealUserID(t *testing.T) {
	r := newRig(t)
	user, other := uuid.NewString(), uuid.NewString()
	hourAgo := time.Now().Add(-time.Hour)
	r.answer(user, true, hourAgo.Add(-time.Hour))

	product, sku, orderID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	confirmedID, addID, removeID, deliveredID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	r.publish("order.confirmed", &orderv1.OrderConfirmed{EventId: confirmedID, OccurredAt: timestamppb.New(hourAgo), OrderId: orderID, UserId: user,
		Lines: []*orderv1.OrderLine{{ProductId: product, SkuId: sku, Quantity: 3, UnitPriceVnd: 1000, LineTotalVnd: 2900, IsFlashSale: true}}})
	r.publish("cart.wishlist_changed", &cartv1.WishlistChanged{EventId: addID, OccurredAt: timestamppb.New(hourAgo), UserId: user, ProductId: product, Action: cartv1.WishlistAction_WISHLIST_ACTION_ADDED})
	r.publish("cart.wishlist_changed", &cartv1.WishlistChanged{EventId: removeID, OccurredAt: timestamppb.New(hourAgo), UserId: user, ProductId: product, Action: cartv1.WishlistAction_WISHLIST_ACTION_REMOVED})
	r.publish("order.delivered", &orderv1.OrderDelivered{EventId: deliveredID, OccurredAt: timestamppb.New(hourAgo), OrderId: orderID, UserId: user})
	// Someone who never agreed, and one whose account is gone: nothing of them may appear.
	r.publish("order.cancelled", &orderv1.OrderCancelled{EventId: uuid.NewString(), OccurredAt: timestamppb.New(hourAgo), OrderId: uuid.NewString(), UserId: other})
	r.publish("order.cancelled", &orderv1.OrderCancelled{EventId: uuid.NewString(), OccurredAt: timestamppb.New(hourAgo), OrderId: uuid.NewString()})

	recs := r.read(pipeline.TopicCommerce, 4)
	got := commerce(t, recs)
	byID := map[string]*analyticsv1.CommerceEvent{}
	for _, ev := range got {
		byID[ev.EventId] = ev
	}
	for id, typ := range map[string]string{confirmedID: "order_confirmed", addID: "wishlist_add", removeID: "wishlist_remove", deliveredID: "order_delivered"} {
		if byID[id] == nil || byID[id].EventType != typ {
			t.Errorf("event %s: %v, want %s", id, byID[id], typ)
		}
	}
	if l := byID[confirmedID].GetOrderConfirmed().GetLines(); len(l) != 1 || l[0].GetQuantity() != 3 || l[0].GetLineTotalVnd() != 2900 || !l[0].GetIsFlashSale() || l[0].GetProductId() != product {
		t.Errorf("lines = %v", l)
	}
	if byID[addID].GetWishlistAdd().GetProductId() != product || byID[removeID].GetWishlistRemove().GetProductId() != product {
		t.Error("wishlist events do not name the product")
	}
	code := r.p.Pseudonym(user)
	for i, rec := range recs {
		if string(rec.Key) != code || got[i].UserId != code || got[i].ReceivedAt == nil {
			t.Errorf("record %d: key %q user %q, want %q", i, rec.Key, got[i].UserId, code)
		}
		if bytes.Contains(rec.Value, []byte(user)) || bytes.Contains(rec.Key, []byte(user)) {
			t.Errorf("record %d holds the real user id", i)
		}
	}
	// A repeat from NATS writes a duplicate with the same event_id, which the reader drops.
	r.publish("order.delivered", &orderv1.OrderDelivered{EventId: deliveredID, OccurredAt: timestamppb.New(hourAgo), OrderId: orderID, UserId: user})
	n := 0
	for _, ev := range commerce(t, r.read(pipeline.TopicCommerce, 5)) {
		if ev.EventId == deliveredID {
			n++
		}
	}
	if n != 2 {
		t.Errorf("order_delivered written %d times, want 2 with one event_id", n)
	}
}

func TestConsentDecidesWhatIsWrittenAndIsPublishedForTheAISide(t *testing.T) {
	r := newRig(t)
	user, sentinelUser := uuid.NewString(), uuid.NewString()
	now := time.Now()
	r.answer(sentinelUser, true, now.Add(-3*time.Hour))
	r.answer(user, true, now.Add(-2*time.Hour))
	cancelled := func(who string, at time.Time) string {
		id := uuid.NewString()
		r.publish("order.cancelled", &orderv1.OrderCancelled{EventId: id, OccurredAt: timestamppb.New(at), OrderId: uuid.NewString(), UserId: who})
		return id
	}
	before := cancelled(user, now.Add(-3*time.Hour)) // before the grant: not covered by it
	kept := cancelled(user, now.Add(-90*time.Minute))
	r.answer(user, false, now.Add(-time.Hour)) // withdrawn
	after := cancelled(user, now.Add(-30*time.Minute))
	sentinel := cancelled(sentinelUser, now.Add(-30*time.Minute))

	ids := map[string]bool{}
	for _, ev := range commerce(t, r.read(pipeline.TopicCommerce, 2)) {
		ids[ev.EventId] = true
	}
	if !ids[sentinel] || !ids[kept] || ids[before] || ids[after] {
		t.Errorf("written %v; want the sentinel (%s) and the event under the grant (%s), not %s or %s", ids, sentinel, kept, before, after)
	}

	recs := r.read(pipeline.TopicConsent, 3) // two grants and the withdrawal, never the sign-up terms
	last := map[string]*analyticsv1.ConsentRecord{}
	for _, rec := range recs {
		c := &analyticsv1.ConsentRecord{}
		if err := proto.Unmarshal(rec.Value, c); err != nil {
			t.Fatal(err)
		}
		if string(rec.Key) != c.UserId+":"+c.Purpose || bytes.Contains(rec.Value, []byte(user)) {
			t.Errorf("consent record %q: %v", rec.Key, c)
		}
		last[c.UserId] = c
	}
	if c := last[r.p.Pseudonym(user)]; c == nil || c.Granted {
		t.Errorf("the withdrawal is not the last answer of the user: %v", c)
	}
}

func TestADeletedAccountAgreesToNothingAndTheAISideIsToldToo(t *testing.T) {
	r := newRig(t)
	user := uuid.NewString()
	now := time.Now()
	r.answer(user, true, now.Add(-2*time.Hour))
	r.publish("user.deleted", &userv1.UserDeleted{EventId: uuid.NewString(), OccurredAt: timestamppb.New(now.Add(-time.Hour)), UserId: user})

	privacy := r.read(pipeline.TopicPrivacy, 1)[0]
	d := &analyticsv1.AccountDeleted{}
	if err := proto.Unmarshal(privacy.Value, d); err != nil || d.UserId != r.p.Pseudonym(user) || bytes.Contains(privacy.Value, []byte(user)) {
		t.Fatalf("privacy record %v, %v", d, err)
	}
	for end := time.Now().Add(30 * time.Second); r.table.Allows(r.p.Pseudonym(user), "PERSONALIZATION", now); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the table still takes the deleted account as agreeing")
		}
	}
}

func TestAMessageThatCannotBeTranslatedWaitsInTheDeadLetterTopicAndDoesNotBlockTheOnesBehindIt(t *testing.T) {
	r := newRig(t)
	user := uuid.NewString()
	hourAgo := time.Now().Add(-time.Hour)
	r.answer(user, true, hourAgo.Add(-time.Hour))
	garbage := []byte("not a protobuf \xff\xff")
	r.publishRaw("order.confirmed", garbage)
	fine := uuid.NewString()
	r.publish("order.cancelled", &orderv1.OrderCancelled{EventId: fine, OccurredAt: timestamppb.New(hourAgo), OrderId: uuid.NewString(), UserId: user})

	if got := commerce(t, r.read(pipeline.TopicCommerce, 1)); got[0].EventId != fine {
		t.Errorf("the message behind the broken one: %v", got[0])
	}
	dead := r.read(pipeline.TopicDLQ, 1)[0]
	if !bytes.Equal(dead.Value, garbage) || header(dead, "subject") != "order.confirmed" || header(dead, "error") == "" {
		t.Errorf("dead letter %q subject %q error %q", dead.Value, header(dead, "subject"), header(dead, "error"))
	}

	// "Fixed": a record that translates now is written to its topic by the replay, once.
	repaired := uuid.NewString()
	good, _ := proto.Marshal(&orderv1.OrderDelivered{EventId: repaired, OccurredAt: timestamppb.New(hourAgo), OrderId: uuid.NewString(), UserId: user})
	producer, err := kafka.NewClient(r.brokers)
	if err != nil {
		t.Fatal(err)
	}
	defer producer.Close()
	if err := producer.ProduceSync(r.ctx, &kgo.Record{Topic: pipeline.TopicDLQ, Key: []byte("m"), Value: good, Headers: []kgo.RecordHeader{{Key: "subject", Value: []byte("order.delivered")}}}).FirstErr(); err != nil {
		t.Fatal(err)
	}
	replay := func() (int, int) {
		cl, err := kafka.NewClient(r.brokers, kgo.ConsumerGroup("tracking-replay"), kgo.ConsumeTopics(pipeline.TopicDLQ), kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll(),
			kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
		if err != nil {
			t.Fatal(err)
		}
		defer cl.Close()
		w, left, err := pipeline.Replay(r.ctx, cl, "tracking-replay", r.p)
		if err != nil {
			t.Fatal(err)
		}
		return w, left
	}
	if w, left := replay(); w != 1 || left != 1 {
		t.Errorf("replay wrote %d and left %d, want 1 and 1 (the garbage stays)", w, left)
	}
	n := 0
	for _, ev := range commerce(t, r.read(pipeline.TopicCommerce, 2)) {
		if ev.EventId == repaired {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the repaired event is in commerce-events.v1 %d times", n)
	}
	if w, left := replay(); w != 0 || left != 0 {
		t.Errorf("a second replay wrote %d and left %d: it must start where the first stopped", w, left)
	}
}

func header(rec *kgo.Record, key string) string {
	for _, h := range rec.Headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}
