package kafka_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/kafka"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/kafka/kafkatest"
)

// env is one broker shared by the subtests; each subtest has topics and groups of its own.
type env struct {
	t       *testing.T
	brokers []string
}

func (e env) client(opts ...kgo.Opt) *kgo.Client {
	e.t.Helper()
	cl, err := kafka.NewClient(e.brokers, opts...)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(cl.Close)
	return cl
}

func (e env) topic(partitions int32) string {
	e.t.Helper()
	name := "t-" + uuid.NewString()
	if _, err := kadm.NewClient(e.client()).CreateTopic(context.Background(), partitions, 1, nil, name); err != nil {
		e.t.Fatal(err)
	}
	return name
}

// produce sends the records in order and waits until every one is stored.
func (e env) produce(topic string, keys []string, values []int) {
	e.t.Helper()
	recs := make([]*kgo.Record, len(values))
	for i, v := range values {
		recs[i] = &kgo.Record{Topic: topic, Key: []byte(keys[i]), Value: []byte(strconv.Itoa(v))}
	}
	if err := e.client().ProduceSync(context.Background(), recs...).FirstErr(); err != nil {
		e.t.Fatal(err)
	}
}

func (e env) consumer(group, topic string) *kgo.Client {
	return e.client(kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic), kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll())
}

// read consumes with the group until n records came, then stops and leaves the group.
func (e env) read(group, topic string, n int) []*kgo.Record {
	e.t.Helper()
	cl := e.consumer(group, topic)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	var got []*kgo.Record
	err := kafka.Consume(ctx, cl, func(_ context.Context, recs []*kgo.Record) error {
		got = append(got, recs...)
		if len(got) >= n {
			cancel() // the batch is still committed: Consume commits it with a context of its own
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || len(got) < n {
		e.t.Fatalf("read %d of %d records: %v", len(got), n, err)
	}
	cl.Close()
	return got
}

func randomKeys(n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = uuid.NewString()
	}
	return keys
}

func sequence(from, n int) []int {
	s := make([]int, n)
	for i := range s {
		s[i] = from + i
	}
	return s
}

func values(recs []*kgo.Record) map[int]int {
	out := map[int]int{}
	for _, r := range recs {
		v, _ := strconv.Atoi(string(r.Value))
		out[v]++
	}
	return out
}

func TestKafka(t *testing.T) {
	e := env{t: t, brokers: kafkatest.Start(t)}

	t.Run("a thousand records with random keys are all read", func(t *testing.T) {
		e := env{t: t, brokers: e.brokers}
		topic := e.topic(6)
		e.produce(topic, randomKeys(1000), sequence(0, 1000))
		got := values(e.read("g-"+uuid.NewString(), topic, 1000))
		if len(got) != 1000 {
			t.Errorf("%d different records read, want 1000", len(got))
		}
	})

	t.Run("a group that comes back reads on from its committed offset, nothing again and nothing missed", func(t *testing.T) {
		e := env{t: t, brokers: e.brokers}
		topic, group := e.topic(6), "g-"+uuid.NewString()
		e.produce(topic, randomKeys(1000), sequence(0, 1000))
		if n := len(e.read(group, topic, 1000)); n != 1000 {
			t.Fatalf("first reading: %d", n)
		}
		e.produce(topic, randomKeys(1000), sequence(1000, 1000)) // while the group is away
		got := values(e.read(group, topic, 1000))
		for v := range got {
			if v < 1000 {
				t.Fatalf("record %d was read again: the offset was not kept", v)
			}
		}
		if len(got) != 1000 {
			t.Errorf("%d of the 1000 new records read: some were missed", len(got))
		}
	})

	t.Run("the records of one key are in one partition, in the order they were sent", func(t *testing.T) {
		e := env{t: t, brokers: e.brokers}
		topic := e.topic(6)
		keys := randomKeys(20)
		var ks []string // 50 rounds, each sends the next number to every key: a key's numbers go out in order, interleaved with the others'
		var vs []int
		for seq := range 50 {
			for _, k := range keys {
				ks, vs = append(ks, k), append(vs, seq)
			}
		}
		e.produce(topic, ks, vs)
		partition, last := map[string]int32{}, map[string]int{}
		for _, r := range e.read("g-"+uuid.NewString(), topic, 1000) {
			k, v := string(r.Key), func() int { n, _ := strconv.Atoi(string(r.Value)); return n }()
			if p, seen := partition[k]; seen && p != r.Partition {
				t.Fatalf("key %s in partitions %d and %d", k, p, r.Partition)
			}
			partition[k] = r.Partition
			if prev, seen := last[k]; seen && v != prev+1 {
				t.Fatalf("key %s: %d came after %d", k, v, prev)
			}
			last[k] = v
		}
		if len(last) != 20 {
			t.Errorf("%d keys seen, want 20", len(last))
		}
	})

	t.Run("a batch the handler failed on is read again by the next member", func(t *testing.T) {
		e := env{t: t, brokers: e.brokers}
		topic, group := e.topic(1), "g-"+uuid.NewString()
		e.produce(topic, randomKeys(10), sequence(0, 10))
		cl := e.consumer(group, topic)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		boom := errors.New("handler failed")
		if err := kafka.Consume(ctx, cl, func(context.Context, []*kgo.Record) error { return boom }); !errors.Is(err, boom) {
			t.Fatalf("Consume: %v, want the handler's error", err)
		}
		cl.Close() // the contract: after an error the client is closed, and that commits nothing
		if got := values(e.read(group, topic, 10)); len(got) != 10 {
			t.Errorf("%d of the 10 records read again", len(got))
		}
	})

	t.Run("the topics of §9 are made once, keep their partitions and are brought back to their settings", func(t *testing.T) {
		e := env{t: t, brokers: e.brokers}
		ctx, cl := context.Background(), e.client()
		for range 2 { // the second call finds them all there
			if err := kafka.EnsureTopics(ctx, cl, 1, "user-behavior.v1", "user-consent.v1"); err != nil {
				t.Fatal(err)
			}
		}
		adm := kadm.NewClient(cl)
		topics, err := adm.ListTopics(ctx, "user-behavior.v1", "user-consent.v1")
		if err != nil || len(topics["user-behavior.v1"].Partitions) != 6 || len(topics["user-consent.v1"].Partitions) != 3 {
			t.Fatalf("%v, %v", topics, err)
		}
		setting := func(topic, key string) string {
			cfgs, err := adm.DescribeTopicConfigs(ctx, topic)
			if err != nil {
				t.Fatal(err)
			}
			rc, err := cfgs.On(topic, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range rc.Configs {
				if c.Key == key && c.Value != nil {
					return *c.Value
				}
			}
			return ""
		}
		if got := setting("user-consent.v1", "cleanup.policy"); got != "compact" {
			t.Errorf("user-consent.v1 cleanup.policy = %q, want compact", got)
		}
		if got := setting("user-behavior.v1", "retention.bytes"); got != fmt.Sprint(1<<30) {
			t.Errorf("user-behavior.v1 retention.bytes = %q", got)
		}
		// The AI side's state topics are compacted; the dead-letter topic of the server events is ours alone, kept 30 days.
		want := map[string]struct {
			parts  int
			policy string
		}{"catalog-items.v1": {3, "compact"}, "user-profile.v1": {3, "compact"}, "commerce-events.dlq": {1, "delete"}}
		for name, w := range want {
			if err := kafka.EnsureTopics(ctx, cl, 1, name); err != nil {
				t.Fatal(err)
			}
			made, err := adm.ListTopics(ctx, name)
			if err != nil || len(made[name].Partitions) != w.parts || setting(name, "cleanup.policy") != w.policy {
				t.Errorf("%s: %d partitions, cleanup.policy %q, %v; want %d, %q", name, len(made[name].Partitions), setting(name, "cleanup.policy"), err, w.parts, w.policy)
			}
		}
		if got := setting("user-profile.v1", "delete.retention.ms"); got != fmt.Sprint(7*24*60*60*1000) {
			t.Errorf("user-profile.v1 delete.retention.ms = %q, want 7 days", got)
		}
		for k, want := range map[string]string{"segment.ms": fmt.Sprint(24 * 60 * 60 * 1000), "max.compaction.lag.ms": fmt.Sprint(24 * 60 * 60 * 1000), "min.cleanable.dirty.ratio": "0.1"} {
			if got := setting("user-profile.v1", k); got != want { // a deleted account's records leave the log within about a day
				t.Errorf("user-profile.v1 %s = %q, want %s", k, got, want)
			}
		}
		if got := setting("commerce-events.dlq", "retention.ms"); got != fmt.Sprint(7*24*60*60*1000) {
			t.Errorf("commerce-events.dlq retention.ms = %q, want 7 days", got)
		}
		if err := kafka.EnsureTopics(ctx, cl, 1, "user-behavior.dlq"); err == nil { // nothing forwards to the AI side any more
			t.Error("user-behavior.dlq is not in §9 any more: EnsureTopics must reject it")
		}
		// Drifted settings are set back; the partitions of a topic made with another number are never touched.
		if _, err := adm.AlterTopicConfigs(ctx, []kadm.AlterConfig{{Op: kadm.SetConfig, Name: "retention.ms", Value: kadm.StringPtr("1000")}}, "user-behavior.v1"); err != nil {
			t.Fatal(err)
		}
		if err := kafka.EnsureTopics(ctx, cl, 1, "user-behavior.v1"); err != nil {
			t.Fatal(err)
		}
		if got := setting("user-behavior.v1", "retention.ms"); got != fmt.Sprint(7*24*60*60*1000) {
			t.Errorf("retention.ms = %q: not set back", got)
		}
		if err := kafka.EnsureTopics(ctx, cl, 1, "commerce-events.v1"); err != nil { // §9 sets no size limit on it
			t.Fatal(err)
		}
		if _, err := adm.AlterTopicConfigs(ctx, []kadm.AlterConfig{{Op: kadm.SetConfig, Name: "retention.bytes", Value: kadm.StringPtr("5")}}, "commerce-events.v1"); err != nil {
			t.Fatal(err)
		}
		if err := kafka.EnsureTopics(ctx, cl, 1, "commerce-events.v1"); err != nil {
			t.Fatal(err)
		}
		if got := setting("commerce-events.v1", "retention.bytes"); got == "5" {
			t.Error("a size limit that §9 does not set must be taken off")
		}
		if _, err := adm.CreateTopic(ctx, 2, 1, nil, "user-privacy.v1"); err != nil { // §9 says 3
			t.Fatal(err)
		}
		if err := kafka.EnsureTopics(ctx, cl, 1, "user-privacy.v1"); err == nil {
			t.Error("a topic with the wrong number of partitions must be an error")
		}
		if err := kafka.EnsureTopics(ctx, cl, 1, "no-such-topic"); err == nil {
			t.Error("a name that is not in §9 must be an error")
		}
	})
}
