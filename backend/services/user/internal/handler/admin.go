package handler

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
)

// AdminUseCases is staff sign-in (service.AdminAuth).
type AdminUseCases interface {
	BeginRegistration(ctx context.Context, code string) (ceremonyID string, options []byte, err error)
	FinishRegistration(ctx context.Context, ceremonyID, otp string, credential []byte) error
	BeginLogin(ctx context.Context) (ceremonyID string, options []byte, err error)
	FinishLogin(ctx context.Context, ceremonyID string, credential []byte) (service.AdminSession, error)
	Refresh(ctx context.Context, sessionToken string) (service.AdminSession, error)
	Logout(ctx context.Context, sessionToken string) error
	BeginStepUp(ctx context.Context, userID, sid, method, path, bodyHash string) (id string, options []byte, err error)
	FinishStepUp(ctx context.Context, userID, sid, id string, credential []byte) error
	ConsumeStepUp(ctx context.Context, userID, sid, id, method, path, bodyHash string) error
}

// WithAdmin sets staff sign-in; main always calls it (the tests that never touch the admin RPCs may skip it).
func (s *UserServer) WithAdmin(a AdminUseCases) *UserServer { s.admin = a; return s }

func adminMsg(a service.AdminSession) *userv1.AdminSession {
	return &userv1.AdminSession{AccessToken: a.AccessToken, AccessExpiresAt: timestamppb.New(a.AccessExpires),
		SessionToken: a.Session, SessionExpiresAt: timestamppb.New(a.SessionExpires), Roles: a.Roles}
}

// BeginAdminRegistration implements UserService.BeginAdminRegistration.
func (s *UserServer) BeginAdminRegistration(ctx context.Context, req *connect.Request[userv1.BeginAdminRegistrationRequest]) (*connect.Response[userv1.BeginAdminRegistrationResponse], error) {
	id, opts, err := s.admin.BeginRegistration(ctx, req.Msg.GetEnrollCode())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.BeginAdminRegistrationResponse{CeremonyId: id, Options: opts}), nil
}

// FinishAdminRegistration implements UserService.FinishAdminRegistration.
func (s *UserServer) FinishAdminRegistration(ctx context.Context, req *connect.Request[userv1.FinishAdminRegistrationRequest]) (*connect.Response[userv1.FinishAdminRegistrationResponse], error) {
	if err := s.admin.FinishRegistration(ctx, req.Msg.GetCeremonyId(), req.Msg.GetOtp(), req.Msg.GetCredential()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	telemetry.Count(ctx, "passkey_enrolled_total")
	return connect.NewResponse(&userv1.FinishAdminRegistrationResponse{}), nil
}

// BeginAdminLogin implements UserService.BeginAdminLogin.
func (s *UserServer) BeginAdminLogin(ctx context.Context, _ *connect.Request[userv1.BeginAdminLoginRequest]) (*connect.Response[userv1.BeginAdminLoginResponse], error) {
	id, opts, err := s.admin.BeginLogin(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.BeginAdminLoginResponse{CeremonyId: id, Options: opts}), nil
}

// FinishAdminLogin implements UserService.FinishAdminLogin.
func (s *UserServer) FinishAdminLogin(ctx context.Context, req *connect.Request[userv1.FinishAdminLoginRequest]) (*connect.Response[userv1.FinishAdminLoginResponse], error) {
	a, err := s.admin.FinishLogin(ctx, req.Msg.GetCeremonyId(), req.Msg.GetCredential())
	telemetry.Count(ctx, "admin_signin_total", "result", map[bool]string{true: "ok", false: "fail"}[err == nil])
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.FinishAdminLoginResponse{Session: adminMsg(a)}), nil
}

// RefreshAdminSession implements UserService.RefreshAdminSession.
func (s *UserServer) RefreshAdminSession(ctx context.Context, req *connect.Request[userv1.RefreshAdminSessionRequest]) (*connect.Response[userv1.RefreshAdminSessionResponse], error) {
	a, err := s.admin.Refresh(ctx, req.Msg.GetSessionToken())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.RefreshAdminSessionResponse{Session: adminMsg(a)}), nil
}

// RevokeAdminSession implements UserService.RevokeAdminSession.
func (s *UserServer) RevokeAdminSession(ctx context.Context, req *connect.Request[userv1.RevokeAdminSessionRequest]) (*connect.Response[userv1.RevokeAdminSessionResponse], error) {
	if err := s.admin.Logout(ctx, req.Msg.GetSessionToken()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.RevokeAdminSessionResponse{}), nil
}

// BeginStepUp implements UserService.BeginStepUp.
func (s *UserServer) BeginStepUp(ctx context.Context, req *connect.Request[userv1.BeginStepUpRequest]) (*connect.Response[userv1.BeginStepUpResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	id, opts, err := s.admin.BeginStepUp(ctx, w.userID, w.sid, req.Msg.GetMethod(), req.Msg.GetPath(), req.Msg.GetBodyHash())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.BeginStepUpResponse{Id: id, Options: opts}), nil
}

// FinishStepUp implements UserService.FinishStepUp.
func (s *UserServer) FinishStepUp(ctx context.Context, req *connect.Request[userv1.FinishStepUpRequest]) (*connect.Response[userv1.FinishStepUpResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	if err := s.admin.FinishStepUp(ctx, w.userID, w.sid, req.Msg.GetId(), req.Msg.GetCredential()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.FinishStepUpResponse{}), nil
}

// ConsumeStepUp implements UserService.ConsumeStepUp.
func (s *UserServer) ConsumeStepUp(ctx context.Context, req *connect.Request[userv1.ConsumeStepUpRequest]) (*connect.Response[userv1.ConsumeStepUpResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	if err := s.admin.ConsumeStepUp(ctx, w.userID, w.sid, req.Msg.GetId(), req.Msg.GetMethod(), req.Msg.GetPath(), req.Msg.GetBodyHash()); err != nil {
		telemetry.Count(ctx, "admin_stepup_total", "result", "rejected")
		return nil, s.toConnect(ctx, err)
	}
	telemetry.Count(ctx, "admin_stepup_total", "result", "consumed")
	return connect.NewResponse(&userv1.ConsumeStepUpResponse{}), nil
}
