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
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
)

const (
	adminSeed   = "0303030303030303030303030303030303030303030303030303030303030303"
	staffRoute  = "/admin/api/v1/staff"
	adminUserID = "0190a1b2-0000-7000-8000-000000000001"
	staffPhone  = "0901234567"
	issuedCode  = "ISSUEDENROLLCODE0123456789"
)

// mgmtStub is a user service for the staff management RPCs: it answers err, or succeeds, and keeps the X-Staff-Token each call carried.
type mgmtStub struct {
	userv1connect.UnimplementedUserServiceHandler
	mu      sync.Mutex
	err     error
	calls   int
	stepErr error         // what ConsumeStepUp answers
	hold    chan struct{} // when set, BeginAdminLogin waits for it to close
	entered chan struct{}
	token   map[string]string // procedure -> X-Staff-Token
	got     map[string]string
}

func (u *mgmtStub) setErr(err error) { u.mu.Lock(); u.err = err; u.mu.Unlock() }
func (u *mgmtStub) seen() int        { u.mu.Lock(); defer u.mu.Unlock(); return u.calls }

func (u *mgmtStub) enter(proc string, h http.Header, kv ...string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	u.token[proc] = h.Get(authn.StaffTokenHeader)
	for i := 0; i+1 < len(kv); i += 2 {
		u.got[kv[i]] = kv[i+1]
	}
	return u.err
}

func (u *mgmtStub) ListStaff(_ context.Context, r *connect.Request[userv1.ListStaffRequest]) (*connect.Response[userv1.ListStaffResponse], error) {
	if err := u.enter("list", r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.ListStaffResponse{Staff: []*userv1.StaffMember{{UserId: adminUserID, MaskedPhone: "+84 9** *** 567", Passkeys: 1,
		Roles: []*userv1.StaffRole{{Role: "ADMIN", GrantedAt: timestamppb.New(time.Unix(1700000000, 0))}}}}}), nil
}

// ResolveCustomers knows every phone but those that start with 0000: the account of "09…" is "c-09…".
func (u *mgmtStub) ResolveCustomers(_ context.Context, r *connect.Request[userv1.ResolveCustomersRequest]) (*connect.Response[userv1.ResolveCustomersResponse], error) {
	if err := u.enter("resolve", r.Header(), "phones", strings.Join(r.Msg.GetPhones(), ",")); err != nil {
		return nil, err
	}
	res := &userv1.ResolveCustomersResponse{}
	for _, p := range r.Msg.GetPhones() {
		if strings.HasPrefix(p, "0000") {
			res.Unmatched = append(res.Unmatched, p)
		} else {
			res.UserIds = append(res.UserIds, "c-"+p)
		}
	}
	return connect.NewResponse(res), nil
}

func (u *mgmtStub) AuthorizeStaff(_ context.Context, r *connect.Request[userv1.AuthorizeStaffRequest]) (*connect.Response[userv1.AuthorizeStaffResponse], error) {
	if err := u.enter("authorize", r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.AuthorizeStaffResponse{}), nil
}

func (u *mgmtStub) RevealStaffContact(_ context.Context, r *connect.Request[userv1.RevealStaffContactRequest]) (*connect.Response[userv1.RevealStaffContactResponse], error) {
	if err := u.enter("reveal", r.Header(), "reveal", r.Msg.GetUserId()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.RevealStaffContactResponse{Phone: "+84901234567", FullName: "Mai Lan"}), nil
}

func (u *mgmtStub) BeginStepUp(_ context.Context, r *connect.Request[userv1.BeginStepUpRequest]) (*connect.Response[userv1.BeginStepUpResponse], error) {
	if err := u.enter("step-begin", r.Header(), "step-begin", r.Msg.GetMethod()+" "+r.Msg.GetPath()+" "+r.Msg.GetBodyHash()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.BeginStepUpResponse{Id: "step-1", Options: []byte(`{"publicKey":{}}`)}), nil
}

func (u *mgmtStub) FinishStepUp(_ context.Context, r *connect.Request[userv1.FinishStepUpRequest]) (*connect.Response[userv1.FinishStepUpResponse], error) {
	if err := u.enter("step-finish", r.Header(), "step-finish", r.Msg.GetId()+" "+string(r.Msg.GetCredential())); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.FinishStepUpResponse{}), nil
}

func (u *mgmtStub) ConsumeStepUp(_ context.Context, r *connect.Request[userv1.ConsumeStepUpRequest]) (*connect.Response[userv1.ConsumeStepUpResponse], error) {
	m := r.Msg
	u.mu.Lock()
	err := u.stepErr
	u.mu.Unlock()
	if e := u.enter("consume", r.Header(), "consume", m.GetId()+" "+m.GetMethod()+" "+m.GetPath()+" "+m.GetBodyHash()); e != nil {
		return nil, e
	}
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.ConsumeStepUpResponse{}), nil
}

func (u *mgmtStub) BeginAdminLogin(ctx context.Context, _ *connect.Request[userv1.BeginAdminLoginRequest]) (*connect.Response[userv1.BeginAdminLoginResponse], error) {
	u.mu.Lock()
	hold, entered := u.hold, u.entered
	u.mu.Unlock()
	if entered != nil {
		entered <- struct{}{}
	}
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
		}
	}
	return connect.NewResponse(&userv1.BeginAdminLoginResponse{CeremonyId: "c", Options: []byte(`{}`)}), nil
}

func (u *mgmtStub) GrantRole(_ context.Context, r *connect.Request[userv1.GrantRoleRequest]) (*connect.Response[userv1.GrantRoleResponse], error) {
	if err := u.enter("grant", r.Header(), "phone", r.Msg.GetPhone(), "role", r.Msg.GetRole()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.GrantRoleResponse{UserId: adminUserID}), nil
}

func (u *mgmtStub) RevokeRole(_ context.Context, r *connect.Request[userv1.RevokeRoleRequest]) (*connect.Response[userv1.RevokeRoleResponse], error) {
	if err := u.enter("revoke", r.Header(), "user", r.Msg.GetUserId(), "role", r.Msg.GetRole()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.RevokeRoleResponse{}), nil
}

func (u *mgmtStub) IssueEnrollCode(_ context.Context, r *connect.Request[userv1.IssueEnrollCodeRequest]) (*connect.Response[userv1.IssueEnrollCodeResponse], error) {
	if err := u.enter("enroll", r.Header(), "user", r.Msg.GetUserId()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.IssueEnrollCodeResponse{PendingId: "pending-1"}), nil
}

func (u *mgmtStub) ListApprovals(_ context.Context, r *connect.Request[userv1.ListApprovalsRequest]) (*connect.Response[userv1.ListApprovalsResponse], error) {
	if err := u.enter("approvals", r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.ListApprovalsResponse{Approvals: []*userv1.Approval{{Id: "pending-1", Action: "role.grant", Role: "ADMIN"}}}), nil
}

func (u *mgmtStub) ApproveAction(_ context.Context, r *connect.Request[userv1.ApproveActionRequest]) (*connect.Response[userv1.ApproveActionResponse], error) {
	if err := u.enter("approve", r.Header(), "approval", r.Msg.GetId()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.ApproveActionResponse{EnrollCode: issuedCode, ExpiresAt: timestamppb.New(time.Now().Add(15 * time.Minute))}), nil
}

func (u *mgmtStub) RejectAction(_ context.Context, r *connect.Request[userv1.RejectActionRequest]) (*connect.Response[userv1.RejectActionResponse], error) {
	if err := u.enter("reject", r.Header(), "approval", r.Msg.GetId()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.RejectActionResponse{}), nil
}

type mgmtGW struct {
	public, staff string
	u             *mgmtStub
	admin         *authn.Issuer
}

// startMgmt starts the gateway against the stub; the admin keys are served unless noKeys.
func startMgmt(t *testing.T, logs io.Writer, noKeys bool) mgmtGW {
	t.Helper()
	return startMgmtWith(t, logs, noKeys, serveStub(t, &stub{}).URL)
}

// startMgmtWith is startMgmt with the catalog service at catalogURL.
func startMgmtWith(t *testing.T, logs io.Writer, noKeys bool, catalogURL string, more ...func(*Config)) mgmtGW {
	t.Helper()
	u := &mgmtStub{token: map[string]string{}, got: map[string]string{}}
	path, h := userv1connect.NewUserServiceHandler(u, connect.WithInterceptors(gatewayOnly(t, "user", userv1.File_user_v1_user_proto.Services().ByName("UserService"))))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	admin, err := authn.NewAdminIssuer(adminSeed)
	if err != nil {
		t.Fatal(err)
	}
	staffAddr := freeAddr(t)
	g := mgmtGW{staff: "http://" + staffAddr, u: u, admin: admin}
	g.public = startGatewayLogging(t, logs, func(c *Config) {
		c.UserURL = srv.URL
		c.StaffAPIAddr = staffAddr
		for _, m := range more {
			m(c)
		}
		if !noKeys {
			jwks := httptest.NewServer(admin.JWKSHandler())
			t.Cleanup(jwks.Close)
			c.UserAdminJWKSURL = jwks.URL
		}
	}, "dev", catalogURL, time.Second)
	return g
}

func (g mgmtGW) token(t *testing.T) string {
	t.Helper()
	tok, _, err := g.admin.IssueRoles(adminUserID, "sid-1", []string{"ADMIN"})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// do sends a same-origin request with the admin access cookie value cookie (none when empty).
func (g mgmtGW) do(t *testing.T, method, route, body, cookie string, header ...string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, g.staff+route, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", sameOrigin)
	req.Header.Set("X-Step-Up", "step-1") // the stub accepts any id; the dangerous routes need one, the others ignore it
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "__Host-admin-access", Value: cookie}) // #nosec G124 -- a request cookie, not one we set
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
	return resp, string(raw)
}

// ready waits until the gateway has loaded the admin keys (a valid token is 503 before that).
func (g mgmtGW) ready(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if resp, _ := g.do(t, http.MethodGet, staffRoute, "", g.token(t)); resp.StatusCode != 503 {
			return
		}
	}
	t.Fatal("the gateway never loaded the admin keys")
}

func TestStaffManagementRoutesForwardTheTokenAndTheArguments(t *testing.T) {
	g := startMgmt(t, io.Discard, false)
	g.ready(t)
	tok := g.token(t)
	resp, raw := g.do(t, http.MethodGet, staffRoute, "", tok)
	if resp.StatusCode != 200 || !strings.Contains(raw, `"maskedPhone":"+84 9** *** 567"`) || !strings.Contains(raw, `"role":"ADMIN"`) || !strings.Contains(raw, `"passkeys":1`) {
		t.Errorf("list: %d %s", resp.StatusCode, raw)
	}
	resp, raw = g.do(t, http.MethodPost, staffRoute+"/roles/grant", `{"phone":"`+staffPhone+`","role":"SUPPORT"}`, tok)
	if resp.StatusCode != 200 || !strings.Contains(raw, `"userId":"`+adminUserID+`"`) || g.u.got["phone"] != staffPhone || g.u.got["role"] != "SUPPORT" {
		t.Errorf("grant: %d %s, user got %v", resp.StatusCode, raw, g.u.got)
	}
	resp, raw = g.do(t, http.MethodPost, staffRoute+"/roles/revoke", `{"userId":"`+adminUserID+`","role":"SUPPORT"}`, tok)
	if resp.StatusCode != 200 || g.u.got["user"] != adminUserID {
		t.Errorf("revoke: %d %s, user got %v", resp.StatusCode, raw, g.u.got)
	}
	resp, raw = g.do(t, http.MethodPost, staffRoute+"/enroll-code", `{"userId":"`+adminUserID+`"}`, tok)
	if resp.StatusCode != 200 || !strings.Contains(raw, `"pendingId":"pending-1"`) || strings.Contains(raw, "enrollCode") {
		t.Errorf("enroll-code: %d %s", resp.StatusCode, raw)
	}
	resp, raw = g.do(t, http.MethodGet, staffRoute+"/approvals", "", tok)
	if resp.StatusCode != 200 || !strings.Contains(raw, `"id":"pending-1"`) || !strings.Contains(raw, `"action":"role.grant"`) {
		t.Errorf("approvals: %d %s", resp.StatusCode, raw)
	}
	resp, raw = g.do(t, http.MethodPost, staffRoute+"/approvals/pending-1/approve", `{}`, tok)
	if resp.StatusCode != 200 || !strings.Contains(raw, `"enrollCode":"`+issuedCode+`"`) || !strings.Contains(raw, `"expiresAt"`) || g.u.got["approval"] != "pending-1" {
		t.Errorf("approve: %d %s, user got %v", resp.StatusCode, raw, g.u.got)
	}
	if resp, raw = g.do(t, http.MethodPost, staffRoute+"/approvals/pending-2/reject", `{}`, tok); resp.StatusCode != 200 || g.u.got["approval"] != "pending-2" {
		t.Errorf("reject: %d %s, user got %v", resp.StatusCode, raw, g.u.got)
	}
	for proc, got := range g.u.token {
		if got != tok {
			t.Errorf("%s reached user with X-Staff-Token %q, want the cookie's token", proc, got)
		}
	}
	if len(g.u.token) != 8 { // the calls above and the step-up they each spend
		t.Errorf("%d procedures called, want 8", len(g.u.token))
	}
}

func TestRequireStaffReadsOnlyAValidAdminCookie(t *testing.T) {
	g := startMgmt(t, io.Discard, false)
	g.ready(t)
	before := g.u.seen()
	shopper, _ := authn.NewIssuer(jwtSeed)
	shopperTok, _ := shopper.Issue(adminUserID, "sid-1") // an ADMIN's own shopper token
	expired, _ := g.admin.IssueAt(adminUserID, "sid-1", time.Now().Add(-time.Hour))
	for name, tc := range map[string]struct {
		cookie string
		header []string
	}{
		"no cookie":                        {"", nil},
		"a bearer header only":             {"", []string{"Authorization", "Bearer " + g.token(t)}},
		"the staff token header":           {"", []string{authn.StaffTokenHeader, g.token(t)}},
		"an expired token":                 {expired, nil},
		"the shopper's token":              {shopperTok, nil},
		"garbage":                          {"not-a-jwt", nil},
		"a staff token and a bogus bearer": {g.token(t) + "x", []string{"Authorization", "Bearer " + g.token(t)}},
	} {
		for _, r := range []struct{ method, route string }{{http.MethodGet, staffRoute}, {http.MethodPost, staffRoute + "/roles/grant"}} {
			if resp, raw := g.do(t, r.method, r.route, `{"phone":"`+staffPhone+`","role":"SUPPORT"}`, tc.cookie, tc.header...); resp.StatusCode != 401 || len(resp.Cookies()) != 0 {
				t.Errorf("%s on %s: %d %s, cookies %v; want 401 and the cookies left alone", name, r.route, resp.StatusCode, raw, resp.Cookies())
			}
		}
	}
	if g.u.seen() != before {
		t.Errorf("user was called %d times for refused requests", g.u.seen()-before)
	}
}

func TestRequireStaffIs503WhileTheAdminKeysAreNotLoaded(t *testing.T) {
	g := startMgmt(t, io.Discard, true)
	resp, raw := g.do(t, http.MethodGet, staffRoute, "", g.token(t))
	if resp.StatusCode != 503 || g.u.seen() != 0 {
		t.Errorf("%d %s, %d calls to user", resp.StatusCode, raw, g.u.seen())
	}
}

func TestStaffManagementErrorsAreMappedFromTheRawCodes(t *testing.T) {
	g := startMgmt(t, io.Discard, false)
	g.ready(t)
	tok := g.token(t)
	with := func(code connect.Code, reason string) error {
		e := connect.NewError(code, nil)
		if reason != "" {
			e.Meta().Set("Error-Reason", reason)
		}
		return e
	}
	refused := with(connect.CodeUnauthenticated, "")
	refused.(*connect.Error).Meta().Set(authn.RefusedHeader, "refused")
	unavailable := with(connect.CodeUnavailable, "")
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"invalid":                   {with(connect.CodeInvalidArgument, ""), 400, "INVALID_REQUEST"},
		"unauthenticated":           {with(connect.CodeUnauthenticated, ""), 401, "UNAUTHENTICATED"},
		"a wrong OTP code":          {with(connect.CodeUnauthenticated, "INVALID_OTP"), 401, "UNAUTHENTICATED"},
		"forbidden":                 {with(connect.CodePermissionDenied, ""), 403, "FORBIDDEN"},
		"not found":                 {with(connect.CodeNotFound, ""), 404, "NOT_FOUND"},
		"exists":                    {with(connect.CodeAlreadyExists, ""), 409, "ALREADY_EXISTS"},
		"last admin":                {with(connect.CodeFailedPrecondition, "LAST_ADMIN"), 409, "LAST_ADMIN"},
		"a captcha":                 {with(connect.CodeFailedPrecondition, ""), 503, "UNAVAILABLE"},
		"unavailable":               {with(connect.CodeUnavailable, ""), 503, "UNAVAILABLE"},
		"internal":                  {with(connect.CodeInternal, ""), 503, "UNAVAILABLE"},
		"rate limited":              {with(connect.CodeResourceExhausted, ""), 503, "UNAVAILABLE"},
		"our service token refused": {refused, 503, "UNAVAILABLE"},
	} {
		g.u.setErr(tc.err)
		routes := []struct{ method, route, body string }{
			{http.MethodGet, staffRoute, ""},
			{http.MethodPost, staffRoute + "/roles/grant", `{"phone":"` + staffPhone + `","role":"SUPPORT"}`},
			{http.MethodPost, staffRoute + "/roles/revoke", `{"userId":"` + adminUserID + `","role":"SUPPORT"}`},
			{http.MethodPost, staffRoute + "/enroll-code", `{"userId":"` + adminUserID + `"}`},
		}
		if tc.err == unavailable || tc.err == refused { // the breaker counts these: a few calls, not a flood of them
			routes = routes[:1]
		}
		for _, r := range routes {
			if resp, raw := g.do(t, r.method, r.route, r.body, tok); resp.StatusCode != tc.status || !strings.Contains(raw, `"code":"`+tc.code+`"`) {
				t.Errorf("%s on %s: %d %s, want %d %s", name, r.route, resp.StatusCode, raw, tc.status, tc.code)
			}
		}
	}
}

func TestStaffManagementRequestRefusals(t *testing.T) {
	g := startMgmt(t, io.Discard, false)
	g.ready(t)
	tok := g.token(t)
	before := g.u.seen()
	for name, tc := range map[string]struct {
		body   string
		header []string
		status int
	}{
		"no Sec-Fetch-Site": {`{"phone":"1","role":"X"}`, []string{"Sec-Fetch-Site", ""}, 403},
		"cross-site":        {`{"phone":"1","role":"X"}`, []string{"Sec-Fetch-Site", "cross-site"}, 403},
		"not JSON":          {`{}`, []string{"Content-Type", "text/plain"}, 415},
		"unknown field":     {`{"phone":"1","role":"X","admin":true}`, nil, 400},
	} {
		if resp, raw := g.do(t, http.MethodPost, staffRoute+"/roles/grant", tc.body, tok, tc.header...); resp.StatusCode != tc.status {
			t.Errorf("%s: %d %s, want %d", name, resp.StatusCode, raw, tc.status)
		}
	}
	if g.u.seen() != before+2 { // the unknown field and the non-JSON body get as far as spending their step-up: the body is read after it
		t.Errorf("user was called %d times for refused requests, want 2", g.u.seen()-before)
	}
}

func TestStaffManagementPhoneAndEnrollCodeAreRedactedInTheAccessLog(t *testing.T) {
	logs := &syncWriter{}
	g := startMgmt(t, logs, false)
	g.ready(t)
	tok := g.token(t)
	g.do(t, http.MethodPost, staffRoute+"/roles/grant", `{"phone":"`+staffPhone+`","role":"SUPPORT"}`, tok)
	g.do(t, http.MethodPost, staffRoute+"/approvals/pending-1/approve", `{}`, tok)
	g.do(t, http.MethodGet, staffRoute, "", tok)
	time.Sleep(100 * time.Millisecond) // the access line is written after the response
	out := logs.String()
	if !strings.Contains(out, staffRoute+"/approvals/pending-1/approve") || !strings.Contains(out, "enrollCode") {
		t.Fatalf("the middleware logged no approve line:\n%s", out)
	}
	for _, leak := range []string{issuedCode, staffPhone, "9** *** 567", tok} {
		if strings.Contains(out, leak) {
			t.Errorf("%q is in the access log", leak)
		}
	}
}

func TestStaffManagementRoutesAreNotOnThePublicListener(t *testing.T) {
	g := startMgmt(t, io.Discard, false)
	g.ready(t)
	tok, before := g.token(t), g.u.seen()
	for _, r := range []struct{ method, route string }{{http.MethodGet, staffRoute}, {http.MethodPost, staffRoute + "/roles/grant"}, {http.MethodPost, staffRoute + "/enroll-code"}} {
		req, _ := http.NewRequest(r.method, g.public+r.route, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", sameOrigin)
		req.AddCookie(&http.Cookie{Name: "__Host-admin-access", Value: tok}) // #nosec G124 -- a request cookie, not one we set
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Errorf("%s %s on the public listener: %d", r.method, r.route, resp.StatusCode)
		}
	}
	if g.u.seen() != before {
		t.Errorf("user was called %d times", g.u.seen()-before)
	}
}
