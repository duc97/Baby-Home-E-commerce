package user_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

var (
	opts     = []byte(`{"publicKey":{"challenge":"c2lnbg"}}`) // the browser's JSON: bytes in, the same bytes out
	accessAt = time.Date(2026, 10, 21, 1, 5, 0, 0, time.UTC)
	sessAt   = time.Date(2026, 10, 21, 13, 0, 0, 0, time.UTC)
)

type adminSpy struct {
	userv1connect.UnimplementedUserServiceHandler
	err     error
	session *userv1.AdminSession
	got     any
}

func (s *adminSpy) BeginAdminRegistration(_ context.Context, r *connect.Request[userv1.BeginAdminRegistrationRequest]) (*connect.Response[userv1.BeginAdminRegistrationResponse], error) {
	s.got = r.Msg
	return connect.NewResponse(&userv1.BeginAdminRegistrationResponse{CeremonyId: "cer-1", Options: opts}), s.err
}

func (s *adminSpy) FinishAdminRegistration(_ context.Context, r *connect.Request[userv1.FinishAdminRegistrationRequest]) (*connect.Response[userv1.FinishAdminRegistrationResponse], error) {
	s.got = r.Msg
	return connect.NewResponse(&userv1.FinishAdminRegistrationResponse{}), s.err
}

func (s *adminSpy) BeginAdminLogin(context.Context, *connect.Request[userv1.BeginAdminLoginRequest]) (*connect.Response[userv1.BeginAdminLoginResponse], error) {
	return connect.NewResponse(&userv1.BeginAdminLoginResponse{CeremonyId: "cer-2", Options: opts}), s.err
}

func (s *adminSpy) FinishAdminLogin(_ context.Context, r *connect.Request[userv1.FinishAdminLoginRequest]) (*connect.Response[userv1.FinishAdminLoginResponse], error) {
	s.got = r.Msg
	return connect.NewResponse(&userv1.FinishAdminLoginResponse{Session: s.session}), s.err
}

func (s *adminSpy) RefreshAdminSession(_ context.Context, r *connect.Request[userv1.RefreshAdminSessionRequest]) (*connect.Response[userv1.RefreshAdminSessionResponse], error) {
	s.got = r.Msg
	return connect.NewResponse(&userv1.RefreshAdminSessionResponse{Session: s.session}), s.err
}

func (s *adminSpy) RevokeAdminSession(_ context.Context, r *connect.Request[userv1.RevokeAdminSessionRequest]) (*connect.Response[userv1.RevokeAdminSessionResponse], error) {
	s.got = r.Msg
	return connect.NewResponse(&userv1.RevokeAdminSessionResponse{}), s.err
}

func TestAdminCallsPassBytesTimesAndRolesThrough(t *testing.T) {
	s := &adminSpy{session: &userv1.AdminSession{AccessToken: "acc", AccessExpiresAt: timestamppb.New(accessAt), SessionToken: "ses", SessionExpiresAt: timestamppb.New(sessAt), Roles: []string{"ADMIN", "SUPPORT"}}}
	c, ctx := serve(t, s), context.Background()

	id, got, err := c.BeginAdminRegistration(ctx, "CODE")
	if err != nil || id != "cer-1" || string(got) != string(opts) || s.got.(*userv1.BeginAdminRegistrationRequest).GetEnrollCode() != "CODE" {
		t.Errorf("begin registration: %q %s %v, user got %v", id, got, err, s.got)
	}
	cred := []byte(`{"id":"x","response":{"attestationObject":"y"}}`)
	if err := c.FinishAdminRegistration(ctx, "cer-1", "123456", cred); err != nil {
		t.Fatal(err)
	}
	if m := s.got.(*userv1.FinishAdminRegistrationRequest); m.GetCeremonyId() != "cer-1" || m.GetOtp() != "123456" || string(m.GetCredential()) != string(cred) {
		t.Errorf("user got %v", m)
	}
	if id, got, err = c.BeginAdminLogin(ctx); err != nil || id != "cer-2" || string(got) != string(opts) {
		t.Errorf("begin login: %q %s %v", id, got, err)
	}
	in, err := c.FinishAdminLogin(ctx, "cer-2", cred)
	want := user.AdminSession{AccessToken: "acc", AccessExpires: accessAt, SessionToken: "ses", SessionExpires: sessAt, Roles: []string{"ADMIN", "SUPPORT"}}
	if err != nil || in.AccessToken != want.AccessToken || !in.AccessExpires.Equal(accessAt) || in.SessionToken != "ses" || !in.SessionExpires.Equal(sessAt) || !slices.Equal(in.Roles, want.Roles) {
		t.Errorf("finish login: %+v %v", in, err)
	}
	s.session.SessionToken = "" // a refresh does not rotate the session
	in, err = c.RefreshAdminSession(ctx, "ses")
	if err != nil || in.AccessToken != "acc" || in.SessionToken != "" || s.got.(*userv1.RefreshAdminSessionRequest).GetSessionToken() != "ses" {
		t.Errorf("refresh: %+v %v", in, err)
	}
	if err := c.RevokeAdminSession(ctx, "ses"); err != nil || s.got.(*userv1.RevokeAdminSessionRequest).GetSessionToken() != "ses" {
		t.Errorf("revoke: %v, user got %v", err, s.got)
	}
}

func TestAnAdminSessionWithoutAnAccessTokenIsNotSignedIn(t *testing.T) {
	s := &adminSpy{session: &userv1.AdminSession{SessionToken: "ses"}}
	c := serve(t, s)
	if _, err := c.FinishAdminLogin(context.Background(), "c", nil); !errors.Is(err, user.ErrUnavailable) {
		t.Errorf("login: %v", err)
	}
	if _, err := c.RefreshAdminSession(context.Background(), "ses"); !errors.Is(err, user.ErrUnavailable) {
		t.Errorf("refresh: %v", err)
	}
}
