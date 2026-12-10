package handler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

type fake struct{ err error }

func (f fake) RequestOtp(context.Context, model.AuthMode, string, string, string, string) (string, error) {
	return "rid", f.err
}
func (f fake) VerifyOtp(context.Context, model.AuthMode, string, string, string, string, string, string) (string, bool, error) {
	return "uid", true, f.err
}

func (f fake) RecordLogin(context.Context, string, string) error { return nil }

func (f fake) ResetPassword(context.Context, string, string, string, string) error { return f.err }

type fakeSessions struct{ err error }

func (f fakeSessions) Start(context.Context, string) (string, string, time.Time, error) {
	return "refresh-1", "fam-1", time.Unix(1_900_000_000, 0), f.err
}

func (f fakeSessions) Refresh(context.Context, string) (string, string, string, time.Time, error) {
	return "uid", "fam-1", "refresh-2", time.Unix(1_900_000_000, 0), f.err
}
func (f fakeSessions) Revoke(context.Context, string) error { return f.err }

func client(t *testing.T, err error) userv1connect.UserServiceClient {
	t.Helper()
	srv := httptest.NewServer(mount(fake{err}))
	t.Cleanup(srv.Close)
	return userv1connect.NewUserServiceClient(http.DefaultClient, srv.URL)
}

type fakeTokens struct{ err error }

func (f fakeTokens) Issue(userID, sid string) (string, error) {
	return "tok-" + userID + "-" + sid, f.err
}

func mount(uc handler.OTPUseCases, opts ...connect.HandlerOption) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(userv1connect.NewUserServiceHandler(handler.NewUserServer(uc, fakeSessions{}, fakeTokens{}, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil))), opts...))
	return mux
}

func TestErrorsMapToOneCodeEach(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want connect.Code
	}{
		{model.ErrInvalidArgument, connect.CodeInvalidArgument},
		{model.ErrCaptcha, connect.CodeFailedPrecondition},
		{model.ErrPolicyOutdated, connect.CodeFailedPrecondition},
		{model.ErrConsentRequired, connect.CodeFailedPrecondition},
		{model.ErrExpired, connect.CodeNotFound},
		{model.ErrInvalidCode, connect.CodeUnauthenticated},
		{model.ErrAccountLocked, connect.CodePermissionDenied},
		{model.ErrInvalidToken, connect.CodeUnauthenticated},
		{model.ErrUnavailable, connect.CodeUnavailable},
		{model.ErrTryLater, connect.CodeAborted},
		{model.RateLimited{After: 61500 * time.Millisecond}, connect.CodeResourceExhausted},
		{errors.New("pq: secret detail +84901000001"), connect.CodeInternal},
	} {
		_, err := client(t, tc.err).VerifyOtp(context.Background(), connect.NewRequest(&userv1.VerifyOtpRequest{Mode: userv1.AuthMode_AUTH_MODE_LOGIN}))
		if connect.CodeOf(err) != tc.want {
			t.Errorf("%v → %v, want %v", tc.err, connect.CodeOf(err), tc.want)
		}
		var ce *connect.Error
		if errors.As(err, &ce) && (tc.want == connect.CodeInternal) && ce.Message() == tc.err.Error() {
			t.Errorf("an internal error's text reached the caller: %q", ce.Message())
		}
		// FAILED_PRECONDITION is shared with the captcha: the reason header is what tells them apart.
		reason := map[error]string{model.ErrPolicyOutdated: "POLICY_OUTDATED", model.ErrConsentRequired: "CONSENT_REQUIRED", model.ErrInvalidCode: "INVALID_OTP"}[tc.err]
		if got := ce.Meta().Get(handler.ReasonHeader); got != reason {
			t.Errorf("%v → reason %q, want %q", tc.err, got, reason)
		}
		if tc.want == connect.CodeResourceExhausted && ce.Meta().Get(handler.RetryAfterHeader) != "62" {
			t.Errorf("retry-after = %q, want 62 (rounded up)", ce.Meta().Get(handler.RetryAfterHeader))
		}
	}
}

func TestSuccess(t *testing.T) {
	c := client(t, nil)
	r, err := c.RequestOtp(context.Background(), connect.NewRequest(&userv1.RequestOtpRequest{Mode: userv1.AuthMode_AUTH_MODE_LOGIN}))
	if err != nil || r.Msg.GetRequestId() != "rid" {
		t.Errorf("RequestOtp = %v, %v", r, err)
	}
	v, err := c.VerifyOtp(context.Background(), connect.NewRequest(&userv1.VerifyOtpRequest{Mode: userv1.AuthMode_AUTH_MODE_LOGIN}))
	if err != nil || v.Msg.GetUserId() != "uid" || !v.Msg.GetIsNew() || v.Msg.GetAccessToken() != "tok-uid-fam-1" ||
		v.Msg.GetRefreshToken() != "refresh-1" || v.Msg.GetRefreshExpiresAt().AsTime().Unix() != 1_900_000_000 {
		t.Errorf("VerifyOtp = %v, %v", v, err)
	}
}

func TestRefreshAndRevoke(t *testing.T) {
	c := client(t, nil)
	r, err := c.RefreshSession(context.Background(), connect.NewRequest(&userv1.RefreshSessionRequest{}))
	if err != nil || r.Msg.GetAccessToken() != "tok-uid-fam-1" || r.Msg.GetRefreshToken() != "refresh-2" {
		t.Errorf("RefreshSession = %v, %v", r, err)
	}
	if _, err := c.RevokeSession(context.Background(), connect.NewRequest(&userv1.RevokeSessionRequest{})); err != nil {
		t.Errorf("RevokeSession: %v", err)
	}
	// reuse and a plain invalid token are the same answer, so a caller cannot tell them apart
	mux := http.NewServeMux()
	mux.Handle(userv1connect.NewUserServiceHandler(handler.NewUserServer(fake{}, fakeSessions{model.ErrInvalidToken}, fakeTokens{}, nil, nil, slog.New(slog.DiscardHandler))))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	_, err = userv1connect.NewUserServiceClient(http.DefaultClient, srv.URL).RefreshSession(context.Background(), connect.NewRequest(&userv1.RefreshSessionRequest{}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("invalid token → %v", connect.CodeOf(err))
	}
}

// loginRecorder is a fake that remembers the sign-ins reported to the analytics side.
type loginRecorder struct {
	fake
	calls  []string
	record error
}

func (l *loginRecorder) RecordLogin(_ context.Context, userID, anonymousID string) error {
	l.calls = append(l.calls, userID+"/"+anonymousID)
	return l.record
}

func verifyWith(t *testing.T, l *loginRecorder) (*connect.Response[userv1.VerifyOtpResponse], error) {
	t.Helper()
	srv := httptest.NewServer(mount(l))
	t.Cleanup(srv.Close)
	return userv1connect.NewUserServiceClient(http.DefaultClient, srv.URL).VerifyOtp(context.Background(),
		connect.NewRequest(&userv1.VerifyOtpRequest{Mode: userv1.AuthMode_AUTH_MODE_LOGIN, AnonymousId: "anon-0123456789abcdef"}))
}

// A completed sign-in is reported with the anonymous_id the client gave; one that failed is not; a failed report never fails the sign-in.
func TestSignInIsReportedToAnalytics(t *testing.T) {
	ok := &loginRecorder{}
	if _, err := verifyWith(t, ok); err != nil || len(ok.calls) != 1 || ok.calls[0] != "uid/anon-0123456789abcdef" {
		t.Errorf("completed sign-in: err %v, calls %v", err, ok.calls)
	}
	refused := &loginRecorder{fake: fake{err: model.ErrInvalidCode}}
	if _, err := verifyWith(t, refused); err == nil || len(refused.calls) != 0 {
		t.Errorf("refused sign-in: err %v, calls %v", err, refused.calls)
	}
	broken := &loginRecorder{record: errors.New("outbox is down")}
	if v, err := verifyWith(t, broken); err != nil || v.Msg.GetAccessToken() == "" {
		t.Errorf("failed report: err %v, answer %v: the shopper must still be signed in", err, v)
	}
}
