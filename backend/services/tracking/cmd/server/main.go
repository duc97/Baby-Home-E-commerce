// Command server is the tracking service: it turns the business events on NATS into the records the AI side reads from Kafka,
// and writes nothing else (docs/backend-plan.html §5.8; main only wires go-common's pieces together).
//
//	server                     run
//	server -replay-dlq         write the dead-letter topic's records again once the cause is fixed, then exit
//	server -print-env-example  print every TRACKING_* variable (write it to .env.example)
//	server -healthcheck        exit 0 if /readyz answers 200 (Docker HEALTHCHECK: the distroless image has no curl)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/admin"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/health"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/kafka"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/server"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/tracking/internal/consent"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/tracking/internal/ingest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/tracking/internal/pipeline"
)

const replayGroup = "tracking-dlq-replay"

func main() {
	printEnv := flag.Bool("print-env-example", false, "print every TRACKING_* variable and exit")
	healthcheck := flag.Bool("healthcheck", false, "exit 0 if this instance's /readyz answers 200")
	replay := flag.Bool("replay-dlq", false, "write the dead-letter topic's records again, then exit")
	flag.Parse()

	switch {
	case *printEnv:
		os.Exit(printEnvExample())
	case *healthcheck:
		os.Exit(probe())
	default:
		os.Exit(run(*replay))
	}
}

func run(replay bool) int {
	cfg, err := config.Load[Config](serviceName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err) // no logger yet: its settings come from this config
		return 1
	}
	var level slog.LevelVar
	level.Set(cfg.LogLevel)
	logger, err := logging.New(os.Stdout, logging.Config{Service: serviceName, Env: cfg.Env, Level: &level, Format: cfg.LogFormat})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx := context.Background()
	logging.Startup(ctx, logger, cfg)
	if replay {
		err = replayDLQ(ctx, logger, cfg)
	} else {
		err = serve(ctx, logger, &level, cfg)
	}
	if err != nil {
		logger.Error("tracking stopped", "error", err)
		return 1
	}
	return 0
}

// kafkaSide is what both modes need: a producer, the consent table and a processor that uses them.
type kafkaSide struct {
	processor *pipeline.Processor
	ready     chan struct{} // closed once the consent table holds what user-consent.v1 held at the start
	close     func()
}

// errConsentStale ends the process when the consent table stops following user-consent.v1: judging consent from a frozen
// table would let events through after a withdrawal, so tracking stops and Docker starts it again, reading the topic afresh.
var errConsentStale = errors.New("the consent table stopped being updated")

// openKafka calls stop(errConsentStale) if the consent table loader dies.
func openKafka(ctx context.Context, logger *slog.Logger, cfg Config, stop context.CancelCauseFunc) (*kafkaSide, error) {
	key := cfg.PseudonymKey.Reveal()
	if len(key) < pipeline.MinKeyBytes {
		return nil, fmt.Errorf("TRACKING_PSEUDONYM_KEY_FILE holds %d bytes, at least %d are needed: a short key makes the user codes guessable", len(key), pipeline.MinKeyBytes)
	}
	producer, err := kafka.NewClient(cfg.KafkaBrokers, kgo.RecordDeliveryTimeout(cfg.ProduceTimeout))
	if err != nil {
		return nil, err
	}
	setup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := kafka.EnsureTopics(setup, producer, cfg.KafkaReplication, pipeline.TopicCommerce, pipeline.TopicConsent, pipeline.TopicPrivacy, pipeline.TopicProfile, pipeline.TopicItems, pipeline.TopicDLQ, ingest.Topic); err != nil {
		producer.Close()
		return nil, err
	}
	tail, err := kafka.NewClient(cfg.KafkaBrokers, kgo.ConsumeTopics(pipeline.TopicConsent), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		producer.Close()
		return nil, err
	}
	table := consent.NewTable()
	tailCtx, stopTail := context.WithCancel(ctx)
	side := &kafkaSide{
		processor: &pipeline.Processor{Producer: producer, Consents: table, Key: []byte(key), ProduceTimeout: cfg.ProduceTimeout, Now: time.Now, Logger: logging.Component(logger, "pipeline")},
		ready:     make(chan struct{}),
	}
	var once sync.Once
	tailDone := make(chan struct{})
	go func() {
		defer close(tailDone)
		if err := table.Load(tailCtx, tail, pipeline.TopicConsent, func() { once.Do(func() { close(side.ready) }) }); err != nil && tailCtx.Err() == nil {
			stop(fmt.Errorf("%w: %w", errConsentStale, err))
		}
	}()
	side.close = func() { stopTail(); <-tailDone; tail.Close(); producer.Close() }
	return side, nil
}

func serve(ctx context.Context, logger *slog.Logger, level *slog.LevelVar, cfg Config) error {
	stopTraces, err := telemetry.Start(ctx, logger, serviceName, logging.Version(), cfg.OTLPEndpoint, cfg.TracesEndpoint, 0)
	if err != nil {
		return err
	}
	defer func() { _ = stopTraces(context.Background()) }()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	side, err := openKafka(ctx, logger, cfg, stop)
	if err != nil {
		return err
	}
	adminLn, err := net.Listen("tcp", cfg.AdminAddr)
	if err != nil {
		side.close()
		return err
	}
	js, closeNATS, err := natsjs.Connect(cfg.NATSURL, serviceName, logging.Component(logger, "nats"))
	if err != nil {
		side.close()
		_ = adminLn.Close()
		return err
	}
	// The browser events go through a producer of their own, so a flood of them cannot hold up the order events' one.
	behavior, err := kafka.NewClient(cfg.KafkaBrokers, kgo.MaxBufferedRecords(cfg.BehaviorBuffer), kgo.RecordDeliveryTimeout(cfg.ProduceTimeout), kgo.ProducerLinger(5*time.Millisecond))
	if err != nil {
		side.close()
		closeNATS()
		_ = adminLn.Close()
		return err
	}
	apiLn, err := net.Listen("tcp", cfg.APIAddr)
	if err != nil {
		behavior.Close()
		side.close()
		closeNATS()
		_ = adminLn.Close()
		return err
	}
	tun, err := dynconfig.New(dynconfig.Options[ingest.Tunables]{
		Service: serviceName, URL: cfg.ConfigDeviceURL, TokenFile: cfg.ConfigToken, DeviceID: cfg.ConfigDeviceID, Defaults: ingest.DefaultTunables(cfg.BehaviorRate),
		Validate: ingest.Tunables.Validate, Logger: logger,
	})
	if err == nil {
		err = tun.Start(ctx)
	}
	if err != nil {
		side.close()
		closeNATS()
		_ = adminLn.Close()
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/events", ingest.New(ingest.NewSink(behavior, cfg.BehaviorBuffer).WithTunables(tun.Get).Write, cfg.BehaviorRate).WithTunables(tun.Get))
	api := server.NewHTTPServer(mux, logger)
	api.ReadTimeout = 10 * time.Second // a client trickling its body holds a connection: the batch is 64 KB at most
	probes := health.New(logger, cfg.ReadyTimeout, health.Check{Name: "consent-table", Fn: func(context.Context) error {
		select {
		case <-side.ready:
			return nil
		default:
			return errors.New("still reading user-consent.v1")
		}
	}})

	jobsCtx, stopJobs := context.WithCancel(ctx)
	var jobs sync.WaitGroup
	// Every consumer waits for the consent table: orders and wishlists are judged by it (an event judged against a half-read table is
	// skipped for good), and consent answers are compared with it (an older answer must not overwrite a newer one).
	for _, spec := range []pipeline.Spec{
		{Stream: "ORDERS", Durable: serviceName + "-orders", Subjects: []string{"order.confirmed", "order.cancelled", "order.delivered", "order.returned"}},
		{Stream: "CARTS", Durable: serviceName + "-carts", Subjects: []string{"cart.wishlist_changed"}},
		{Stream: "USERS", Durable: serviceName + "-users", Subjects: []string{"consent.changed", "user.deleted", "user.logged_in", "user.profile_changed"}},
		{Stream: "CATALOG", Durable: serviceName + "-catalog", Subjects: []string{"catalog.product_changed"}},
	} {
		jobs.Go(func() {
			select {
			case <-side.ready:
			case <-jobsCtx.Done():
				return
			}
			pipeline.Run(jobsCtx, js, spec, side.processor)
		})
	}

	err = server.Run(ctx, logger, server.Options{
		ShutdownTimeout: cfg.ShutdownTimeout,
		DrainDelay:      cfg.DrainDelay,
		OnShutdownStart: probes.SetDraining,
		Cleanups: []func(context.Context) error{
			func(context.Context) error { side.close(); return nil },
			func(ctx context.Context) error { // what is buffered gets its confirmation first, for as long as Kafka answers
				flushCtx, cancel := context.WithTimeout(ctx, cfg.ShutdownTimeout/2)
				defer cancel()
				_ = behavior.Flush(flushCtx)
				behavior.Close()
				return nil
			},
			func(context.Context) error { closeNATS(); return nil },
			func(context.Context) error { stopJobs(); jobs.Wait(); return nil }, // reverse order: the consumers stop first
		},
	},
		server.HTTP{Name: "api", Server: api, Listener: apiLn},
		server.HTTP{Name: "admin", Server: server.NewHTTPServer(admin.Handler(probes, level, logger), logger), Listener: adminLn},
	)
	if cause := context.Cause(ctx); err == nil && errors.Is(cause, errConsentStale) {
		return cause // shut down like on SIGTERM, then exit 1
	}
	return err
}

// replayDLQ writes the dead-letter records again, through the same path as live events (consent included), and exits.
func replayDLQ(ctx context.Context, logger *slog.Logger, cfg Config) (err error) {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	defer func() { // the replay stops part way, offsets of what was handled committed: run it again
		if cause := context.Cause(ctx); errors.Is(cause, errConsentStale) {
			err = cause
		}
	}()
	side, err := openKafka(ctx, logger, cfg, stop)
	if err != nil {
		return err
	}
	defer side.close()
	select {
	case <-side.ready:
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-time.After(2 * time.Minute):
		return errors.New("the consent table was not read in 2 minutes")
	}
	cl, err := kafka.NewClient(cfg.KafkaBrokers, kgo.ConsumerGroup(replayGroup), kgo.ConsumeTopics(pipeline.TopicDLQ), kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll(),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		return err
	}
	defer cl.Close()
	handled, left, err := pipeline.Replay(ctx, cl, replayGroup, side.processor)
	logger.Info("dead-letter replay finished", "handled", handled, "left_in_topic", left)
	return err
}

func printEnvExample() int {
	out, err := config.Example[Config](serviceName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Print(out)
	return 0
}

// probe is the container healthcheck: GET /readyz on this instance's admin port.
func probe() int {
	cfg, err := config.Load[probeConfig](serviceName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	url, err := readyzURL(cfg.AdminAddr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url) // #nosec G107 -- URL built from our own listen address
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "readyz:", resp.Status)
		return 1
	}
	return 0
}
