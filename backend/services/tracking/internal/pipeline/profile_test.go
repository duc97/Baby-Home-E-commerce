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

func profileChanged(t testing.TB, user string, bands ...string) []byte {
	t.Helper()
	b, err := proto.Marshal(&userv1.UserProfileChanged{EventId: uuid.NewString(), OccurredAt: timestamppb.Now(), UserId: user, AgeBands: bands})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// user decides what is shared (empty means nothing), so tracking writes the bands or a tombstone and never needs the consent table.
func TestProfile(t *testing.T) {
	ctx := context.Background()
	user := uuid.NewString()
	k := &fakeKafka{}
	p := processor(k, fakeConsents{})
	if err := p.Handle(ctx, "user.profile_changed", "m", profileChanged(t, user, "6-12", "36-72")); err != nil {
		t.Fatal(err)
	}
	if len(k.recs) != 1 || k.recs[0].Topic != pipeline.TopicProfile || string(k.recs[0].Key) != p.Pseudonym(user) || k.recs[0].Value == nil {
		t.Fatalf("records %+v", k.recs)
	}
	var got analyticsv1.ProfileRecord
	if err := proto.Unmarshal(k.recs[0].Value, &got); err != nil {
		t.Fatal(err)
	}
	if got.UserId != p.Pseudonym(user) || got.UserId == user || len(got.AgeBands) != 2 || got.AgeBands[0] != "6-12" || got.EventId == "" || got.OccurredAt == nil {
		t.Fatalf("record %v", &got)
	}

	k = &fakeKafka{}
	if err := processor(k, fakeConsents{}).Handle(ctx, "user.profile_changed", "m", profileChanged(t, user)); err != nil {
		t.Fatal(err)
	}
	if len(k.recs) != 1 || k.recs[0].Topic != pipeline.TopicProfile || k.recs[0].Value != nil || string(k.recs[0].Key) != p.Pseudonym(user) {
		t.Fatalf("empty bands must be a tombstone: %+v", k.recs)
	}

	t.Run("an unknown band or a missing user is a bad message", func(t *testing.T) {
		for _, b := range [][]byte{profileChanged(t, user, "0-3"), profileChanged(t, "", "0-6")} {
			k := &fakeKafka{}
			if err := processor(k, fakeConsents{}).Handle(ctx, "user.profile_changed", "m", b); err != nil {
				t.Fatal(err)
			}
			if got := k.topics(); len(got) != 1 || got[0] != pipeline.TopicDLQ {
				t.Errorf("topics %v, want the dead-letter topic", got)
			}
		}
	})
	t.Run("a deleted account leaves no profile", func(t *testing.T) {
		k := &fakeKafka{}
		b, _ := proto.Marshal(&userv1.UserDeleted{EventId: uuid.NewString(), OccurredAt: timestamppb.New(time.Now()), UserId: user})
		if err := processor(k, fakeConsents{}).Handle(ctx, "user.deleted", "m", b); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range k.recs {
			found = found || r.Topic == pipeline.TopicProfile && r.Value == nil && string(r.Key) == p.Pseudonym(user)
		}
		if !found {
			t.Errorf("no tombstone in %+v", k.recs)
		}
	})
}
