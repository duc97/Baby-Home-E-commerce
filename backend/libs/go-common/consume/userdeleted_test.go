package consume_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/consume"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
)

type store struct{ deleted []string }

func (s *store) delete(_ context.Context, _ pgx.Tx, id string) error {
	s.deleted = append(s.deleted, id)
	return nil
}

// msg is a jetstream.Msg that only has a payload.
type msg struct {
	jetstream.Msg
	data []byte
}

func (m msg) Data() []byte { return m.data }

var deletedAt = time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)

func event(t *testing.T) []byte {
	t.Helper()
	b, err := proto.Marshal(&eventsv1.UserDeleted{EventId: "e", UserId: "u1", OccurredAt: timestamppb.New(deletedAt)})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Until every access token of the account has expired, the event waits for exactly that long; then the data goes.
func TestUserDeletedWaitsForTheLastAccessTokenThenDeletes(t *testing.T) {
	s := &store{}
	now := deletedAt.Add(2 * time.Minute)
	h := consume.UserDeleted(s.delete, func() time.Time { return now })

	err := h(context.Background(), nil, msg{data: event(t)})
	want := authn.MaxUserTokenAge + time.Minute - 2*time.Minute
	if !errors.Is(err, consume.RetryAfter(want)) || len(s.deleted) != 0 {
		t.Fatalf("err = %v, deleted = %v; want to wait %s and delete nothing", err, s.deleted, want)
	}

	now = deletedAt.Add(authn.MaxUserTokenAge + time.Minute)
	if err := h(context.Background(), nil, msg{data: event(t)}); err != nil || len(s.deleted) != 1 || s.deleted[0] != "u1" {
		t.Fatalf("err = %v, deleted = %v; want u1 deleted", err, s.deleted)
	}
}

func TestUserDeletedRefusesWhatItCannotTrust(t *testing.T) {
	noTime, _ := proto.Marshal(&eventsv1.UserDeleted{EventId: "e", UserId: "u1"})
	noUser, _ := proto.Marshal(&eventsv1.UserDeleted{EventId: "e", OccurredAt: timestamppb.New(deletedAt)})
	for name, data := range map[string][]byte{"garbage": {0xff, 0xff}, "no time": noTime, "no user": noUser} {
		s := &store{}
		if err := consume.UserDeleted(s.delete, time.Now)(context.Background(), nil, msg{data: data}); err == nil || len(s.deleted) != 0 {
			t.Errorf("%s: err = %v, deleted = %v", name, err, s.deleted)
		}
	}
}
