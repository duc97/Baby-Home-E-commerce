package repository_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/consume"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs/natstest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/migrations"
)

// A user.deleted event through a real stream, consumer and cart database leaves nothing of the user, and a second copy is harmless.
func TestUserDeletedLeavesNothingOfTheUserInTheCartDatabase(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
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

	gone, kept := uuid.NewString(), uuid.NewString()
	repo := repository.NewCart(pool)
	for _, u := range []string{gone, kept} {
		if err := repo.AddWishlist(ctx, u, uuid.NewString()); err != nil {
			t.Fatal(err)
		}
		if err := repo.Apply(ctx, u, uuid.NewString(), 1000, func([]model.Line) (int32, error) { return 2, nil }); err != nil {
			t.Fatal(err)
		}
	}

	go consume.Run(ctx, js, pool, consume.Spec{Stream: "USERS", Durable: "cart-user-deleted", Subjects: []string{"user.deleted"},
		Handler: consume.UserDeleted(repo.DeleteUserData, time.Now)}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := natsjs.EnsureStream(ctx, js, "USERS"); err != nil {
		t.Fatal(err)
	}
	payload, _ := proto.Marshal(&eventsv1.UserDeleted{EventId: uuid.NewString(), UserId: gone, OccurredAt: timestamppb.New(time.Now().Add(-time.Hour))})
	if _, err := js.PublishMsg(ctx, &nats.Msg{Subject: "user.deleted", Data: payload, Header: nats.Header{nats.MsgIdHdr: {uuid.NewString()}}}); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		hits, err := pgtest.Leftovers(ctx, pool, gone)
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("still there: %v", hits)
		}
	}
	if l, _ := repo.Lines(ctx, kept); len(l) != 1 {
		t.Errorf("the other user's lines = %v", l)
	}
}
