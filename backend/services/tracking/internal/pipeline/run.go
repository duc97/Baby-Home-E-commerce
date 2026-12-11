package pipeline

import (
	"context"
	"errors"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/kafka"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
)

// Spec is one durable consumer of a stream.
type Spec struct {
	Stream   string
	Durable  string
	Subjects []string
}

const maxBackoff = 5 * time.Minute

// AckWait must outlast Process: a produce (ProduceTimeout) and a dead-letter write.
func ackWait(p *Processor) time.Duration { return 3*p.ProduceTimeout + 30*time.Second }

// Run consumes until ctx ends, one message at a time, and acknowledges a message only after Handle said it is done. Every
// failure is logged and retried with a growing delay, so a dead Kafka or NATS only delays events: the stream keeps them 7 days.
func Run(ctx context.Context, js jetstream.JetStream, s Spec, p *Processor) {
	for ctx.Err() == nil {
		if err := consumeOnce(ctx, js, s, p); err != nil && ctx.Err() == nil {
			p.Logger.Error("consumer stopped", "consumer", s.Durable, "error", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}

func consumeOnce(ctx context.Context, js jetstream.JetStream, s Spec, p *Processor) error {
	if err := natsjs.EnsureStream(ctx, js, s.Stream); err != nil {
		return err
	}
	cons, err := js.CreateOrUpdateConsumer(ctx, s.Stream, jetstream.ConsumerConfig{
		Durable: s.Durable, FilterSubjects: s.Subjects, AckPolicy: jetstream.AckExplicitPolicy,
		AckWait: ackWait(p), MaxAckPending: 1, MaxDeliver: -1, // one at a time keeps a user's events in order; the code decides, so a crash never drops one
	})
	if err != nil {
		return err
	}
	it, err := cons.Messages(jetstream.PullMaxMessages(1))
	if err != nil {
		return err
	}
	go func() { <-ctx.Done(); it.Stop() }()
	defer it.Stop()
	for {
		msg, err := it.Next()
		if errors.Is(err, jetstream.ErrMsgIteratorClosed) {
			return nil
		}
		if err != nil {
			return err
		}
		handle(ctx, s, p, msg)
	}
}

func handle(ctx context.Context, s Spec, p *Processor, msg jetstream.Msg) {
	id := msg.Headers().Get(nats.MsgIdHdr)
	err := p.Handle(ctx, msg.Subject(), id, msg.Data())
	if ctx.Err() != nil { // shutting down: the message comes back after the restart
		return
	}
	if err == nil {
		_ = msg.Ack()
		return
	}
	var n uint64 = 1
	if md, mdErr := msg.Metadata(); mdErr == nil {
		n = md.NumDelivered
	}
	retries.Add(context.Background(), 1, metric.WithAttributes(attribute.String("consumer", s.Durable)))
	p.Logger.Warn("event not written, will retry", "consumer", s.Durable, "subject", msg.Subject(), "nats_msg_id", id, "attempt", n, "error", err)
	_ = msg.NakWithDelay(min(time.Second<<min(n, 10), maxBackoff))
}

// Replay processes what the dead-letter topic holds now, once, and returns how many records it handled (written again, or skipped on purpose like a live event) and how many it
// left (still not translatable, still in the topic until it expires). It stops at the end the topic had when it began; a
// record written meanwhile in the same batch is handled too, because the batch's offsets are committed as a whole. cl is a client of the consumer group `group` on TopicDLQ (see kafka.Consume); offsets are committed, so a second run starts
// where the first stopped. A record that fails for a reason that may pass (Kafka down) stops the run with an error.
func Replay(ctx context.Context, cl *kgo.Client, group string, p *Processor) (handled, left int, err error) {
	adm := kadm.NewClient(cl)
	ends, err := adm.ListEndOffsets(ctx, TopicDLQ)
	if err != nil {
		return 0, 0, err
	}
	var committed kadm.OffsetResponses
	for try := 0; ; try++ { // a broker that has not served a group yet answers "coordinator not available" for a moment
		if committed, err = adm.FetchOffsets(ctx, group); err == nil {
			break
		}
		if try == 10 || !kerr.IsRetriable(err) {
			return 0, 0, err
		}
		select {
		case <-ctx.Done():
			return 0, 0, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	end := map[int32]int64{}
	ends.Each(func(o kadm.ListedOffset) { end[o.Partition] = o.Offset })
	starts, err := adm.ListStartOffsets(ctx, TopicDLQ) // records older than this have expired: nothing will come for them
	if err != nil {
		return 0, 0, err
	}
	remaining := 0 // the partitions with records this group has not handled yet
	for part, e := range end {
		from := int64(0)
		if c, ok := committed.Lookup(TopicDLQ, part); ok {
			from = c.At
		}
		if st, ok := starts.Lookup(TopicDLQ, part); ok {
			from = max(from, st.Offset)
		}
		if from < e {
			remaining++
		}
	}
	if remaining == 0 {
		return 0, 0, nil
	}
	rctx, stop := context.WithCancel(ctx)
	defer stop()
	err = kafka.Consume(rctx, cl, func(ctx context.Context, recs []*kgo.Record) error {
		for _, r := range recs {
			subject := header(r, "subject")
			switch perr := p.Process(ctx, subject, r.Value); {
			case perr == nil:
				handled++
			case IsPermanent(perr):
				left++
				p.Logger.Error("dead-letter record still cannot be translated", "subject", subject, "offset", r.Offset, "error", perr)
			default:
				return perr
			}
			if r.Offset+1 == end[r.Partition] {
				if remaining--; remaining == 0 {
					stop() // the rest of this batch is still handled: its offsets are committed as a whole
				}
			}
		}
		return nil
	})
	if errors.Is(err, context.Canceled) && ctx.Err() == nil {
		err = nil
	}
	return handled, left, err
}

func header(r *kgo.Record, key string) string {
	for _, h := range r.Headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}
