package consume_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/consume"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
)

func TestRoleRevokedVoidsOneMarginAfterTheEventAndOnlyForADMIN(t *testing.T) {
	var got []string
	var upTo time.Time
	void := func(_ context.Context, _ pgx.Tx, id string, at time.Time) error {
		got, upTo = append(got, id), at
		return nil
	}
	ev := func(role string) msg {
		b, _ := proto.Marshal(&eventsv1.RoleRevoked{EventId: "e", UserId: "u1", Role: role, OccurredAt: timestamppb.New(deletedAt)})
		return msg{data: b}
	}
	now := deletedAt.Add(10 * time.Second)
	h := consume.RoleRevoked(void, func() time.Time { return now })

	if err := h(context.Background(), nil, ev("ADMIN")); !errors.Is(err, consume.RetryAfter(50*time.Second)) || len(got) != 0 {
		t.Fatalf("early: err = %v, voided = %v; want to wait 50s", err, got)
	}
	if err := h(context.Background(), nil, ev("SUPPORT")); err != nil || len(got) != 0 {
		t.Fatalf("other role: err = %v, voided = %v", err, got)
	}
	now = deletedAt.Add(time.Minute)
	if err := h(context.Background(), nil, ev("ADMIN")); err != nil || len(got) != 1 || got[0] != "u1" || !upTo.Equal(now) {
		t.Fatalf("due: err = %v, voided = %v up to %v", err, got, upTo)
	}
	for name, data := range map[string][]byte{"garbage": {0xff, 0xff}} {
		if err := h(context.Background(), nil, msg{data: data}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
