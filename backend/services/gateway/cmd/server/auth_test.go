package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
)

// userStub is a user service that answers every call with err, or with a fixed success.
type userStub struct {
	userv1connect.UnimplementedUserServiceHandler

	mu      sync.Mutex
	err     error
	noToken bool // VerifyOtp answers with an empty access token
	calls   int
	gotReq  *userv1.RequestOtpRequest
	gotVerf *userv1.VerifyOtpRequest
	gotRst  *userv1.ResetPasswordRequest
	gotRefr []string // refresh tokens RefreshSession and RevokeSession received
}

func (u *userStub) setErr(err error) { u.mu.Lock(); u.err = err; u.mu.Unlock() }

func (u *userStub) enter() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	return u.err
}

func (u *userStub) RequestOtp(_ context.Context, r *connect.Request[userv1.RequestOtpRequest]) (*connect.Response[userv1.RequestOtpResponse], error) {
	u.mu.Lock()
	u.gotReq = r.Msg
	u.mu.Unlock()
	if err := u.enter(); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.RequestOtpResponse{RequestId: "0123456789abcdef0123456789abcdef"}), nil
}

func (u *userStub) VerifyOtp(_ context.Context, r *connect.Request[userv1.VerifyOtpRequest]) (*connect.Response[userv1.VerifyOtpResponse], error) {
	u.mu.Lock()
	u.gotVerf = r.Msg
	u.mu.Unlock()
	if err := u.enter(); err != nil {
		return nil, err
	}
	resp := &userv1.VerifyOtpResponse{UserId: "u-1", IsNew: true, AccessToken: u.token(), RefreshToken: "refresh-1", RefreshExpiresAt: timestamppb.New(time.Now().Add(30 * 24 * time.Hour))}
	if u.noToken {
		resp.RefreshToken = ""
	}
	return connect.NewResponse(resp), nil
}

func (u *userStub) ResetPassword(_ context.Context, r *connect.Request[userv1.ResetPasswordRequest]) (*connect.Response[userv1.ResetPasswordResponse], error) {
	u.mu.Lock()
	u.gotRst = r.Msg
	u.mu.Unlock()
	if err := u.enter(); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.ResetPasswordResponse{}), nil
}

func (u *userStub) RefreshSession(_ context.Context, r *connect.Request[userv1.RefreshSessionRequest]) (*connect.Response[userv1.RefreshSessionResponse], error) {
	u.mu.Lock()
	u.gotRefr = append(u.gotRefr, r.Msg.GetRefreshToken())
	u.mu.Unlock()
	if err := u.enter(); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.RefreshSessionResponse{AccessToken: stubToken("tok-refreshed"), RefreshToken: "refresh-2", RefreshExpiresAt: timestamppb.New(time.Now().Add(29 * 24 * time.Hour))}), nil
}

func (u *userStub) RevokeSession(_ context.Context, r *connect.Request[userv1.RevokeSessionRequest]) (*connect.Response[userv1.RevokeSessionResponse], error) {
	u.mu.Lock()
	u.gotRefr = append(u.gotRefr, r.Msg.GetRefreshToken())
	u.mu.Unlock()
	if err := u.enter(); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.RevokeSessionResponse{}), nil
}

// stubToken is a real access token for session fam-1 (user's answers carry the sid the gateway
// binds the CSRF token to); the name only makes the token distinguishable in the test.
func stubToken(name string) string {
	i, _ := authn.NewIssuer(jwtSeed)
	tok, _ := i.IssueAt(name, "fam-1", time.Now())
	return tok
}

func (u *userStub) token() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.noToken {
		return ""
	}
	return stubToken("tok-for-u-1")
}

func (u *userStub) seen() int { u.mu.Lock(); defer u.mu.Unlock(); return u.calls }

func startWithUser(t *testing.T, u *userStub) string {
	t.Helper()
	path, h := userv1connect.NewUserServiceHandler(u, connect.WithInterceptors(gatewayOnly(t, "user", userv1.File_user_v1_user_proto.Services().ByName("UserService"))))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return startGatewayWith(t, func(c *Config) { c.UserURL = srv.URL }, "dev", serveStub(t, &stub{}).URL, time.Second)
}

type envelope struct {
	Success bool                            `json:"success"`
	Data    map[string]any                  `json:"data"`
	Error   *struct{ Code, Message string } `json:"error"`
	Meta    json.RawMessage                 `json:"meta"`
}

func send(t *testing.T, base, path, contentType, body string, header ...string) (*http.Response, envelope, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var e envelope
	if err := json.Unmarshal(raw, &e); err != nil {
		t.Fatalf("%s %d: body %q is not the envelope: %v", path, resp.StatusCode, raw, err)
	}
	return resp, e, string(raw)
}

const (
	reqPath    = "/api/v1/auth/otp/request"
	verifyPath = "/api/v1/auth/otp/verify"
	reqJSON    = `{"phone":"0901234567","captchaToken":"tok","mode":"login"}`
	verifyJSON = `{"requestId":"0123456789abcdef0123456789abcdef","phone":"0901234567","otp":"123456","termsVersion":"2026-09-01","mode":"login"}`
)

func TestOTPHappyPathUsesTheEnvelopeAndIsNotCacheable(t *testing.T) {
	u := &userStub{}
	base := startWithUser(t, u)

	resp, e, _ := send(t, base, reqPath, "application/json; charset=utf-8", reqJSON)
	if resp.StatusCode != 200 || !e.Success || e.Error != nil || e.Data["requestId"] != "0123456789abcdef0123456789abcdef" || string(e.Meta) != "null" {
		t.Errorf("request: %d %+v", resp.StatusCode, e)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", resp.Header.Get("Cache-Control"))
	}
	if u.gotReq.GetPhone() != "0901234567" || u.gotReq.GetCaptchaToken() != "tok" || u.gotReq.GetMode() != userv1.AuthMode_AUTH_MODE_LOGIN {
		t.Errorf("user got %v", u.gotReq)
	}

	resp, e, raw := send(t, base, verifyPath, "application/json", verifyJSON)
	if resp.StatusCode != 200 || !e.Success || len(e.Data) != 2 || e.Data["userId"] != "u-1" || e.Data["isNew"] != true {
		t.Errorf("verify: %d %+v: want exactly userId and isNew", resp.StatusCode, e)
	}
	// The token is in the cookie, with every protection, and not in the body.
	var got *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "__Host-access" {
			got = c
		}
	}
	if got == nil || got.Name != "__Host-access" || got.Value != stubToken("tok-for-u-1") || !got.HttpOnly || !got.Secure ||
		got.SameSite != http.SameSiteLaxMode || got.Path != "/" || got.MaxAge != 900 || got.Domain != "" {
		t.Errorf("cookie = %+v", got)
	}
	if strings.Contains(raw, stubToken("tok-for-u-1")) {
		t.Errorf("the token is in the body: %s", raw)
	}
	if u.gotVerf.GetOtp() != "123456" || u.gotVerf.GetRequestId() == "" || u.gotVerf.GetTermsVersion() != "2026-09-01" {
		t.Errorf("user got %v", u.gotVerf)
	}
}

func TestTheShopperIPIsTakenOnlyFromAHeaderTheEdgeVouchesFor(t *testing.T) {
	u := &userStub{}
	base := startWithUser(t, u)
	for name, tc := range map[string]struct {
		header []string
		want   string
	}{
		"no header":          {nil, "127.0.0.1"},
		"header, no secret":  {[]string{"CF-Connecting-IP", "203.0.113.9"}, "127.0.0.1"},
		"header, wrong":      {[]string{"CF-Connecting-IP", "203.0.113.9", "X-Edge-Secret", "nope"}, "127.0.0.1"},
		"header with secret": {[]string{"CF-Connecting-IP", "203.0.113.9", "X-Edge-Secret", edgeSecret}, "203.0.113.9"},
		"v4-mapped":          {[]string{"CF-Connecting-IP", "::ffff:203.0.113.9", "X-Edge-Secret", edgeSecret}, "203.0.113.9"},
	} {
		if resp, _, _ := send(t, base, reqPath, "application/json", reqJSON, tc.header...); resp.StatusCode != 200 {
			t.Fatalf("%s: status %d", name, resp.StatusCode)
		}
		if got := u.gotReq.GetClientIp(); got != tc.want {
			t.Errorf("%s: user was told %q, want %q", name, got, tc.want)
		}
	}
}

func TestPasswordsAndNamesReachUserAndAResetSignsNobodyIn(t *testing.T) {
	u := &userStub{}
	base := startWithUser(t, u)

	resp, e, raw := send(t, base, reqPath, "application/json", `{"phone":"0901234567","captchaToken":"tok","mode":"login","password":"a long password"}`)
	if resp.StatusCode != 200 || !e.Success || u.gotReq.GetPassword() != "a long password" || u.gotReq.GetMode() != userv1.AuthMode_AUTH_MODE_LOGIN {
		t.Errorf("login request: %d %s, user got %v", resp.StatusCode, raw, u.gotReq)
	}
	if strings.Contains(raw, "a long password") {
		t.Errorf("the password is in the answer: %s", raw)
	}

	signup := `{"requestId":"0123456789abcdef0123456789abcdef","phone":"0901234567","otp":"123456","termsVersion":"2026-09-01","mode":"signup","fullName":"Mai Lan","password":"a long password","anonymousId":"anon-0123456789abcdef"}`
	if resp, e, raw := send(t, base, verifyPath, "application/json", signup); resp.StatusCode != 200 || !e.Success {
		t.Errorf("sign-up verify: %d %s", resp.StatusCode, raw)
	}
	if g := u.gotVerf; g.GetFullName() != "Mai Lan" || g.GetPassword() != "a long password" || g.GetMode() != userv1.AuthMode_AUTH_MODE_SIGN_UP || g.GetAnonymousId() != "anon-0123456789abcdef" {
		t.Errorf("user got %v", g)
	}

	reset := `{"requestId":"0123456789abcdef0123456789abcdef","phone":"0901234567","otp":"123456","mode":"reset","password":"a brand new password"}`
	resp, e, raw = send(t, base, verifyPath, "application/json", reset)
	if resp.StatusCode != 200 || !e.Success || e.Data["reset"] != true || len(resp.Cookies()) != 0 {
		t.Errorf("reset: %d %s, %d cookies: a reset must set none", resp.StatusCode, raw, len(resp.Cookies()))
	}
	if g := u.gotRst; g.GetNewPassword() != "a brand new password" || g.GetOtp() != "123456" {
		t.Errorf("user got %v", g)
	}
	if resp, e, raw := send(t, base, reqPath, "application/json", `{"phone":"0901234567","captchaToken":"tok","mode":"reset"}`); resp.StatusCode != 200 || !e.Success || u.gotReq.GetMode() != userv1.AuthMode_AUTH_MODE_RESET_PASSWORD {
		t.Errorf("reset request: %d %s", resp.StatusCode, raw)
	}
}

func TestMalformedRequestsAreRefusedBeforeUserSeesThem(t *testing.T) {
	u := &userStub{}
	base := startWithUser(t, u)
	big := `{"phone":"0901234567","captchaToken":"` + strings.Repeat("x", 5000) + `"}`
	for name, tc := range map[string]struct {
		path, contentType, body string
		status                  int
		code                    string
	}{
		"not json":                 {reqPath, "application/json", `{"phone":`, 400, "INVALID_REQUEST"},
		"unknown field":            {reqPath, "application/json", `{"phone":"0901234567","captchaToken":"t","admin":true}`, 400, "INVALID_REQUEST"},
		"trailing data":            {reqPath, "application/json", reqJSON + `{"phone":"x"}`, 400, "INVALID_REQUEST"},
		"wrong type":               {reqPath, "application/json", `{"phone":12}`, 400, "INVALID_REQUEST"},
		"empty":                    {reqPath, "application/json", ``, 400, "INVALID_REQUEST"},
		"form":                     {reqPath, "application/x-www-form-urlencoded", `phone=0901234567`, 415, "UNSUPPORTED_MEDIA_TYPE"},
		"no type":                  {reqPath, "", reqJSON, 415, "UNSUPPORTED_MEDIA_TYPE"},
		"too large":                {reqPath, "application/json", big, 413, "PAYLOAD_TOO_LARGE"},
		"verify huge":              {verifyPath, "application/json", `{"requestId":"` + strings.Repeat("a", 2000) + `"}`, 413, "PAYLOAD_TOO_LARGE"},
		"verify no terms":          {verifyPath, "application/json", `{"requestId":"0123456789abcdef0123456789abcdef","phone":"0901234567","otp":"123456"}`, 400, "INVALID_REQUEST"},
		"verify blank terms":       {verifyPath, "application/json", `{"requestId":"0123456789abcdef0123456789abcdef","phone":"0901234567","otp":"123456","termsVersion":"  "}`, 400, "INVALID_REQUEST"},
		"verify unknown terms key": {verifyPath, "application/json", `{"requestId":"0123456789abcdef0123456789abcdef","phone":"0901234567","otp":"123456","termsVersion":"2026-09-01","source":"IOS"}`, 400, "INVALID_REQUEST"},
		"request no mode":          {reqPath, "application/json", `{"phone":"0901234567","captchaToken":"tok"}`, 400, "INVALID_REQUEST"},
		"request bad mode":         {reqPath, "application/json", `{"phone":"0901234567","captchaToken":"tok","mode":"auto"}`, 400, "INVALID_REQUEST"},
		"verify no mode":           {verifyPath, "application/json", `{"requestId":"0123456789abcdef0123456789abcdef","phone":"0901234567","otp":"123456","termsVersion":"2026-09-01"}`, 400, "INVALID_REQUEST"},
		"verify unknown":           {verifyPath, "application/json", `{"requestId":"a","phone":"b","code":"123456"}`, 400, "INVALID_REQUEST"},
	} {
		resp, e, raw := send(t, base, tc.path, tc.contentType, tc.body)
		if resp.StatusCode != tc.status || e.Success || e.Error == nil || e.Error.Code != tc.code {
			t.Errorf("%s: %d %s, want %d %s", name, resp.StatusCode, raw, tc.status, tc.code)
		}
		if strings.Contains(raw, "0901234567") || strings.Contains(raw, "admin") {
			t.Errorf("%s: the answer repeats what was sent: %s", name, raw)
		}
	}
	if u.seen() != 0 {
		t.Errorf("user saw %d malformed requests", u.seen())
	}
	if resp, err := http.Get(base + reqPath); err != nil || resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET: %v, %v; want 405", resp, err)
	}
}

func TestUserAnswersBecomeOneStatusEach(t *testing.T) {
	limited := connect.NewError(connect.CodeResourceExhausted, errors.New("rate limited"))
	limited.Meta().Set("Retry-After", "60")
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"invalid":         {connect.NewError(connect.CodeInvalidArgument, errors.New("bad +84901234567")), 400, "INVALID_REQUEST"},
		"captcha":         {connect.NewError(connect.CodeFailedPrecondition, errors.New("x")), 403, "CAPTCHA_FAILED"},
		"policy":          {reasoned("POLICY_OUTDATED"), 400, "POLICY_OUTDATED"},
		"no account":      {reasoned("ACCOUNT_NOT_FOUND"), 404, "ACCOUNT_NOT_FOUND"},
		"bad credentials": {reasoned("INVALID_CREDENTIALS"), 401, "INVALID_CREDENTIALS"},
		"weak password":   {reasoned("WEAK_PASSWORD"), 400, "WEAK_PASSWORD"},
		"has account":     {reasoned("ACCOUNT_EXISTS"), 409, "ACCOUNT_EXISTS"},
		"limited":         {limited, 429, "RATE_LIMITED"},
		"wrong":           {connect.NewError(connect.CodeUnauthenticated, errors.New("x")), 400, "INVALID_OTP"},
		"expired":         {connect.NewError(connect.CodeNotFound, errors.New("x")), 410, "OTP_EXPIRED"},
		"locked":          {connect.NewError(connect.CodePermissionDenied, errors.New("x")), 403, "ACCOUNT_LOCKED"},
		"down":            {connect.NewError(connect.CodeUnavailable, errors.New("cache at redis:6379")), 503, "UNAVAILABLE"},
		"internal":        {connect.NewError(connect.CodeInternal, errors.New("pq: detail")), 503, "UNAVAILABLE"},
	} {
		u := &userStub{err: tc.err}
		base := startWithUser(t, u)
		resp, e, raw := send(t, base, verifyPath, "application/json", verifyJSON)
		if resp.StatusCode != tc.status || e.Error == nil || e.Error.Code != tc.code {
			t.Errorf("%s: %d %s, want %d %s", name, resp.StatusCode, raw, tc.status, tc.code)
		}
		if strings.Contains(raw, "901234567") || strings.Contains(raw, "redis") || strings.Contains(raw, "pq:") {
			t.Errorf("%s: user's text reached the shopper: %s", name, raw)
		}
		if len(resp.Cookies()) != 0 {
			t.Errorf("%s: a failed sign-in set a cookie", name)
		}
		if tc.status == 429 && resp.Header.Get("Retry-After") != "60" {
			t.Errorf("Retry-After = %q, want 60", resp.Header.Get("Retry-After"))
		}
	}
}

func TestSpammedWrongCodesDoNotOpenTheBreakerButARealOutageDoes(t *testing.T) {
	for _, bad := range []error{
		connect.NewError(connect.CodeUnauthenticated, errors.New("wrong")),
		connect.NewError(connect.CodeResourceExhausted, errors.New("limited")),
		connect.NewError(connect.CodeNotFound, errors.New("expired")),
		connect.NewError(connect.CodeAborted, errors.New("captcha or sender")),
	} {
		u := &userStub{err: bad}
		base := startWithUser(t, u)
		for range 40 {
			send(t, base, verifyPath, "application/json", verifyJSON)
		}
		u.setErr(nil)
		if resp, _, raw := send(t, base, verifyPath, "application/json", verifyJSON); resp.StatusCode != 200 {
			t.Errorf("after 40 × %v the next good call got %d %s: the breaker opened", connect.CodeOf(bad), resp.StatusCode, raw)
		}
	}

	u := &userStub{err: connect.NewError(connect.CodeUnavailable, errors.New("down"))}
	base := startWithUser(t, u)
	for range 40 {
		send(t, base, verifyPath, "application/json", verifyJSON)
	}
	reached := u.seen()
	if reached >= 40 {
		t.Errorf("user saw all %d calls of an outage: the breaker never opened", reached)
	}
	u.setErr(nil)
	if resp, _, _ := send(t, base, verifyPath, "application/json", verifyJSON); resp.StatusCode != 503 || u.seen() != reached {
		t.Errorf("a call during the open breaker: %d, user saw %d more", resp.StatusCode, u.seen()-reached)
	}
}

func reasoned(reason string) error {
	e := connect.NewError(connect.CodeFailedPrecondition, errors.New("x"))
	e.Meta().Set("Error-Reason", reason)
	return e
}
