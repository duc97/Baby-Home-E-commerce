package handler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"

	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
)

type fakeAdmin struct{ err error }

func (f fakeAdmin) BeginRegistration(context.Context, string) (string, []byte, error) {
	return "cer", []byte("{}"), f.err
}
func (f fakeAdmin) FinishRegistration(context.Context, string, string, []byte) error { return f.err }
func (f fakeAdmin) BeginLogin(context.Context) (string, []byte, error) {
	return "cer", []byte("{}"), f.err
}
func (f fakeAdmin) FinishLogin(context.Context, string, []byte) (service.AdminSession, error) {
	return service.AdminSession{AccessToken: "tok", Roles: []string{"ADMIN"}}, f.err
}
func (f fakeAdmin) Refresh(context.Context, string) (service.AdminSession, error) {
	return service.AdminSession{AccessToken: "tok"}, f.err
}
func (f fakeAdmin) Logout(context.Context, string) error { return f.err }
func (f fakeAdmin) BeginStepUp(context.Context, string, string, string, string, string) (string, []byte, error) {
	return "", nil, f.err
}
func (f fakeAdmin) FinishStepUp(context.Context, string, string, string, []byte) error { return f.err }
func (f fakeAdmin) ConsumeStepUp(context.Context, string, string, string, string, string, string) error {
	return f.err
}

func adminClient(t *testing.T, admin handler.AdminUseCases) userv1connect.UserServiceClient {
	t.Helper()
	s := handler.NewUserServer(fake{}, fakeSessions{}, fakeTokens{}, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).WithAdmin(admin)
	mux := http.NewServeMux()
	mux.Handle(userv1connect.NewUserServiceHandler(s))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return userv1connect.NewUserServiceClient(http.DefaultClient, srv.URL)
}

func TestAdminRPCs(t *testing.T) {
	ctx := context.Background()
	calls := map[string]func(c userv1connect.UserServiceClient) error{
		"BeginAdminRegistration": func(c userv1connect.UserServiceClient) error {
			_, err := c.BeginAdminRegistration(ctx, connect.NewRequest(&userv1.BeginAdminRegistrationRequest{}))
			return err
		},
		"FinishAdminRegistration": func(c userv1connect.UserServiceClient) error {
			_, err := c.FinishAdminRegistration(ctx, connect.NewRequest(&userv1.FinishAdminRegistrationRequest{}))
			return err
		},
		"BeginAdminLogin": func(c userv1connect.UserServiceClient) error {
			_, err := c.BeginAdminLogin(ctx, connect.NewRequest(&userv1.BeginAdminLoginRequest{}))
			return err
		},
		"FinishAdminLogin": func(c userv1connect.UserServiceClient) error {
			_, err := c.FinishAdminLogin(ctx, connect.NewRequest(&userv1.FinishAdminLoginRequest{}))
			return err
		},
		"RefreshAdminSession": func(c userv1connect.UserServiceClient) error {
			_, err := c.RefreshAdminSession(ctx, connect.NewRequest(&userv1.RefreshAdminSessionRequest{}))
			return err
		},
		"RevokeAdminSession": func(c userv1connect.UserServiceClient) error {
			_, err := c.RevokeAdminSession(ctx, connect.NewRequest(&userv1.RevokeAdminSessionRequest{}))
			return err
		},
	}
	for name, call := range calls {
		if err := call(adminClient(t, fakeAdmin{})); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		// every refusal is the same code and the same text, whatever the service found wrong
		var ce *connect.Error
		if err := call(adminClient(t, fakeAdmin{model.ErrAdminAuth})); !errors.As(err, &ce) || ce.Code() != connect.CodeUnauthenticated || ce.Message() != "sign-in failed" {
			t.Errorf("%s refused with %v", name, err)
		}
		if got := connect.CodeOf(call(adminClient(t, fakeAdmin{model.ErrUnavailable}))); got != connect.CodeUnavailable {
			t.Errorf("%s with the cache down: %v", name, got)
		}
	}
}
