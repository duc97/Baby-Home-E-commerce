package pipeline_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	analyticsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/analytics/v1"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/tracking/internal/pipeline"
)

func loggedIn(t testing.TB, user, anon string, at time.Time) []byte {
	t.Helper()
	b, err := proto.Marshal(&userv1.UserLoggedIn{EventId: uuid.NewString(), OccurredAt: timestamppb.New(at), UserId: user, AnonymousId: anon})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A sign-in becomes an identify record, judged like every other event about a person: by the consent at the time it happened.
func TestIdentify(t *testing.T) {
	ctx := context.Background()
	old := time.Now().Add(-time.Hour)
	user, anon := uuid.NewString(), "anon-0123456789abcdef"

	k := &fakeKafka{}
	p := processor(k, fakeConsents{allow: true})
	if err := p.Handle(ctx, "user.logged_in", "m", loggedIn(t, user, anon, old)); err != nil {
		t.Fatal(err)
	}
	if len(k.recs) != 1 || k.recs[0].Topic != pipeline.TopicCommerce || string(k.recs[0].Key) != p.Pseudonym(user) {
		t.Fatalf("records %+v", k.recs)
	}
	var got analyticsv1.CommerceEvent
	if err := proto.Unmarshal(k.recs[0].Value, &got); err != nil {
		t.Fatal(err)
	}
	if got.EventType != "identify" || got.GetIdentify().GetAnonymousId() != anon || got.UserId != p.Pseudonym(user) || got.UserId == user || got.ReceivedAt == nil {
		t.Fatalf("event %v", &got)
	}

	t.Run("no consent: nothing is written", func(t *testing.T) {
		k := &fakeKafka{}
		if err := processor(k, fakeConsents{}).Handle(ctx, "user.logged_in", "m", loggedIn(t, user, anon, old)); err != nil || k.calls != 0 {
			t.Errorf("err %v, %d writes", err, k.calls)
		}
	})
	t.Run("a sign-in without an anonymous_id is a bad message: dead-lettered", func(t *testing.T) {
		k := &fakeKafka{}
		if err := processor(k, fakeConsents{allow: true}).Handle(ctx, "user.logged_in", "m", loggedIn(t, user, "", old)); err != nil {
			t.Fatal(err)
		}
		if got := k.topics(); len(got) != 1 || got[0] != pipeline.TopicDLQ {
			t.Errorf("topics %v, want the dead-letter topic", got)
		}
	})
}
