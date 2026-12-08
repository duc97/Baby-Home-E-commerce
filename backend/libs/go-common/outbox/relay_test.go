package outbox_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs/natstest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
)

type env struct {
	ctx  context.Context
	pool *pgxpool.Pool
	js   jetstream.JetStream
}

func setup(t *testing.T) env {
	t.Helper()
	url := dsn(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	js, closeConn, err := natsjs.Connect(natstest.Start(t), "test", log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeConn)
	if err := natsjs.EnsureStream(ctx, js, "USERS"); err != nil {
		t.Fatal(err)
	}
	return env{ctx, pool, js}
}

func (e env) relay() *outbox.Relay {
	return &outbox.Relay{Pool: e.pool, JS: e.js, Streams: []string{"USERS"}, Interval: 20 * time.Millisecond, Retry: 50 * time.Millisecond,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

// start runs r until the returned stop is called or the test ends.
func (e env) start(t *testing.T, r *outbox.Relay) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

// add writes an outbox row on db (the pool or a transaction) and returns its id; ids grow with every call.
func add(t *testing.T, db outbox.Execer, subject string) string {
	t.Helper()
	id, _ := uuid.NewV7()
	if _, err := db.Exec(context.Background(), `INSERT INTO outbox (id, aggregate_type, aggregate_id, event_type, payload, headers) VALUES ($1, 'user', $2, $3, 'x', '{"proto":"p"}')`,
		id, uuid.New(), subject); err != nil {
		t.Fatal(err)
	}
	return id.String()
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func (e env) unsent(t *testing.T) (n int) {
	t.Helper()
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM outbox WHERE sent_at IS NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// stream returns the Nats-Msg-Id of every message in USERS, in stream order.
func (e env) stream(t *testing.T) (ids []string) {
	t.Helper()
	s, err := e.js.Stream(e.ctx, "USERS")
	if err != nil {
		t.Fatal(err)
	}
	info, err := s.Info(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for seq := info.State.FirstSeq; info.State.Msgs > 0 && seq <= info.State.LastSeq; seq++ {
		m, err := s.GetMsg(e.ctx, seq)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.Header.Get(nats.MsgIdHdr))
	}
	return ids
}

// leaders is how many connections hold the relay's advisory lock.
func (e env) leaders(t *testing.T) (n int) {
	t.Helper()
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND granted`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRowsWrittenWhileTheRelayWasStoppedAreSentInOrder(t *testing.T) {
	e := setup(t)
	want := []string{add(t, e.pool, "user.deleted"), add(t, e.pool, "user.deleted"), add(t, e.pool, "consent.changed")}
	e.start(t, e.relay())
	eventually(t, "all rows sent", func() bool { return e.unsent(t) == 0 })
	if got := e.stream(t); !slices.Equal(got, want) {
		t.Fatalf("stream = %v, want %v", got, want)
	}
}

// A crash after the publish and before the mark sends the row again; the stream drops the repeat.
func TestACrashBetweenPublishAndMarkLosesNothingAndDuplicatesNothing(t *testing.T) {
	e := setup(t)
	id := add(t, e.pool, "user.deleted")
	var failed atomic.Bool
	r := e.relay()
	r.FailAfterPublish(func(string) error {
		if failed.CompareAndSwap(false, true) {
			return errors.New("process died")
		}
		return nil
	})
	e.start(t, r)
	eventually(t, "row sent", func() bool { return e.unsent(t) == 0 })
	if got := e.stream(t); !slices.Equal(got, []string{id}) {
		t.Fatalf("stream = %v, want [%s] once", got, id)
	}
}

func TestOnlyOneRelayPublishesAndAnotherTakesOverWhenItStops(t *testing.T) {
	e := setup(t)
	stopA := e.start(t, e.relay())
	eventually(t, "A to lead", func() bool { return e.leaders(t) == 1 })
	e.start(t, e.relay())
	time.Sleep(300 * time.Millisecond) // B has tried the lock several times by now
	if n := e.leaders(t); n != 1 {
		t.Fatalf("%d relays lead, want 1", n)
	}
	first := add(t, e.pool, "user.deleted")
	eventually(t, "first row sent", func() bool { return e.unsent(t) == 0 })

	stopA()
	second := add(t, e.pool, "user.deleted")
	eventually(t, "B to take over", func() bool { return e.unsent(t) == 0 })
	if got := e.stream(t); !slices.Equal(got, []string{first, second}) {
		t.Fatalf("stream = %v", got)
	}
}

// A row with a smaller id that commits later must still go out: the relay reads what is unsent, not what is past a mark.
func TestARowThatCommitsLateWithASmallerIDIsStillSent(t *testing.T) {
	e := setup(t)
	txA, err := e.pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	a := add(t, txA, "user.deleted")
	b := add(t, e.pool, "user.deleted") // a larger id, committed first
	e.start(t, e.relay())
	eventually(t, "B sent", func() bool { return len(e.stream(t)) == 1 })
	if err := txA.Commit(e.ctx); err != nil {
		t.Fatal(err)
	}
	eventually(t, "A sent", func() bool { return e.unsent(t) == 0 })
	if got := e.stream(t); !slices.Equal(got, []string{b, a}) {
		t.Fatalf("stream = %v, want [%s %s]", got, b, a)
	}
}

// A row no stream takes cannot be published, and nothing after it may overtake it.
func TestARowNoStreamTakesBlocksTheRowsAfterIt(t *testing.T) {
	e := setup(t)
	first := add(t, e.pool, "user.deleted")
	add(t, e.pool, "unmapped.event")
	add(t, e.pool, "user.deleted")
	e.start(t, e.relay())
	eventually(t, "first sent", func() bool { return len(e.stream(t)) == 1 })
	time.Sleep(500 * time.Millisecond)
	if got := e.stream(t); !slices.Equal(got, []string{first}) || e.unsent(t) != 2 {
		t.Fatalf("stream = %v, unsent = %d; want only the first sent", got, e.unsent(t))
	}
}

// The lock must live on a connection of the relay's own: one that goes back to the pool is lost without anyone noticing.
func TestTheLockIsNotHeldByAPooledConnection(t *testing.T) {
	e := setup(t)
	e.start(t, e.relay())
	eventually(t, "a leader", func() bool { return e.leaders(t) == 1 })
	if e.pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("the pool still lends %d connections: the relay's is not its own", e.pool.Stat().AcquiredConns())
	}
}
