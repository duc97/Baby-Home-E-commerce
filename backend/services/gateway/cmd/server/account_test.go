package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
)

var theExport = &userv1.ExportMyDataResponse{
	SchemaVersion: 1, ExportedAt: timestamppb.New(time.Date(2026, 10, 21, 1, 2, 3, 0, time.UTC)), Phone: "+84912340099", CreatedAt: timestamppb.New(time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)),
	Children: []*userv1.Child{theChild}, Addresses: []*userv1.Address{theAddress},
	NotificationPreferences: []*userv1.NotificationPreference{{Topic: "PROMO", Enabled: true}},
	Consents:                []*userv1.ConsentRecord{{Purpose: "TERMS", Granted: true, PolicyVersion: "2026-09-01", Source: "WEB", CreatedAt: timestamppb.New(time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC))}},
}

func (u *profileStub) ExportMyData(_ context.Context, r *connect.Request[userv1.ExportMyDataRequest]) (*connect.Response[userv1.ExportMyDataResponse], error) {
	if err := u.enter(userv1connect.UserServiceExportMyDataProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	if u.acctErr != nil {
		return nil, u.acctErr
	}
	return connect.NewResponse(theExport), nil
}

func (u *profileStub) RequestAccountDeletionOtp(_ context.Context, r *connect.Request[userv1.RequestAccountDeletionOtpRequest]) (*connect.Response[userv1.RequestAccountDeletionOtpResponse], error) {
	if err := u.enter(userv1connect.UserServiceRequestAccountDeletionOtpProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	if u.acctErr != nil {
		return nil, u.acctErr
	}
	return connect.NewResponse(&userv1.RequestAccountDeletionOtpResponse{RequestId: strings.Repeat("ab", 16)}), nil
}

func (u *profileStub) DeleteAccount(_ context.Context, r *connect.Request[userv1.DeleteAccountRequest]) (*connect.Response[userv1.DeleteAccountResponse], error) {
	if err := u.enter(userv1connect.UserServiceDeleteAccountProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	if u.acctErr != nil {
		return nil, u.acctErr
	}
	return connect.NewResponse(&userv1.DeleteAccountResponse{}), nil
}

const exportPath = "/api/v1/me/export"

func (g *profileGW) get(t *testing.T, path string, h http.Header) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, g.base+path, nil)
	for k, v := range h {
		req.Header[k] = v
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestExportIsAFileOfTheCallersDataOnly(t *testing.T) {
	g := startProfileGW(t, "dev")
	access := g.token(t, "u-1", "sid-1")
	for name, h := range map[string]http.Header{"bearer": bearer(access), "cookie": {"Cookie": {"__Host-access=" + access}}} {
		resp, body := g.get(t, exportPath, h)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", name, resp.StatusCode, body)
		}
		for k, want := range map[string]string{
			"Content-Type": "application/json; charset=utf-8", "Content-Disposition": `attachment; filename="nha-be-data-export.json"`,
			"X-Content-Type-Options": "nosniff", "Cache-Control": "no-store",
		} {
			if got := resp.Header.Get(k); got != want {
				t.Errorf("%s: %s = %q, want %q", name, k, got, want)
			}
		}
		for _, want := range []string{`"schemaVersion": 1`, `"exportedAt": "2026-10-21T01:02:03Z"`, `"phone": "+84912340099"`, `"nickname": "Bé Sóc"`,
			`"recipientName": "Mẹ"`, `"purpose": "TERMS"`, `"source": "WEB"`, `"roles": []`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: the file lacks %s:\n%s", name, want, body)
			}
		}
	}
	if c := g.user.last(); c.caller != "u-1" || c.header == "" {
		t.Errorf("user was told %+v, want the token of u-1", c)
	}
}

func TestExportRefusals(t *testing.T) {
	g := startProfileGW(t, "dev")
	access := g.token(t, "u-1", "sid-1")
	before := g.user.count(userv1connect.UserServiceExportMyDataProcedure)
	for name, tc := range map[string]struct {
		method string
		h      http.Header
		status int
	}{
		"anonymous":                             {"GET", nil, 401},
		"another site":                          {"GET", func() http.Header { h := bearer(access); h.Set("Sec-Fetch-Site", "cross-site"); return h }(), 403},
		"a cross-site navigation from a cookie": {"GET", http.Header{"Cookie": {"__Host-access=" + access}, "Sec-Fetch-Site": {"same-site"}}, 403},
		"POST":                                  {"POST", bearer(access), 405},
		"DELETE":                                {"DELETE", bearer(access), 405},
	} {
		req, _ := http.NewRequest(tc.method, g.base+exportPath, nil)
		for k, v := range tc.h {
			req.Header[k] = v
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.status {
			t.Errorf("%s: %d, want %d", name, resp.StatusCode, tc.status)
		}
	}
	if g.user.count(userv1connect.UserServiceExportMyDataProcedure) != before {
		t.Error("user was called for a refused request")
	}

	g.user.acctErr = connect.NewError(connect.CodeUnauthenticated, nil) // the session was ended
	if resp, body := g.get(t, exportPath, bearer(access)); resp.StatusCode != 401 || strings.Contains(body, "+84912340099") {
		t.Errorf("an ended session: %d %s", resp.StatusCode, body)
	}
}

func TestExportIsRateLimitedPerUserAndFailsOpenWithoutTheCache(t *testing.T) {
	g := startProfileGW(t, "dev", cachetest.Start(t, cachetest.Servers["redis"]))
	a, b := g.token(t, "u-1", "sid-1"), g.token(t, "u-2", "sid-2")
	for i := 1; i <= 3; i++ {
		if resp, _ := g.get(t, exportPath, bearer(a)); resp.StatusCode != 200 {
			t.Fatalf("export %d: %d", i, resp.StatusCode)
		}
	}
	// The limiter fails open when the cache is slow (50 ms) and then skips it for a second, which a loaded
	// machine can hit: keep asking until the bucket answers, and never assume which call that is.
	var resp *http.Response
	var body string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if resp, body = g.get(t, exportPath, bearer(a)); resp.StatusCode == 429 {
			break
		}
	}
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" || strings.Contains(body, "+84912340099") {
		t.Errorf("an export past the burst: %d %q", resp.StatusCode, body)
	}
	if resp, _ := g.get(t, exportPath, bearer(b)); resp.StatusCode != 200 {
		t.Errorf("another user: %d: one user's exports spent someone else's bucket", resp.StatusCode)
	}

	down := startProfileGW(t, "dev") // nobody listens at its cache
	for i := range 6 {
		if resp, _ := down.get(t, exportPath, bearer(down.token(t, "u-1", "sid-1"))); resp.StatusCode != 200 {
			t.Fatalf("export %d with the cache down: %d, want it let through", i+1, resp.StatusCode)
		}
	}
}

type syncWriter struct {
	mu sync.Mutex
	b  strings.Builder
}

func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}
func (w *syncWriter) String() string { w.mu.Lock(); defer w.mu.Unlock(); return w.b.String() }

func TestTheExportBodyIsNotInTheLog(t *testing.T) {
	logs := &syncWriter{}
	g := startProfileGWLogging(t, logs, "dev")
	if resp, _ := g.get(t, exportPath, bearer(g.token(t, "u-1", "sid-1"))); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	out := logs.String()
	if !strings.Contains(out, exportPath) {
		t.Fatalf("no access line for the export:\n%s", out)
	}
	for _, leak := range []string{"Bé Sóc", "Mẹ", "recipientName", "TERMS"} { // none of them is a redacted key
		if strings.Contains(out, leak) {
			t.Errorf("%q from the export body is in the log", leak)
		}
	}
}

const (
	requestDeletionMutation = `mutation { requestAccountDeletionOtp { requestId } }`
	deleteMutation          = `mutation($id: String!, $otp: String!) { deleteAccount(requestId: $id, otp: $otp) { ok userErrors { code } } }`
)

var deleteVars = map[string]any{"id": strings.Repeat("ab", 16), "otp": "123456"}

func TestAccountDeletionMutationsEndToEnd(t *testing.T) {
	g := startProfileGW(t, "dev")
	access := g.token(t, "u-1", "sid-1")
	good, _ := g.csrf.Issue("sid-1")

	// A browser needs the CSRF token like for any mutation, and user is not called without it.
	if resp, r := g.do(t, deleteMutation, deleteVars, browser(access, good, false)); resp.StatusCode != 403 || r.code() != "FORBIDDEN" || g.user.count(userv1connect.UserServiceDeleteAccountProcedure) != 0 {
		t.Errorf("without the csrf token: %d %+v", resp.StatusCode, r.Errors)
	}
	// Nobody signed in: UNAUTHENTICATED, user not called.
	if _, r := g.do(t, requestDeletionMutation, nil); r.code() != "UNAUTHENTICATED" || g.user.count(userv1connect.UserServiceRequestAccountDeletionOtpProcedure) != 0 {
		t.Errorf("anonymous: %+v", r.Errors)
	}

	resp, r := g.do(t, requestDeletionMutation, nil, browser(access, good, true))
	if resp.StatusCode != 200 || len(r.Errors) != 0 || !strings.Contains(string(r.Data["requestAccountDeletionOtp"]), strings.Repeat("ab", 16)) {
		t.Fatalf("request: %d %+v %s", resp.StatusCode, r.Errors, r.Data)
	}
	if _, r := g.do(t, deleteMutation, deleteVars, bearer(access)); len(r.Errors) != 0 || !strings.Contains(string(r.Data["deleteAccount"]), `"ok":true`) {
		t.Fatalf("delete: %+v %s", r.Errors, r.Data)
	}
	if c := g.user.last(); c.caller != "u-1" || c.proc != userv1connect.UserServiceDeleteAccountProcedure {
		t.Errorf("user was told %+v", c)
	}

	withReason := func(code connect.Code, reason string) error {
		e := connect.NewError(code, nil)
		if reason != "" {
			e.Meta().Set("Error-Reason", reason)
		}
		return e
	}
	// What the shopper can act on is a user error (backend-plan.html §3.3), and nothing was deleted.
	for name, tc := range map[string]struct {
		err  error
		code string
	}{
		"a role is held":     {withReason(connect.CodeFailedPrecondition, "ROLE_HELD"), "ROLE_HELD"},
		"a wrong code":       {withReason(connect.CodeUnauthenticated, "INVALID_OTP"), "INVALID_OTP"},
		"an unknown request": {connect.NewError(connect.CodeNotFound, nil), "OTP_EXPIRED"},
	} {
		g.user.acctErr = tc.err
		_, r := g.do(t, deleteMutation, deleteVars, bearer(access))
		if want := `{"ok":false,"userErrors":[{"code":"` + tc.code + `"}]}`; len(r.Errors) != 0 || string(r.Data["deleteAccount"]) != want {
			t.Errorf("%s: %+v %s, want %s", name, r.Errors, r.Data["deleteAccount"], want)
		}
	}
	for name, tc := range map[string]struct {
		err    error
		code   string
		reason any
	}{
		"too many codes":      {connect.NewError(connect.CodeResourceExhausted, nil), "RATE_LIMITED", nil},
		"the session is gone": {connect.NewError(connect.CodeUnauthenticated, nil), "UNAUTHENTICATED", "TOKEN_EXPIRED"},
	} {
		g.user.acctErr = tc.err
		_, r := g.do(t, deleteMutation, deleteVars, bearer(access))
		if r.code() != tc.code || len(r.Errors) != 1 || r.Errors[0].Extensions["reason"] != tc.reason {
			t.Errorf("%s: %+v, want %s", name, r.Errors, tc.code)
		}
	}
}

// After a deletion the client calls logout with the refresh token it still holds: user does not
// know it any more, and that must still be a success that clears all three cookies.
func TestLogoutAfterADeletionStillClearsEveryCookie(t *testing.T) {
	base := startWithUser(t, &userStub{})
	resp, _, _ := send(t, base, logoutPath, "application/json", "{}", withRefresh("refresh-of-a-deleted-account")...)
	if resp.StatusCode != 200 {
		t.Fatalf("logout: %d", resp.StatusCode)
	}
	for _, name := range []string{"__Host-access", "__Secure-refresh", "__Host-csrf"} {
		if c := cookieNamed(resp, name); c == nil || c.Value != "" || c.MaxAge != -1 {
			t.Errorf("%s was not cleared: %+v", name, c)
		}
	}
}
