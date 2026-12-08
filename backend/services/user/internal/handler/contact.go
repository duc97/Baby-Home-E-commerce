package handler

import (
	"context"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// Contacts says where to send an ACTIVE account an order message (repository.Profile); model.ErrNotFound for any other account.
type Contacts interface {
	NotificationContact(ctx context.Context, userID string) (phone string, orderEnabled bool, err error)
}

// WithContacts sets the notification contact lookup; main always calls it.
func (s *UserServer) WithContacts(c Contacts) *UserServer { s.contacts = c; return s }

// GetNotificationContact implements UserService.GetNotificationContact. It names the account by id, so only notification
// may call it (Allow); the phone goes into the answer and nowhere else.
func (s *UserServer) GetNotificationContact(ctx context.Context, req *connect.Request[userv1.GetNotificationContactRequest]) (*connect.Response[userv1.GetNotificationContactResponse], error) {
	if uuid.Validate(req.Msg.GetUserId()) != nil {
		return nil, s.toConnect(ctx, model.ErrInvalidArgument)
	}
	phone, on, err := s.contacts.NotificationContact(ctx, req.Msg.GetUserId())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.GetNotificationContactResponse{Phone: phone, OrderEnabled: on}), nil
}
