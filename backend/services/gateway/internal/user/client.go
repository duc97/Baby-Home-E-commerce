// Package user is the gateway's client of the user service, for the OTP sign-in (B4.1): gRPC over
// connect-go with a deadline on every call, a bulkhead and a circuit breaker, like internal/catalog.
// Answers that are the caller's doing (wrong code, rate limited, ...) are not failures of user and
// never open the breaker: anyone can send wrong codes, and that must not take sign-in down.
package user

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/sony/gobreaker/v2"
	"golang.org/x/sync/semaphore"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/resilience"
)

// What the REST handler tells the shopper; one per answer user can give.
var (
	ErrInvalid     = errors.New("invalid argument")
	ErrCaptcha     = errors.New("captcha refused")
	ErrExpired     = errors.New("otp request expired")
	ErrWrongCode   = errors.New("wrong code")
	ErrLocked      = errors.New("account locked")
	ErrUnavailable = errors.New("user service unavailable")     // down, slow, shed, or its OTP store is down
	ErrTryLater    = errors.New("captcha check or send failed") // user is healthy: not counted by the breaker
	// ErrPolicyOutdated: the policy version is not the current one; ErrConsentRequired: CHILD_DATA
	// is not granted. Both are user's FAILED_PRECONDITION, told from the captcha by its reason header.
	ErrPolicyOutdated  = errors.New("policy version outdated")
	ErrConsentRequired = errors.New("consent required")
	// ErrAccountNotFound: a login for a phone with no account; ErrAccountExists: a sign-up for one that has
	// (user's FAILED_PRECONDITION with those reasons).
	ErrAccountNotFound = errors.New("account not found")
	ErrAccountExists   = errors.New("account exists")
	// ErrInvalidCredentials: a login whose phone is unknown or whose password is wrong or unset (one answer for all);
	// ErrWeakPassword: the password breaks the length rule (user's FAILED_PRECONDITION with those reasons).
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrWeakPassword       = errors.New("weak password")
	// ErrRoleHeld: the account holds a role, which must be revoked before it can be deleted (its reason ROLE_HELD).
	ErrRoleHeld = errors.New("account holds a role")
	// ErrBadOTP is a wrong code (user's UNAUTHENTICATED with the reason INVALID_OTP). It is also
	// ErrWrongCode, which is how sign-in reads it; the account calls tell it from a refused session by this one.
	ErrBadOTP = fmt.Errorf("%w (code)", ErrWrongCode)
	// ErrInvalidSession is the one definitive "sign in again": user refused the refresh token
	// (unknown, expired, used, revoked, locked account). Only this makes the REST handler clear
	// the shopper's cookies; every other failure keeps them. It is user's UNAUTHENTICATED, which
	// the breaker already counts as a healthy answer. A refused service token is ErrUnavailable
	// instead (mapError looks at it first), so a deployment fault never logs shoppers out.
	ErrInvalidSession = errors.New("refresh token not honoured")
)

// reasonHeader tells which FAILED_PRECONDITION user means (its handler.ReasonHeader).
const reasonHeader = "Error-Reason"

// RateLimited is user's 429; After is its retry-after.
type RateLimited struct{ After time.Duration }

func (RateLimited) Error() string { return "rate limited" }

// Client calls the user service.
type Client struct {
	rpc     userv1connect.UserServiceClient
	live    *resilience.Live // the call timeout and the breaker's trip rule, read live
	slots   *semaphore.Weighted
	breaker *gobreaker.CircuitBreaker[struct{}]
}

// Resilience bounds what a struggling user service can cost the gateway.
type Resilience struct {
	MaxInFlight int           // the bulkhead: calls beyond it fail at once
	OpenFor     time.Duration // how long the breaker rejects before probing; 5 s when zero
	Logger      *slog.Logger  // told only when the breaker changes state
}

var errIgnored = errors.New("not user's fault")

// New returns a client of the user service at baseURL; httpClient speaks cleartext HTTP/2
// (catalog.HTTPClient). The breaker opens as catalog's does: once, in the last 10 s, at least 10
// calls were judged and half failed.
func New(httpClient *http.Client, baseURL string, timeout time.Duration, r Resilience, opts ...connect.ClientOption) *Client {
	if r.OpenFor == 0 {
		r.OpenFor = 5 * time.Second
	}
	live := resilience.NewLive(timeout)
	return &Client{
		rpc:   userv1connect.NewUserServiceClient(httpClient, baseURL, append([]connect.ClientOption{connect.WithGRPC(), connect.WithInterceptors(forwardToken(), forwardStaffToken())}, opts...)...),
		live:  live,
		slots: semaphore.NewWeighted(int64(r.MaxInFlight)),
		breaker: gobreaker.NewCircuitBreaker[struct{}](gobreaker.Settings{
			Name: "user", MaxRequests: 3, Interval: 10 * time.Second, BucketPeriod: time.Second, Timeout: r.OpenFor,
			ReadyToTrip: live.Trip,
			IsExcluded:  func(err error) bool { return errors.Is(err, errIgnored) },
			OnStateChange: func(name string, from, to gobreaker.State) {
				r.Logger.Warn("circuit breaker changed state", "breaker", name, "from", from.String(), "to", to.String())
			},
		}),
	}
}

// AuthModes are the modes the REST body names, "login", "signup" and "reset".
var authModes = map[string]userv1.AuthMode{
	"login":  userv1.AuthMode_AUTH_MODE_LOGIN,
	"signup": userv1.AuthMode_AUTH_MODE_SIGN_UP,
	"reset":  userv1.AuthMode_AUTH_MODE_RESET_PASSWORD,
}

// ValidMode says whether mode is one of the REST body's three.
func ValidMode(mode string) bool { _, ok := authModes[mode]; return ok }

// RequestOtp asks user to send a code; ip is the shopper's address as the gateway trusts it. password
// is for mode "login" only (user checks it before it sends anything).
func (c *Client) RequestOtp(ctx context.Context, mode, phone, password, ip, captchaToken string) (requestID string, err error) {
	m, err := call(ctx, c, c.rpc.RequestOtp, &userv1.RequestOtpRequest{Phone: phone, ClientIp: ip, CaptchaToken: captchaToken, Mode: authModes[mode], Password: password})
	if err != nil {
		return "", err
	}
	return m.GetRequestId(), nil
}

// SignIn is what a verified code opens: the account, its access token and its first refresh token.
type SignIn struct {
	UserID         string
	IsNew          bool
	AccessToken    string
	RefreshToken   string
	RefreshExpires time.Time
}

// VerifyOtp checks a code and returns the account it opens and the tokens that sign it in.
// termsVersion is the terms text the shopper accepted by signing in; anonymousID (optional) is the id of the client, for user.logged_in.
func (c *Client) VerifyOtp(ctx context.Context, mode, requestID, phone, code, termsVersion, fullName, password, anonymousID string) (SignIn, error) {
	m, err := call(ctx, c, c.rpc.VerifyOtp, &userv1.VerifyOtpRequest{RequestId: requestID, Phone: phone, Otp: code, TermsVersion: termsVersion, Mode: authModes[mode], FullName: fullName, Password: password, AnonymousId: anonymousID})
	if err != nil {
		return SignIn{}, err
	}
	if m.GetAccessToken() == "" || m.GetRefreshToken() == "" { // never sign a shopper in with an empty cookie
		return SignIn{}, errors.Join(ErrUnavailable, errors.New("user returned no token"))
	}
	return SignIn{m.GetUserId(), m.GetIsNew(), m.GetAccessToken(), m.GetRefreshToken(), m.GetRefreshExpiresAt().AsTime()}, nil
}

// ResetPassword sets a new password with a code requested in mode "reset"; it signs nobody in.
func (c *Client) ResetPassword(ctx context.Context, requestID, phone, code, newPassword string) error {
	_, err := call(ctx, c, c.rpc.ResetPassword, &userv1.ResetPasswordRequest{RequestId: requestID, Phone: phone, Otp: code, NewPassword: newPassword})
	return err
}

// RefreshSession trades a refresh token for new access and refresh tokens, or ErrInvalidSession.
func (c *Client) RefreshSession(ctx context.Context, refreshToken string) (accessToken, next string, expires time.Time, err error) {
	m, err := call(ctx, c, c.rpc.RefreshSession, &userv1.RefreshSessionRequest{RefreshToken: refreshToken})
	if errors.Is(err, ErrWrongCode) { // user's UNAUTHENTICATED, as mapError reads it for sign-in
		return "", "", time.Time{}, ErrInvalidSession
	}
	if err != nil {
		return "", "", time.Time{}, err
	}
	if m.GetAccessToken() == "" || m.GetRefreshToken() == "" {
		return "", "", time.Time{}, errors.Join(ErrUnavailable, errors.New("user returned no token"))
	}
	return m.GetAccessToken(), m.GetRefreshToken(), m.GetRefreshExpiresAt().AsTime(), nil
}

// RevokeSession ends the session of a refresh token (logout); an unknown token is a success.
func (c *Client) RevokeSession(ctx context.Context, refreshToken string) error {
	_, err := call(ctx, c, c.rpc.RevokeSession, &userv1.RevokeSessionRequest{RefreshToken: refreshToken})
	return err
}

func call[Req, Resp any](ctx context.Context, c *Client,
	rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error), req *Req,
) (*Resp, error) {
	return callAs(ctx, c, rpc, req, mapError)
}

// callAs is call with the way a failed RPC is reported chosen by the caller; nil mapErr returns the raw error.
func callAs[Req, Resp any](ctx context.Context, c *Client,
	rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error), req *Req, mapErr func(error) error,
) (*Resp, error) {
	if !c.slots.TryAcquire(1) {
		return nil, ErrUnavailable
	}
	defer c.slots.Release(1)
	var resp *connect.Response[Resp]
	var rpcErr error
	_, err := c.breaker.Execute(func() (struct{}, error) {
		callCtx, cancel := context.WithTimeout(ctx, c.live.Timeout())
		defer cancel()
		resp, rpcErr = rpc(callCtx, connect.NewRequest(req))
		return struct{}{}, verdict(ctx, rpcErr)
	})
	switch {
	case errors.Is(err, gobreaker.ErrOpenState), errors.Is(err, gobreaker.ErrTooManyRequests):
		return nil, ErrUnavailable
	case rpcErr != nil && mapErr == nil:
		return nil, rpcErr
	case rpcErr != nil:
		return nil, mapErr(rpcErr)
	}
	return resp.Msg, nil
}

// verdict is what the breaker learns: only user being unreachable or too slow is a failure. Every
// code user answers a bad request with is not, RESOURCE_EXHAUSTED (its limits) included: it is
// the answer of a healthy service. UNAVAILABLE is failure, even when user sends it for its cache
// being down: every call fails then, and shedding fast is right.
func verdict(parent context.Context, err error) error {
	if err == nil {
		return nil
	}
	if authn.Refused(err) { // our service token was refused: a deployment fault, counted whatever the code
		return err
	}
	switch code := connect.CodeOf(err); {
	case code == connect.CodeCanceled:
		return errIgnored
	case code == connect.CodeDeadlineExceeded:
		if parent.Err() == nil { // our own timeout fired: user is slow
			return err
		}
		return errIgnored
	case code == connect.CodeResourceExhausted && connect.IsWireError(err):
		return errIgnored
	case code == connect.CodeUnavailable, !connect.IsWireError(err):
		return err
	}
	return nil
}

// mapError turns a gRPC failure into this package's errors. Anything else (INTERNAL, an error
// connect made up locally) is unavailable to the shopper and kept for the log.
func mapError(err error) error {
	var ce *connect.Error
	if authn.Refused(err) { // before the codes: they would read as a wrong code or a locked account
		return errors.Join(ErrUnavailable, err)
	}
	if !errors.As(err, &ce) || !connect.IsWireError(err) {
		return errors.Join(ErrUnavailable, err)
	}
	switch ce.Code() {
	case connect.CodeInvalidArgument:
		return ErrInvalid
	case connect.CodeFailedPrecondition:
		switch ce.Meta().Get(reasonHeader) {
		case "POLICY_OUTDATED":
			return ErrPolicyOutdated
		case "CONSENT_REQUIRED":
			return ErrConsentRequired
		case "ACCOUNT_NOT_FOUND":
			return ErrAccountNotFound
		case "ACCOUNT_EXISTS":
			return ErrAccountExists
		case "INVALID_CREDENTIALS":
			return ErrInvalidCredentials
		case "WEAK_PASSWORD":
			return ErrWeakPassword
		case "ROLE_HELD":
			return ErrRoleHeld
		}
		return ErrCaptcha
	case connect.CodeNotFound:
		return ErrExpired
	case connect.CodeUnauthenticated:
		if ce.Meta().Get(reasonHeader) == "INVALID_OTP" {
			return ErrBadOTP
		}
		return ErrWrongCode
	case connect.CodePermissionDenied:
		return ErrLocked
	case connect.CodeAborted:
		return ErrTryLater
	case connect.CodeResourceExhausted:
		secs, _ := strconv.Atoi(ce.Meta().Get("Retry-After"))
		return RateLimited{After: time.Duration(max(secs, 1)) * time.Second}
	case connect.CodeCanceled:
		return context.Canceled
	}
	return errors.Join(ErrUnavailable, err)
}

// WithTunables makes the client read its call timeout and breaker trip rule from get at every call (the config service's),
// instead of the fixed ones. Call it before the client serves.
func (c *Client) WithTunables(get func() resilience.Upstream) *Client {
	c.live.Follow(get)
	return c
}
