// Package kafka connects a service to Kafka, the log of the user-behaviour stream (docs/backend-plan.html §5.8,
// docs/database-design.html §9). Business events stay on NATS (package natsjs). A producer is a plain kgo client, made by
// NewClient: acks from every in-sync replica and idempotence are franz-go's defaults, records with a key go to the
// partition of the key's murmur2 hash like Kafka's Java client, so a record of one key stays in order. Consume is the
// consumer loop: a group, offsets committed by hand and only after the records were handled. Kafka is not authenticated
// yet (B9).
package kafka

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

// TopicSpec is a topic's settings (§9). Zero RetentionBytes leaves the size unlimited.
type TopicSpec struct {
	Partitions     int32
	RetentionMs    int64 // -1: forever (a compacted topic keeps the latest record of each key, not the last N days)
	RetentionBytes int64 // per partition
	Compact        bool
}

const day = 24 * time.Hour / time.Millisecond

// topics is §9: topic name -> settings. More partitions means more consumers in parallel, and each partition keeps its own order.
var topics = map[string]TopicSpec{
	"user-behavior.v1":   {Partitions: 6, RetentionMs: 7 * int64(day), RetentionBytes: 1 << 30},
	"commerce-events.v1": {Partitions: 6, RetentionMs: 7 * int64(day)},
	"user-privacy.v1":    {Partitions: 3, RetentionMs: 30 * int64(day)},
	"user-consent.v1":    {Partitions: 3, RetentionMs: -1, Compact: true},
	"user-profile.v1":    {Partitions: 3, RetentionMs: -1, Compact: true},
	"catalog-items.v1":   {Partitions: 3, RetentionMs: -1, Compact: true},
	// Ours alone (the AI side gets no read access, B8.9): server events tracking could not translate, kept to be replayed.
	"commerce-events.dlq": {Partitions: 1, RetentionMs: 7 * int64(day)},
}

// NewClient returns a client of the brokers with the house defaults (records compressed with zstd); opts add to or override
// them, e.g. kgo.ConsumerGroup for a consumer (Consume's contract lists the options it needs).
func NewClient(brokers []string, opts ...kgo.Opt) (*kgo.Client, error) {
	return kgo.NewClient(append([]kgo.Opt{kgo.SeedBrokers(brokers...), kgo.ProducerBatchCompression(kgo.ZstdCompression())}, opts...)...)
}

// EnsureTopics creates the topics (replication is how many brokers hold each partition: 1 on a developer's machine) or
// brings the settings of an existing one back to §9's, changing nothing else. (The brokers do not create topics on their own:
// a mistyped name is an error, not a stray topic.) A topic that exists with another number of partitions is an
// error and is left alone: adding partitions moves keys to other partitions, and with them the order of a user's events.
func EnsureTopics(ctx context.Context, cl *kgo.Client, replication int16, names ...string) error {
	adm := kadm.NewClient(cl)
	for _, name := range names {
		spec, ok := topics[name]
		if !ok {
			return fmt.Errorf("no topic %q in §9", name)
		}
		cfg := map[string]*string{"retention.ms": kadm.StringPtr(strconv.FormatInt(spec.RetentionMs, 10)), "cleanup.policy": kadm.StringPtr("delete")}
		if spec.Compact {
			cfg["cleanup.policy"] = kadm.StringPtr("compact")
			// How long a tombstone (a deletion) stays readable: a reader that was away longer than the default day would never learn of it.
			cfg["delete.retention.ms"] = kadm.StringPtr(strconv.FormatInt(7*int64(day), 10))
			// The active segment is never compacted and rolls after 7 days by default: a deleted account's records and a withdrawn
			// grant would stay in the log that long. A daily roll and a 1-day lag bound bring it to about a day (APPI, Decree 13) on a
			// topic written to daily (a segment rolls only when the next record comes); the tombstone itself, holding no data, stays 7 days.
			cfg["segment.ms"] = kadm.StringPtr(strconv.FormatInt(int64(day), 10))
			cfg["max.compaction.lag.ms"] = kadm.StringPtr(strconv.FormatInt(int64(day), 10))
			cfg["min.cleanable.dirty.ratio"] = kadm.StringPtr("0.1")
		}
		if spec.RetentionBytes > 0 {
			cfg["retention.bytes"] = kadm.StringPtr(strconv.FormatInt(spec.RetentionBytes, 10))
		}
		_, err := adm.CreateTopic(ctx, spec.Partitions, replication, cfg, name)
		if err == nil {
			if _, err := describe(ctx, adm, name); err != nil { // usable once this returns
				return err
			}
			continue
		}
		if !errors.Is(err, kerr.TopicAlreadyExists) {
			return fmt.Errorf("create topic %s: %w", name, err)
		}
		if err := alignTopic(ctx, adm, name, spec.Partitions, cfg); err != nil {
			return err
		}
	}
	return nil
}

func alignTopic(ctx context.Context, adm *kadm.Client, name string, partitions int32, cfg map[string]*string) error {
	detail, err := describe(ctx, adm, name)
	if err != nil {
		return err
	}
	if n := len(detail.Partitions); n != int(partitions) {
		return fmt.Errorf("topic %s has %d partitions, §9 says %d: adding partitions would move keys, so it is left alone", name, n, partitions)
	}
	var set []kadm.AlterConfig
	for k, v := range cfg {
		set = append(set, kadm.AlterConfig{Op: kadm.SetConfig, Name: k, Value: v})
	}
	if _, ok := cfg["retention.bytes"]; !ok { // §9 sets no size limit: a limit somebody added is taken off
		set = append(set, kadm.AlterConfig{Op: kadm.DeleteConfig, Name: "retention.bytes"})
	}
	res, err := adm.AlterTopicConfigs(ctx, set, name) // incremental: settings not listed here are left as they are
	if err != nil {
		return fmt.Errorf("alter topic %s: %w", name, err)
	}
	for _, r := range res {
		if r.Err != nil {
			return fmt.Errorf("alter topic %s: %w", name, r.Err)
		}
	}
	return nil
}

const commitTimeout = 10 * time.Second

// Consume hands the records the client's group reads to handle, batch by batch, and commits a batch only after handle
// returned nil: a crash in between means the batch is read again (at least once), never skipped. It returns when ctx
// ends (ctx.Err()), the client is closed, or handle fails; a batch handled before ctx ended is committed first.
//
// The client must be made with kgo.ConsumerGroup, kgo.ConsumeTopics, kgo.DisableAutoCommit and kgo.BlockRebalanceOnPoll.
// After an error the client is spent: its position is already past the failed batch, so the caller must Close it (which
// commits nothing, so the batch is read again by the next member) and not call Consume on it again. handle runs between
// a poll and the next, with rebalances blocked: a handler that waits long (retries) is dropped from the group after the
// rebalance timeout.
func Consume(ctx context.Context, cl *kgo.Client, handle func(context.Context, []*kgo.Record) error) error {
	defer cl.AllowRebalance() // however it ends: Close leaves the group, which waits for the rebalance to be allowed
	for {
		fetches := cl.PollRecords(ctx, 500)
		if err := ctx.Err(); err != nil {
			return err
		}
		if fetches.IsClientClosed() {
			return kgo.ErrClientClosed
		}
		if errs := fetches.Errors(); len(errs) > 0 {
			return fmt.Errorf("fetch %s/%d: %w", errs[0].Topic, errs[0].Partition, errs[0].Err)
		}
		if recs := fetches.Records(); len(recs) > 0 {
			if err := handle(ctx, recs); err != nil {
				return err
			}
			// Not ctx: a shutdown right after the batch was handled must still record it, or it is handled twice.
			cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), commitTimeout)
			err := cl.CommitRecords(cctx, recs...)
			cancel()
			if err != nil {
				return fmt.Errorf("commit: %w", err)
			}
		}
		cl.AllowRebalance()
	}
}

// describe waits until the broker's metadata knows the topic: right after it was made (here, or by another instance
// starting at the same time) the broker may still answer UNKNOWN_TOPIC_OR_PARTITION, longer when it is busy.
func describe(ctx context.Context, adm *kadm.Client, name string) (kadm.TopicDetail, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for {
		details, err := adm.ListTopics(ctx, name)
		if err != nil {
			return kadm.TopicDetail{}, fmt.Errorf("describe topic %s: %w", name, err)
		}
		d := details[name]
		if d.Err != nil && !errors.Is(d.Err, kerr.UnknownTopicOrPartition) {
			return d, fmt.Errorf("describe topic %s: %w", name, d.Err)
		}
		if d.Err == nil && len(d.Partitions) > 0 {
			return d, nil
		}
		select {
		case <-ctx.Done():
			return d, fmt.Errorf("describe topic %s: not in the broker's metadata: %w", name, ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}
