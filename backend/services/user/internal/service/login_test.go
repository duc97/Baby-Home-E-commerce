package service_test

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
)

// RecordLogin writes user.logged_in for a sign-in that gave a well-formed anonymous_id, and nothing otherwise.
func TestRecordLogin(t *testing.T) {
	e := newConsentEnv(t)
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	otp, err := service.NewOTP(nil, e.users, nil, nil, service.Config{Key: make([]byte, 32), BudgetPerHour: 1, Clock: func() time.Time { return now }, Tunables: model.DefaultTunables}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	u, _, err := e.signIn("+84901000201")
	if err != nil {
		t.Fatal(err)
	}
	loggedIn := func() (n int, msg *eventsv1.UserLoggedIn) {
		msg = new(eventsv1.UserLoggedIn)
		rs, err := e.pool.Query(ctx, `SELECT payload FROM outbox WHERE event_type = 'user.logged_in' AND aggregate_type = 'user' AND aggregate_id = $1`, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rs.Close()
		for rs.Next() {
			var payload []byte
			if err := rs.Scan(&payload); err != nil {
				t.Fatal(err)
			}
			n++
			if err := proto.Unmarshal(payload, msg); err != nil {
				t.Fatal(err)
			}
		}
		return n, msg
	}

	for _, bad := range []string{"", "short", "anon-0123456789", strings.Repeat("a", 65), "anon-0123456789abcd<>", "anon-0123456789abcd é", "anon 0123456789abcdef", "anon-0123456789abcdef\n"} {
		if err := otp.RecordLogin(ctx, u.ID, bad); err != nil {
			t.Fatalf("%q: %v", bad, err) // a bad id is ignored, never an error
		}
	}
	if n, _ := loggedIn(); n != 0 {
		t.Fatalf("%d events for malformed ids", n)
	}

	const anon = "anon-0123456789abcdef"
	if err := otp.RecordLogin(ctx, u.ID, anon); err != nil {
		t.Fatal(err)
	}
	n, msg := loggedIn()
	if n != 1 || msg.UserId != u.ID || msg.AnonymousId != anon || !msg.OccurredAt.AsTime().Equal(now) || msg.EventId == "" {
		t.Fatalf("%d events, %v", n, msg)
	}
}
