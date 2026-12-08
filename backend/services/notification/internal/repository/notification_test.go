package repository_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/migrations"
)

var ctx = context.Background()

func newRepo(t *testing.T) (*repository.Notifications, *pgxpool.Pool) {
	t.Helper()
	pool, err := postgres.Open(ctx, pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "notification", migrations.FS), postgres.Options{MaxConns: 16})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return repository.NewNotifications(pool), pool
}

func enqueue(t *testing.T, r *repository.Notifications, pool *pgxpool.Pool, n model.New) {
	t.Helper()
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return r.Enqueue(ctx, tx, n) }); err != nil {
		t.Fatal(err)
	}
}

func msg(event string) model.New {
	return model.New{EventID: event, OrderID: uuid.NewString(), Template: model.OrderCancelled, Params: map[string]string{"reason": "OUT_OF_STOCK"}}
}

func row(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) (n int) {
	t.Helper()
	if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A repeat of an event is the same message; a message is taken by one sender at a time, taken again when its lease ends, and
// a slow sender's late result does not overwrite the newer sender's.
func TestAMessageIsQueuedOnceTakenByOneSenderAndALateResultIsFenced(t *testing.T) {
	r, pool := newRepo(t)
	ev := uuid.NewString()
	m := msg(ev)
	enqueue(t, r, pool, m)
	enqueue(t, r, pool, m)
	if n := row(t, pool, `SELECT count(*) FROM notifications`); n != 1 {
		t.Fatalf("%d rows for one event, want 1", n)
	}
	first, ok, err := r.Claim(ctx, time.Minute)
	if err != nil || !ok || first.Claims != 1 || first.Params["reason"] != "OUT_OF_STOCK" || first.Template != model.OrderCancelled {
		t.Fatalf("%+v %v %v", first, ok, err)
	}
	if _, ok, _ := r.Claim(ctx, time.Minute); ok {
		t.Fatal("a message under lease was taken by a second sender")
	}
	// The lease ends (the first sender is slow or dead): another takes it, and only its result counts.
	if _, err := pool.Exec(ctx, `UPDATE notifications SET next_attempt_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	second, ok, err := r.Claim(ctx, time.Minute)
	if err != nil || !ok || second.Claims != 2 {
		t.Fatalf("%+v %v %v", second, ok, err)
	}
	if mine, err := r.Finish(ctx, first, model.Outcome{Status: model.Dead, Code: "LATE"}); err != nil || mine {
		t.Errorf("the slow sender's result: mine=%v, %v; want fenced", mine, err)
	}
	if mine, err := r.Finish(ctx, second, model.Outcome{Status: model.Sent, ProviderID: "p1"}); err != nil || !mine {
		t.Fatalf("the newer sender's result: mine=%v, %v", mine, err)
	}
	if n := row(t, pool, `SELECT count(*) FROM notifications WHERE status = 'SENT' AND provider_message_id = 'p1' AND sent_at IS NOT NULL AND last_error IS NULL`); n != 1 {
		t.Error("the message is not recorded as sent by the newer sender")
	}
}

// A failed send counts one attempt and waits for its delay; a failure that is not the message's fault counts none.
func TestAFailedSendWaitsAndOnlyTheProvidersFailureCountsAnAttempt(t *testing.T) {
	r, pool := newRepo(t)
	enqueue(t, r, pool, msg(uuid.NewString()))
	d, _, _ := r.Claim(ctx, time.Minute)
	if _, err := r.Finish(ctx, d, model.Outcome{Status: model.Failed, Code: "PROVIDER", Delay: time.Hour, CountAttempt: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := r.Claim(ctx, time.Minute); ok {
		t.Error("a message waiting for its delay was taken")
	}
	if n := row(t, pool, `SELECT attempts FROM notifications`); n != 1 {
		t.Errorf("%d attempts, want 1", n)
	}
	if _, err := pool.Exec(ctx, `UPDATE notifications SET next_attempt_at = now()`); err != nil {
		t.Fatal(err)
	}
	d, _, _ = r.Claim(ctx, time.Minute)
	if _, err := r.Finish(ctx, d, model.Outcome{Status: model.Failed, Code: "ORDER_UNAVAILABLE", Delay: time.Minute}); err != nil {
		t.Fatal(err)
	}
	if n := row(t, pool, `SELECT attempts FROM notifications`); n != 1 {
		t.Errorf("%d attempts after an outage of order, want still 1", n)
	}
}

func TestAnEventThatIsStaleIsRecordedAsSkippedAndNeverSent(t *testing.T) {
	r, pool := newRepo(t)
	m := msg(uuid.NewString())
	m.Skip = "STALE"
	enqueue(t, r, pool, m)
	if _, ok, _ := r.Claim(ctx, time.Minute); ok {
		t.Error("a skipped message was taken")
	}
	if n := row(t, pool, `SELECT count(*) FROM notifications WHERE status = 'SKIPPED' AND last_error = 'STALE'`); n != 1 {
		t.Error("the skip is not recorded")
	}
}

// Several senders at once: every message is taken exactly once.
func TestEveryMessageIsTakenOnceWhenSendersCompete(t *testing.T) {
	r, pool := newRepo(t)
	for range 6 {
		enqueue(t, r, pool, msg(uuid.NewString()))
	}
	var mu sync.Mutex
	seen := map[string]int{}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if d, ok, err := r.Claim(ctx, time.Minute); err != nil {
				t.Error(err)
			} else if ok {
				mu.Lock()
				seen[d.ID]++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if len(seen) != 6 {
		t.Errorf("%d messages taken, want 6", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("%s taken %d times", id, n)
		}
	}
}
