package repository_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs/natstest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/cart/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/migrations"
)

// A wishlist change reaches the CARTS stream through the relay main.go starts: the stream takes cart.> and the
// event arrives as written.
func TestAWishlistChangeReachesTheCartsStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "cart", migrations.FS), postgres.Options{MaxConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	js, closeNATS, err := natsjs.Connect(natstest.Start(t), "test", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer closeNATS()

	u, product := uuid.NewString(), uuid.NewString()
	if err := repository.NewCart(pool).AddWishlist(ctx, u, product); err != nil {
		t.Fatal(err)
	}
	go (&outbox.Relay{Pool: pool, JS: js, Streams: []string{"CARTS"}, Interval: 20 * time.Millisecond, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}).Run(ctx)
	var stream jetstream.Stream
	for ; ; time.Sleep(50 * time.Millisecond) { // the relay makes the stream
		if stream, err = js.Stream(ctx, "CARTS"); err == nil {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("no CARTS stream: %v", err)
		}
	}
	cons, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{AckPolicy: jetstream.AckNonePolicy})
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := cons.Fetch(1, jetstream.FetchMaxWait(20*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	var ev eventsv1.WishlistChanged
	for m := range msgs.Messages() {
		if m.Subject() != "cart.wishlist_changed" || proto.Unmarshal(m.Data(), &ev) != nil {
			t.Fatalf("subject %q, %d bytes", m.Subject(), len(m.Data()))
		}
	}
	if ev.GetUserId() != u || ev.GetProductId() != product || ev.GetAction() != eventsv1.WishlistAction_WISHLIST_ACTION_ADDED {
		t.Errorf("event %v, want %s added for %s", &ev, product, u)
	}
}
