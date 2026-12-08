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

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

type spyAccount struct {
	calls [][2]string // user, sid
	err   error
}

func (s *spyAccount) RequestDeletionOtp(_ context.Context, u, sid string) (string, error) {
	s.calls = append(s.calls, [2]string{u, sid})
	return "id", s.err
}

func (s *spyAccount) Delete(_ context.Context, u, sid, _, _ string) error {
	s.calls = append(s.calls, [2]string{u, sid})
	return s.err
}

func (s *spyAccount) Export(_ context.Context, u, sid string) (model.Export, error) {
	s.calls = append(s.calls, [2]string{u, sid})
	return model.Export{}, s.err
}

func accountClient(t *testing.T, v handler.TokenVerifier, spy *spyAccount) userv1connect.UserServiceClient {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(userv1connect.NewUserServiceHandler(handler.NewUserServer(fake{}, fakeSessions{}, fakeTokens{}, nil, spy, slog.New(slog.NewTextHandler(io.Discard, nil))),
		connect.WithInterceptors(handler.ForwardedUser(v))))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return userv1connect.NewUserServiceClient(http.DefaultClient, srv.URL)
}

// The sensitive RPCs need the session of the token: one without sid reaches no use case, one with it passes both on.
func TestAccountRPCsNeedASessionInTheToken(t *testing.T) {
	iss := issuer(t, 1)
	spy := &spyAccount{}
	c := accountClient(t, iss, spy)
	noSid, _ := iss.Issue("user-a", "")
	good, _ := iss.Issue("user-a", "sid-1")
	calls := map[string]func(token string) error{
		"request": func(tok string) error {
			r := connect.NewRequest(&userv1.RequestAccountDeletionOtpRequest{})
			r.Header().Set(authn.UserTokenHeader, tok)
			_, err := c.RequestAccountDeletionOtp(context.Background(), r)
			return err
		},
		"delete": func(tok string) error {
			r := connect.NewRequest(&userv1.DeleteAccountRequest{RequestId: "x", Otp: "000000"})
			r.Header().Set(authn.UserTokenHeader, tok)
			_, err := c.DeleteAccount(context.Background(), r)
			return err
		},
		"export": func(tok string) error {
			r := connect.NewRequest(&userv1.ExportMyDataRequest{})
			r.Header().Set(authn.UserTokenHeader, tok)
			_, err := c.ExportMyData(context.Background(), r)
			return err
		},
	}
	for name, call := range calls {
		if err := call(noSid); connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("%s with a token without sid: %v", name, err)
		}
		if err := call(""); connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("%s with no token: %v", name, err)
		}
	}
	if len(spy.calls) != 0 {
		t.Fatalf("a use case ran for %v without a session", spy.calls)
	}
	for name, call := range calls {
		if err := call(good); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, got := range spy.calls {
		if got != [2]string{"user-a", "sid-1"} {
			t.Errorf("use case ran for %v", got)
		}
	}
}

func TestAccountErrorsCarryTheirReasons(t *testing.T) {
	iss := issuer(t, 1)
	good, _ := iss.Issue("user-a", "sid-1")
	for name, tc := range map[string]struct {
		err    error
		code   connect.Code
		reason string
	}{
		"a role is held": {model.ErrRoleHeld, connect.CodeFailedPrecondition, "ROLE_HELD"},
		"a wrong code":   {model.ErrInvalidCode, connect.CodeUnauthenticated, "INVALID_OTP"},
		"a dead session": {model.ErrUnauthenticated, connect.CodeUnauthenticated, ""},
		"an old code":    {model.ErrExpired, connect.CodeNotFound, ""},
	} {
		c := accountClient(t, iss, &spyAccount{err: tc.err})
		r := connect.NewRequest(&userv1.DeleteAccountRequest{RequestId: "x", Otp: "000000"})
		r.Header().Set(authn.UserTokenHeader, good)
		_, err := c.DeleteAccount(context.Background(), r)
		var ce *connect.Error
		if !errors.As(err, &ce) || ce.Code() != tc.code || ce.Meta().Get(handler.ReasonHeader) != tc.reason {
			t.Errorf("%s: %v, want %v with reason %q", name, err, tc.code, tc.reason)
		}
	}
}
