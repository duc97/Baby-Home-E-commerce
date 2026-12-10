// Package handler serves user.v1.UserService over connect-go: parse, call the service, map the
// result or the error. No business logic.
package handler

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// OTPUseCases is what the handler needs from the service layer, declared here by its consumer.
type OTPUseCases interface {
	RequestOtp(ctx context.Context, mode model.AuthMode, phone, password, clientIP, captchaToken string) (requestID string, err error)
	VerifyOtp(ctx context.Context, mode model.AuthMode, requestID, phone, code, termsVersion, fullName, password string) (userID string, isNew bool, err error)
	RecordLogin(ctx context.Context, userID, anonymousID string) error
	ResetPassword(ctx context.Context, requestID, phone, code, password string) error
}

// SessionUseCases is the refresh token side of the service layer (service.Sessions).
type SessionUseCases interface {
	Start(ctx context.Context, userID string) (token, familyID string, expires time.Time, err error)
	Refresh(ctx context.Context, token string) (userID, familyID, next string, expires time.Time, err error)
	Revoke(ctx context.Context, token string) error
}

// TokenIssuer signs the access token of a signed-in user (authn.Issuer).
type TokenIssuer interface {
	Issue(userID, sid string) (string, error)
}

// Allow says which service may call which procedure (go-common/authn: a procedure with no entry
// is refused). Only the gateway signs shoppers in. TestEveryProcedureHasAnAllowEntry keeps it complete.
var Allow = map[string][]string{
	userv1connect.UserServiceRequestOtpProcedure:    {"gateway"},
	userv1connect.UserServiceVerifyOtpProcedure:     {"gateway"},
	userv1connect.UserServiceResetPasswordProcedure: {"gateway"},

	userv1connect.UserServiceRefreshSessionProcedure: {"gateway"},
	userv1connect.UserServiceRevokeSessionProcedure:  {"gateway"},

	userv1connect.UserServiceGetProfileProcedure:                    {"gateway"},
	userv1connect.UserServiceAddChildProcedure:                      {"gateway"},
	userv1connect.UserServiceUpdateChildProcedure:                   {"gateway"},
	userv1connect.UserServiceRemoveChildProcedure:                   {"gateway"},
	userv1connect.UserServiceAddAddressProcedure:                    {"gateway"},
	userv1connect.UserServiceUpdateAddressProcedure:                 {"gateway"},
	userv1connect.UserServiceRemoveAddressProcedure:                 {"gateway"},
	userv1connect.UserServiceSetDefaultAddressProcedure:             {"gateway"},
	userv1connect.UserServiceUpdateNotificationPreferencesProcedure: {"gateway"},
	userv1connect.UserServiceSetConsentProcedure:                    {"gateway"},
	userv1connect.UserServiceListProvincesProcedure:                 {"gateway"},
	userv1connect.UserServiceListWardsProcedure:                     {"gateway"},
	userv1connect.UserServiceGetCheckoutAddressProcedure:            {"order"}, // for the shopper whose token order forwards

	userv1connect.UserServiceRequestAccountDeletionOtpProcedure: {"gateway"},
	userv1connect.UserServiceDeleteAccountProcedure:             {"gateway"},
	userv1connect.UserServiceExportMyDataProcedure:              {"gateway"},

	userv1connect.UserServiceBeginAdminRegistrationProcedure:  {"gateway"},
	userv1connect.UserServiceFinishAdminRegistrationProcedure: {"gateway"},
	userv1connect.UserServiceBeginAdminLoginProcedure:         {"gateway"},
	userv1connect.UserServiceFinishAdminLoginProcedure:        {"gateway"},
	userv1connect.UserServiceRefreshAdminSessionProcedure:     {"gateway"},
	userv1connect.UserServiceRevokeAdminSessionProcedure:      {"gateway"},

	userv1connect.UserServiceBeginStepUpProcedure:   {"gateway"},
	userv1connect.UserServiceFinishStepUpProcedure:  {"gateway"},
	userv1connect.UserServiceConsumeStepUpProcedure: {"gateway"},

	userv1connect.UserServiceListStaffProcedure:          {"gateway"},
	userv1connect.UserServiceRevealStaffContactProcedure: {"gateway"},
	userv1connect.UserServiceGrantRoleProcedure:          {"gateway"},
	userv1connect.UserServiceRevokeRoleProcedure:         {"gateway"},
	userv1connect.UserServiceIssueEnrollCodeProcedure:    {"gateway"},
	userv1connect.UserServiceListApprovalsProcedure:      {"gateway"},
	userv1connect.UserServiceApproveActionProcedure:      {"gateway"},
	userv1connect.UserServiceRejectActionProcedure:       {"gateway"},
	userv1connect.UserServiceListMyPasskeysProcedure:     {"gateway"},
	userv1connect.UserServiceRevokeMyPasskeyProcedure:    {"gateway"},
	userv1connect.UserServiceLogoutAllSessionsProcedure:  {"gateway"},
	userv1connect.UserServiceAuthorizeStaffProcedure:     {"gateway"},
	userv1connect.UserServiceResolveCustomersProcedure:   {"gateway"},
	// notification writes to the shopper of an order when it sends (B8.2): the one call that names an account by id.
	userv1connect.UserServiceGetNotificationContactProcedure: {"notification"},
}

// UserServer implements user.v1.UserService.
type UserServer struct {
	uc       OTPUseCases
	sessions SessionUseCases
	tokens   TokenIssuer
	profile  ProfileUseCases
	account  AccountUseCases
	admin    AdminUseCases // set by WithAdmin
	staff    StaffUseCases // set by WithStaff
	contacts Contacts      // set by WithContacts
	log      *slog.Logger
}

var _ userv1connect.UserServiceHandler = (*UserServer)(nil)

// NewUserServer returns the handler.
func NewUserServer(uc OTPUseCases, sessions SessionUseCases, tokens TokenIssuer, profile ProfileUseCases, account AccountUseCases, logger *slog.Logger) *UserServer {
	return &UserServer{uc: uc, sessions: sessions, tokens: tokens, profile: profile, account: account, log: logger}
}

// authMode reads the mode of an OTP call; a caller that does not say is refused.
func authMode(m userv1.AuthMode) (model.AuthMode, error) {
	switch m {
	case userv1.AuthMode_AUTH_MODE_LOGIN:
		return model.ModeLogin, nil
	case userv1.AuthMode_AUTH_MODE_SIGN_UP:
		return model.ModeSignUp, nil
	case userv1.AuthMode_AUTH_MODE_RESET_PASSWORD:
		return model.ModeReset, nil
	}
	return 0, model.ErrInvalidArgument
}

// RequestOtp implements UserService.RequestOtp.
func (s *UserServer) RequestOtp(ctx context.Context, req *connect.Request[userv1.RequestOtpRequest]) (*connect.Response[userv1.RequestOtpResponse], error) {
	mode, err := authMode(req.Msg.GetMode())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	id, err := s.uc.RequestOtp(ctx, mode, req.Msg.GetPhone(), req.Msg.GetPassword(), req.Msg.GetClientIp(), req.Msg.GetCaptchaToken())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.RequestOtpResponse{RequestId: id}), nil
}

// VerifyOtp implements UserService.VerifyOtp.
func (s *UserServer) VerifyOtp(ctx context.Context, req *connect.Request[userv1.VerifyOtpRequest]) (*connect.Response[userv1.VerifyOtpResponse], error) {
	mode, err := authMode(req.Msg.GetMode())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	id, isNew, err := s.uc.VerifyOtp(ctx, mode, req.Msg.GetRequestId(), req.Msg.GetPhone(), req.Msg.GetOtp(), req.Msg.GetTermsVersion(), req.Msg.GetFullName(), req.Msg.GetPassword())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	refresh, family, expires, err := s.sessions.Start(ctx, id)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	token, err := s.tokens.Issue(id, family)
	if err != nil {
		return nil, s.toConnect(ctx, err) // not a known error: logged, answered as INTERNAL
	}
	// Last, so only a sign-in that completed is reported; a failure is the analytics side's loss, never the shopper's.
	recordCtx, cancel := context.WithTimeout(ctx, time.Second) // a slow database must not hold the sign-in for an analytics row
	defer cancel()
	if err := s.uc.RecordLogin(recordCtx, id, req.Msg.GetAnonymousId()); err != nil {
		s.log.WarnContext(ctx, "user.logged_in not recorded", "error", err)
	}
	return connect.NewResponse(&userv1.VerifyOtpResponse{
		UserId: id, IsNew: isNew, AccessToken: token, RefreshToken: refresh, RefreshExpiresAt: timestamppb.New(expires),
	}), nil
}

// ResetPassword implements UserService.ResetPassword.
func (s *UserServer) ResetPassword(ctx context.Context, req *connect.Request[userv1.ResetPasswordRequest]) (*connect.Response[userv1.ResetPasswordResponse], error) {
	if err := s.uc.ResetPassword(ctx, req.Msg.GetRequestId(), req.Msg.GetPhone(), req.Msg.GetOtp(), req.Msg.GetNewPassword()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.ResetPasswordResponse{}), nil
}

// RefreshSession implements UserService.RefreshSession.
func (s *UserServer) RefreshSession(ctx context.Context, req *connect.Request[userv1.RefreshSessionRequest]) (*connect.Response[userv1.RefreshSessionResponse], error) {
	id, family, next, expires, err := s.sessions.Refresh(ctx, req.Msg.GetRefreshToken())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	access, err := s.tokens.Issue(id, family)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.RefreshSessionResponse{AccessToken: access, RefreshToken: next, RefreshExpiresAt: timestamppb.New(expires)}), nil
}

// RevokeSession implements UserService.RevokeSession.
func (s *UserServer) RevokeSession(ctx context.Context, req *connect.Request[userv1.RevokeSessionRequest]) (*connect.Response[userv1.RevokeSessionResponse], error) {
	if err := s.sessions.Revoke(ctx, req.Msg.GetRefreshToken()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.RevokeSessionResponse{}), nil
}

// RetryAfterHeader carries the seconds to wait on a RESOURCE_EXHAUSTED answer; ReasonHeader says
// which FAILED_PRECONDITION it is (POLICY_OUTDATED, CONSENT_REQUIRED), the code alone being shared with the captcha.
const (
	RetryAfterHeader = "Retry-After"
	ReasonHeader     = "Error-Reason"
)

// toConnect maps a service error to one connect code. Messages are fixed words, never the input
// (a phone must not travel back out), and an unexpected error is logged, not sent.
func (s *UserServer) toConnect(ctx context.Context, err error) error {
	var limited model.RateLimited
	if pe, ok := profileError(err); ok {
		return pe
	}
	switch {
	case errors.As(err, &limited):
		e := connect.NewError(connect.CodeResourceExhausted, errors.New("rate limited"))
		e.Meta().Set(RetryAfterHeader, strconv.Itoa(int(math.Ceil(limited.After.Seconds()))))
		return e
	case errors.Is(err, model.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, errors.New("invalid argument"))
	case errors.Is(err, model.ErrPolicyOutdated):
		return reasoned("POLICY_OUTDATED", "policy version outdated")
	case errors.Is(err, model.ErrConsentRequired):
		return reasoned("CONSENT_REQUIRED", "consent required")
	case errors.Is(err, model.ErrCaptcha):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("captcha refused"))
	case errors.Is(err, model.ErrExpired):
		return connect.NewError(connect.CodeNotFound, errors.New("request expired"))
	case errors.Is(err, model.ErrInvalidCode):
		e := connect.NewError(connect.CodeUnauthenticated, errors.New("wrong code"))
		e.Meta().Set(ReasonHeader, "INVALID_OTP") // tells a wrong code from a refused session in DeleteAccount; sign-in ignores it
		return e
	case errors.Is(err, model.ErrInvalidToken):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("invalid refresh token"))
	case errors.Is(err, model.ErrInvalidCredentials):
		return reasoned("INVALID_CREDENTIALS", "invalid credentials")
	case errors.Is(err, model.ErrWeakPassword):
		return reasoned("WEAK_PASSWORD", "weak password")
	case errors.Is(err, model.ErrAccountNotFound):
		return reasoned("ACCOUNT_NOT_FOUND", "account not found")
	case errors.Is(err, model.ErrAccountExists):
		return reasoned("ACCOUNT_EXISTS", "account exists")
	case errors.Is(err, model.ErrAccountLocked):
		return connect.NewError(connect.CodePermissionDenied, errors.New("account locked"))
	case errors.Is(err, model.ErrForbidden):
		return connect.NewError(connect.CodePermissionDenied, errors.New("not an admin"))
	case errors.Is(err, model.ErrRoleExists):
		return connect.NewError(connect.CodeAlreadyExists, errors.New("role held"))
	case errors.Is(err, model.ErrAdminLimit):
		return reasoned("ADMIN_LIMIT", "admin limit")
	case errors.Is(err, model.ErrLastAdmin):
		return reasoned("LAST_ADMIN", "last admin")
	case errors.Is(err, model.ErrLastPasskey):
		return reasoned("LAST_PASSKEY", "last passkey")
	case errors.Is(err, model.ErrStepUp):
		return reasoned("STEP_UP_REQUIRED", "step-up required")
	case errors.Is(err, model.ErrAdminAuth):
		return connect.NewError(connect.CodeUnauthenticated, err) // "sign-in failed", whatever was wrong
	case errors.Is(err, model.ErrTryLater):
		return connect.NewError(connect.CodeAborted, errors.New("try later"))
	case errors.Is(err, model.ErrUnavailable):
		return connect.NewError(connect.CodeUnavailable, errors.New("unavailable"))
	}
	s.log.ErrorContext(ctx, "rpc failed", "error", err)
	return connect.NewError(connect.CodeInternal, errors.New("internal error"))
}

// reasoned is a FAILED_PRECONDITION that carries its reason in a header.
func reasoned(reason, msg string) *connect.Error {
	e := connect.NewError(connect.CodeFailedPrecondition, errors.New(msg))
	e.Meta().Set(ReasonHeader, reason)
	return e
}
