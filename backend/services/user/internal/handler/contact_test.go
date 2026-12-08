package handler_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

type fakeContacts struct{ err error }

func (f fakeContacts) NotificationContact(context.Context, string) (string, bool, error) {
	return "+84912345678", true, f.err
}

func TestANotificationContactIsMappedAndAnIdThatIsNoUUIDNeverReachesTheDatabase(t *testing.T) {
	s := handler.NewUserServer(nil, nil, nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).WithContacts(fakeContacts{})
	res, err := s.GetNotificationContact(context.Background(), connect.NewRequest(&userv1.GetNotificationContactRequest{UserId: uuid.NewString()}))
	if err != nil || res.Msg.GetPhone() != "+84912345678" || !res.Msg.GetOrderEnabled() {
		t.Fatalf("%v, %v", res, err)
	}
	if _, err := s.GetNotificationContact(context.Background(), connect.NewRequest(&userv1.GetNotificationContactRequest{UserId: "x"})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a bad id: %v", err)
	}
	s.WithContacts(fakeContacts{err: model.ErrNotFound})
	if _, err := s.GetNotificationContact(context.Background(), connect.NewRequest(&userv1.GetNotificationContactRequest{UserId: uuid.NewString()})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("an account that is not active: %v", err)
	}
}
