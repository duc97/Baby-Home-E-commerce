package main

import (
	"context"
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
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
)

const (
	staffPrefix = "/admin/api/v1/auth/"
	webauthn    = `{"publicKey":{"challenge":"c2lnbg","user":{"id":"u1"}}}` // the browser's JSON, passed through byte for byte
	attestation = `{"id":"k1","response":{"clientDataJSON":"eA"}}`
	enrollCode  = "ENROLLSECRETCODE0123456789"
	sameOrigin  = "same-origin"
)

// staffStub is a user service for the staff RPCs: every call answers err, or succeeds.
type staffStub struct {
	userv1connect.UnimplementedUserServiceHandler
	mu     sync.Mutex
	err    error
	calls  int
	got    map[string]string // what the last call of a procedure carried
	cookie string            // the session token a refresh sends back: empty, as user's does
}

func (u *staffStub) setErr(err error) { u.mu.Lock(); u.err = err; u.mu.Unlock() }
func (u *staffStub) seen() int        { u.mu.Lock(); defer u.mu.Unlock(); return u.calls }

func (u *staffStub) enter(kv ...string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	u.got = map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		u.got[kv[i]] = kv[i+1]
	}
	return u.err
}

func (u *staffStub) session(session string) *userv1.AdminSession {
	return &userv1.AdminSession{AccessToken: "access-jwt", AccessExpiresAt: timestamppb.New(time.Now().Add(5 * time.Minute)),
		SessionToken: session, SessionExpiresAt: timestamppb.New(time.Now().Add(12 * time.Hour)), Roles: []string{"ADMIN"}}
}

func (u *staffStub) BeginAdminRegistration(_ context.Context, r *connect.Request[userv1.BeginAdminRegistrationRequest]) (*connect.Response[userv1.BeginAdminRegistrationResponse], error) {
	if err := u.enter("enroll", r.Msg.GetEnrollCode()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.BeginAdminRegistrationResponse{CeremonyId: "cer-1", Options: []byte(webauthn)}), nil
}

func (u *staffStub) FinishAdminRegistration(_ context.Context, r *connect.Request[userv1.FinishAdminRegistrationRequest]) (*connect.Response[userv1.FinishAdminRegistrationResponse], error) {
	if err := u.enter("ceremony", r.Msg.GetCeremonyId(), "otp", r.Msg.GetOtp(), "credential", string(r.Msg.GetCredential())); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.FinishAdminRegistrationResponse{}), nil
}

func (u *staffStub) BeginAdminLogin(context.Context, *connect.Request[userv1.BeginAdminLoginRequest]) (*connect.Response[userv1.BeginAdminLoginResponse], error) {
	if err := u.enter(); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.BeginAdminLoginResponse{CeremonyId: "cer-2", Options: []byte(webauthn)}), nil
}

func (u *staffStub) FinishAdminLogin(_ context.Context, r *connect.Request[userv1.FinishAdminLoginRequest]) (*connect.Response[userv1.FinishAdminLoginResponse], error) {
	if err := u.enter("ceremony", r.Msg.GetCeremonyId(), "credential", string(r.Msg.GetCredential())); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.FinishAdminLoginResponse{Session: u.session("session-token")}), nil
}

func (u *staffStub) RefreshAdminSession(_ context.Context, r *connect.Request[userv1.RefreshAdminSessionRequest]) (*connect.Response[userv1.RefreshAdminSessionResponse], error) {
	if err := u.enter("session", r.Msg.GetSessionToken()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.RefreshAdminSessionResponse{Session: u.session(u.cookie)}), nil
}

func (u *staffStub) RevokeAdminSession(_ context.Context, r *connect.Request[userv1.RevokeAdminSessionRequest]) (*connect.Response[userv1.RevokeAdminSessionResponse], error) {
	if err := u.enter("session", r.Msg.GetSessionToken()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.RevokeAdminSessionResponse{}), nil
}

type staffGW struct{ public, staff string }

func startStaff(t *testing.T, u *staffStub, logs io.Writer, cacheURL ...config.SecretFile) staffGW {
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
	issuer, err := authn.NewIssuer(jwtSeed)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(issuer.JWKSHandler())
	t.Cleanup(jwks.Close)
	staffAddr := freeAddr(t)
	public := startGatewayLogging(t, logs, func(c *Config) { c.UserURL = srv.URL; c.StaffAPIAddr = staffAddr; c.UserJWKSURL = jwks.URL }, "dev", serveStub(t, &stub{}).URL, time.Second, cacheURL...)
	return staffGW{public: public, staff: "http://" + staffAddr}
}

// post sends a same-origin JSON POST unless header overrides it; the cookies are sent as given.
func (g staffGW) post(t *testing.T, route, body string, cookies []*http.Cookie, header ...string) (*http.Response, envelope, string) {
	t.Helper()
	hs := []string{"Content-Type", "application/json", "Sec-Fetch-Site", sameOrigin}
	if len(cookies) > 0 {
		c := make([]string, len(cookies))
		for i, ck := range cookies {
			c[i] = ck.Name + "=" + ck.Value
		}
		hs = append(hs, "Cookie", strings.Join(c, "; "))
	}
	return send(t, g.staff, staffPrefix+route, "", body, append(hs, header...)...)
}

func setCookie(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

var sessionCookie = &http.Cookie{Name: "__Host-admin-session", Value: "session-token"}

func TestStaffRoutesEndToEnd(t *testing.T) {
	u := &staffStub{}
	g := startStaff(t, u, io.Discard)

	resp, e, raw := g.post(t, "register/begin", `{"enrollCode":"`+enrollCode+`"}`, nil)
	if resp.StatusCode != 200 || e.Data["ceremony"] != "cer-1" || !strings.Contains(raw, `"options":`+webauthn) || u.got["enroll"] != enrollCode {
		t.Errorf("register/begin: %d %s, user got %v", resp.StatusCode, raw, u.got)
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("headers: %v", resp.Header)
	}
	resp, _, _ = g.post(t, "register/finish", `{"ceremony":"cer-1","otp":"123456","credential":`+attestation+`}`, nil)
	if resp.StatusCode != 200 || u.got["ceremony"] != "cer-1" || u.got["otp"] != "123456" || u.got["credential"] != attestation {
		t.Errorf("register/finish: %d, user got %v", resp.StatusCode, u.got)
	}
	resp, _, raw = g.post(t, "login/begin", `{}`, nil)
	if resp.StatusCode != 200 || !strings.Contains(raw, `"ceremony":"cer-2"`) || !strings.Contains(raw, `"options":`+webauthn) {
		t.Errorf("login/begin: %d %s", resp.StatusCode, raw)
	}

	resp, e, raw = g.post(t, "login/finish", `{"ceremony":"cer-2","credential":`+attestation+`}`, nil)
	if resp.StatusCode != 200 || u.got["credential"] != attestation || e.Data["roles"].([]any)[0] != "ADMIN" || e.Data["accessExpiresAt"] == nil || e.Data["sessionExpiresAt"] == nil {
		t.Errorf("login/finish: %d %s", resp.StatusCode, raw)
	}
	if strings.Contains(raw, "access-jwt") || strings.Contains(raw, "session-token") {
		t.Errorf("a token is in the body: %s", raw)
	}
	for name, tc := range map[string]struct {
		value     string
		low, high int
	}{
		"__Host-admin-access":  {"access-jwt", 295, 300},
		"__Host-admin-session": {"session-token", 43195, 43200}, // from the response's expiry, not a constant
	} {
		c := setCookie(resp, name)
		if c == nil || c.Value != tc.value || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" || c.MaxAge < tc.low || c.MaxAge > tc.high {
			t.Errorf("%s = %+v", name, c)
		}
	}

	resp, e, raw = g.post(t, "refresh", `{}`, []*http.Cookie{sessionCookie})
	if resp.StatusCode != 200 || u.got["session"] != "session-token" || e.Data["roles"] == nil || e.Data["sessionExpiresAt"] != nil {
		t.Errorf("refresh: %d %s, user got %v", resp.StatusCode, raw, u.got)
	}
	if c := setCookie(resp, "__Host-admin-access"); c == nil || c.Value != "access-jwt" || c.MaxAge < 295 {
		t.Errorf("refresh access cookie = %+v", c)
	}
	if c := setCookie(resp, "__Host-admin-session"); c != nil { // user sends no session token: overwriting the cookie would sign staff out
		t.Errorf("refresh touched the session cookie: %+v", c)
	}

	resp, _, _ = g.post(t, "logout", `{}`, []*http.Cookie{sessionCookie})
	if resp.StatusCode != 200 || u.got["session"] != "session-token" {
		t.Errorf("logout: %d, user got %v", resp.StatusCode, u.got)
	}
	for _, name := range []string{"__Host-admin-access", "__Host-admin-session"} {
		if c := setCookie(resp, name); c == nil || c.MaxAge >= 0 {
			t.Errorf("logout left %s: %+v", name, c)
		}
	}
}

func TestStaffRequestRefusals(t *testing.T) {
	u := &staffStub{}
	g := startStaff(t, u, io.Discard)
	big := `{"ceremony":"c","credential":{"x":"` + strings.Repeat("a", 65<<10) + `"}}`
	for name, tc := range map[string]struct {
		route, body string
		header      []string
		status      int
	}{
		"no Sec-Fetch-Site":    {"login/begin", `{}`, []string{"Sec-Fetch-Site", ""}, 403}, // not a browser: refused, unlike the shoppers' routes
		"same-site":            {"login/begin", `{}`, []string{"Sec-Fetch-Site", "same-site"}, 403},
		"cross-site":           {"login/finish", `{}`, []string{"Sec-Fetch-Site", "cross-site"}, 403},
		"none (typed address)": {"refresh", `{}`, []string{"Sec-Fetch-Site", "none"}, 403},
		"not JSON":             {"login/begin", `{}`, []string{"Content-Type", "text/plain"}, 415},
		"over 64 KiB":          {"login/finish", big, nil, 413},
		"unknown field":        {"login/finish", `{"ceremony":"c","credential":{},"extra":1}`, nil, 400},
		"not an object":        {"login/begin", `[]`, nil, 400},
	} {
		if resp, _, raw := g.post(t, tc.route, tc.body, nil, tc.header...); resp.StatusCode != tc.status {
			t.Errorf("%s: %d %s, want %d", name, resp.StatusCode, raw, tc.status)
		}
	}
	if u.seen() != 0 {
		t.Errorf("user was called %d times for refused requests", u.seen())
	}
	if resp, _, _ := send(t, g.staff, staffPrefix+"login/begin", "application/json", `{}`); resp.StatusCode != 403 { // no header at all
		t.Errorf("without the header: %d", resp.StatusCode)
	}
}

func TestEveryRefusalIsTheSame401AndOtherFailuresAreTold(t *testing.T) {
	u := &staffStub{}
	g := startStaff(t, u, io.Discard)
	routes := map[string]string{
		"register/begin":  `{"enrollCode":"` + enrollCode + `"}`,
		"register/finish": `{"ceremony":"c","otp":"123456","credential":` + attestation + `}`,
		"login/finish":    `{"ceremony":"c","credential":` + attestation + `}`,
		"refresh":         `{}`,
	}
	var first string
	for _, err := range []error{
		connect.NewError(connect.CodeUnauthenticated, nil),
		connect.NewError(connect.CodePermissionDenied, nil),
		connect.NewError(connect.CodeNotFound, nil),
	} {
		u.setErr(err)
		for route, body := range routes {
			resp, e, raw := g.post(t, route, body, []*http.Cookie{sessionCookie})
			if resp.StatusCode != 401 || e.Error == nil || e.Error.Code != "SIGN_IN_FAILED" || len(resp.Header.Values("Retry-After")) != 0 {
				t.Errorf("%s with %v: %d %s", route, err, resp.StatusCode, raw)
			}
			if first == "" {
				first = raw
			}
			if raw != first {
				t.Errorf("%s with %v: body %q differs from %q", route, err, raw, first)
			}
		}
	}
	for name, tc := range map[string]struct {
		err    error
		status int
	}{
		"invalid":     {connect.NewError(connect.CodeInvalidArgument, nil), 400},
		"unavailable": {connect.NewError(connect.CodeUnavailable, nil), 503},
		"internal":    {connect.NewError(connect.CodeInternal, nil), 503},
	} {
		u.setErr(tc.err)
		if resp, _, raw := g.post(t, "register/begin", routes["register/begin"], nil); resp.StatusCode != tc.status || strings.Contains(raw, enrollCode) {
			t.Errorf("%s: %d %s, want %d", name, resp.StatusCode, raw, tc.status)
		}
	}
	limited := connect.NewError(connect.CodeResourceExhausted, nil)
	limited.Meta().Set("Retry-After", "7")
	u.setErr(limited)
	if resp, _, _ := g.post(t, "register/begin", routes["register/begin"], nil); resp.StatusCode != 429 || resp.Header.Get("Retry-After") != "7" {
		t.Errorf("a limit of user's: %d, Retry-After %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
}

func TestRefreshAndLogoutCookies(t *testing.T) {
	u := &staffStub{}
	g := startStaff(t, u, io.Discard)

	u.setErr(connect.NewError(connect.CodeUnauthenticated, nil))
	resp, _, _ := g.post(t, "refresh", `{}`, []*http.Cookie{sessionCookie})
	for _, name := range []string{"__Host-admin-access", "__Host-admin-session"} {
		if c := setCookie(resp, name); resp.StatusCode != 401 || c == nil || c.MaxAge >= 0 {
			t.Errorf("a refused refresh left %s: %d %+v", name, resp.StatusCode, c)
		}
	}
	u.setErr(connect.NewError(connect.CodeUnavailable, nil))
	if resp, _, _ := g.post(t, "refresh", `{}`, []*http.Cookie{sessionCookie}); resp.StatusCode != 503 || len(resp.Cookies()) != 0 {
		t.Errorf("refresh with user down: %d, cookies %v: the session may still be good", resp.StatusCode, resp.Cookies())
	}
	if resp, _, _ := g.post(t, "logout", `{}`, []*http.Cookie{sessionCookie}); resp.StatusCode != 503 || len(resp.Cookies()) != 0 {
		t.Errorf("logout with user down: %d, cookies %v: the revoke did not happen", resp.StatusCode, resp.Cookies())
	}

	u.setErr(nil)
	before := u.seen()
	resp, _, _ = g.post(t, "refresh", `{}`, nil) // no session cookie
	if resp.StatusCode != 401 || u.seen() != before {
		t.Errorf("refresh without a session: %d, %d calls to user", resp.StatusCode, u.seen()-before)
	}
	resp, _, _ = g.post(t, "logout", `{}`, nil)
	if c := setCookie(resp, "__Host-admin-access"); resp.StatusCode != 200 || c == nil || c.MaxAge >= 0 || u.seen() != before {
		t.Errorf("logout without a session: %d %+v, %d calls to user", resp.StatusCode, c, u.seen()-before)
	}
}

func TestStaffBeginIsLimitedPerAddressAcrossBothBeginRoutes(t *testing.T) {
	u := &staffStub{}
	g := startStaff(t, u, io.Discard, cachetest.Start(t, cachetest.Servers["redis"]))
	// Alternate the two routes until the first 429. Only the 6 s refill is assumed: a bucket of 10 must
	// let 10 through, and two separate buckets would let 20 through, so a 429 within 12 means one shared bucket.
	allowed, limited := 0, false
	for i := range 12 {
		route, body := "login/begin", `{}`
		if i%2 == 1 {
			route, body = "register/begin", `{"enrollCode":"`+enrollCode+`"}`
		}
		resp, _, raw := g.post(t, route, body, nil)
		if resp.StatusCode == 429 {
			if resp.Header.Get("Retry-After") == "" {
				t.Errorf("429 without Retry-After")
			}
			limited = true
			break
		}
		if resp.StatusCode != 200 {
			t.Fatalf("begin %d: %d %s", i+1, resp.StatusCode, raw)
		}
		allowed++
	}
	if !limited || allowed < 10 {
		t.Fatalf("%d begins allowed, limited %v: want the burst of 10, then a 429, one bucket for both routes", allowed, limited)
	}
	for _, r := range []struct{ route, body string }{{"login/begin", `{}`}, {"register/begin", `{"enrollCode":"` + enrollCode + `"}`}} {
		if resp, _, _ := g.post(t, r.route, r.body, nil); resp.StatusCode != 429 {
			t.Errorf("%s after the burst: %d", r.route, resp.StatusCode)
		}
	}
	if resp, _, _ := g.post(t, "login/begin", `{}`, nil, "X-Edge-Secret", edgeSecret, "CF-Connecting-IP", "203.0.113.9"); resp.StatusCode != 200 {
		t.Errorf("another address: %d", resp.StatusCode)
	}
	if resp, _, _ := g.post(t, "login/finish", `{"ceremony":"c","credential":{}}`, nil); resp.StatusCode != 200 { // only begin is priced
		t.Errorf("login/finish: %d", resp.StatusCode)
	}
}

func TestTheStaffRoutesExistOnTheStaffListenerOnly(t *testing.T) {
	u := &staffStub{}
	g := startStaff(t, u, io.Discard)
	if resp := statusOf(t, g.public, staffPrefix+"login/begin", "application/json", `{}`, "Sec-Fetch-Site", sameOrigin); resp != 404 {
		t.Errorf("staff route on the public listener: %d", resp)
	}
	if resp := statusOf(t, g.staff, "/api/graphql", "application/json", `{"query":"{ __typename }"}`, "Sec-Fetch-Site", sameOrigin); resp != 404 {
		t.Errorf("GraphQL on the staff listener: %d", resp)
	}
	if resp := statusOf(t, g.staff, "/api/v1/auth/otp/request", "application/json", `{}`, "Sec-Fetch-Site", sameOrigin); resp != 404 {
		t.Errorf("shopper auth on the staff listener: %d", resp)
	}
	// The public listener never reads the staff cookie. Control: a bad shopper cookie is read, and
	// cleared in the answer (once the keys have loaded: before that every token is just unchecked).
	cleared := func(name string) (bool, int) {
		req, _ := http.NewRequest(http.MethodPost, g.public+"/api/graphql", strings.NewReader(`{"query":"{ __typename }"}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: name, Value: "junk"}) // #nosec G124 -- a request cookie, not one we set
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return setCookie(resp, "__Host-access") != nil, resp.StatusCode
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if got, _ := cleared("__Host-access"); got {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the gateway never loaded the keys")
		}
	}
	if got, status := cleared("__Host-admin-access"); got || status != 200 {
		t.Errorf("the staff cookie on the public listener: %d, cleared %v", status, got)
	}
}

// statusOf is send for answers that are not the envelope (the mux's own 404).
func statusOf(t *testing.T, base, path, contentType, body string, header ...string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, base+path, strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestTheEnrollmentCodeIsNeverInTheAccessLog(t *testing.T) {
	logs := &syncWriter{}
	g := startStaff(t, &staffStub{}, logs)
	if resp, _, _ := g.post(t, "register/begin", `{"enrollCode":"`+enrollCode+`"}`, nil); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	g.post(t, "register/finish", `{"ceremony":"cer-LIVE-ID","otp":"123456","credential":{"response":"SIGNED-ASSERTION"}}`, nil)
	out := logs.String()
	if !strings.Contains(out, staffPrefix+"register/begin") || !strings.Contains(out, "enrollCode") {
		t.Fatalf("no access line with the request body:\n%s", out)
	}
	for _, leak := range []string{enrollCode, "cer-LIVE-ID", "SIGNED-ASSERTION"} {
		if strings.Contains(out, leak) {
			t.Errorf("%q is in the log:\n%s", leak, out)
		}
	}
}
