package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
)

const (
	refreshPath = "/api/v1/auth/refresh"
	logoutPath  = "/api/v1/auth/logout"
	refreshName = "__Secure-refresh"
)

func cookieNamed(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func withRefresh(tok string) []string { return []string{"Cookie", refreshName + "=" + tok} }

func isCleared(c *http.Cookie, path string, sameSite http.SameSite) bool {
	return c != nil && c.Value == "" && c.MaxAge == -1 && c.Path == path && c.Secure && c.HttpOnly && c.SameSite == sameSite && c.Domain == ""
}

func TestVerifySetsBothCookies(t *testing.T) {
	base := startWithUser(t, &userStub{})
	resp, _, raw := send(t, base, verifyPath, "application/json", verifyJSON)
	r := cookieNamed(resp, refreshName)
	if r == nil || r.Value != "refresh-1" || !r.HttpOnly || !r.Secure || r.SameSite != http.SameSiteStrictMode || r.Path != "/api/v1/auth" || r.Domain != "" ||
		r.MaxAge < 30*24*3600-60 || r.MaxAge > 30*24*3600 {
		t.Errorf("refresh cookie = %+v", r)
	}
	if strings.Contains(raw, "refresh-1") {
		t.Errorf("the refresh token is in the body: %s", raw)
	}
}

func TestRefreshRotatesAndSetsBothCookies(t *testing.T) {
	u := &userStub{}
	base := startWithUser(t, u)
	resp, e, raw := send(t, base, refreshPath, "application/json", "{}", withRefresh("refresh-1")...)
	a, r := cookieNamed(resp, "__Host-access"), cookieNamed(resp, refreshName)
	if resp.StatusCode != 200 || !e.Success || a == nil || a.Value != stubToken("tok-refreshed") || a.Path != "/" || a.SameSite != http.SameSiteLaxMode ||
		r == nil || r.Value != "refresh-2" || r.Path != "/api/v1/auth" || r.SameSite != http.SameSiteStrictMode || !r.Secure || !r.HttpOnly {
		t.Errorf("%d %s access=%+v refresh=%+v", resp.StatusCode, raw, a, r)
	}
	if strings.Contains(raw, "refresh-2") || strings.Contains(raw, stubToken("tok-refreshed")) {
		t.Errorf("a token is in the body: %s", raw)
	}
	if len(u.gotRefr) != 1 || u.gotRefr[0] != "refresh-1" {
		t.Errorf("user got %v", u.gotRefr)
	}
}

func TestRefreshReadsOnlyTheRefreshCookie(t *testing.T) {
	u := &userStub{}
	base := startWithUser(t, u)
	// no refresh cookie: 401 without asking user, and without touching the cookies
	for name, hdr := range map[string][]string{
		"nothing":            nil,
		"only an access one": {"Cookie", "__Host-access=tok", "Authorization", "Bearer refresh-1"},
	} {
		resp, e, _ := send(t, base, refreshPath, "application/json", "{}", hdr...)
		if resp.StatusCode != 401 || e.Error == nil || e.Error.Code != "UNAUTHENTICATED" || len(resp.Cookies()) != 0 || u.seen() != 0 {
			t.Errorf("%s: %d %+v cookies %v, user saw %d", name, resp.StatusCode, e, resp.Cookies(), u.seen())
		}
	}
}

func TestOnlyTheDefinitiveInvalidClearsTheCookies(t *testing.T) {
	invalid := connect.NewError(connect.CodeUnauthenticated, errors.New("invalid refresh token"))
	base := startWithUser(t, &userStub{err: invalid})
	resp, e, _ := send(t, base, refreshPath, "application/json", "{}", withRefresh("x")...)
	if resp.StatusCode != 401 || e.Error == nil || e.Error.Code != "UNAUTHENTICATED" ||
		!isCleared(cookieNamed(resp, "__Host-access"), "/", http.SameSiteLaxMode) ||
		!isCleared(cookieNamed(resp, refreshName), "/api/v1/auth", http.SameSiteStrictMode) {
		t.Errorf("invalid: %d %+v cookies %v", resp.StatusCode, e, resp.Cookies())
	}

	// everything else keeps them: the shopper may well still hold a good token
	for name, err := range map[string]error{
		"unavailable": connect.NewError(connect.CodeUnavailable, errors.New("down")),
		"internal":    connect.NewError(connect.CodeInternal, errors.New("pq: detail")),
		"limited":     connect.NewError(connect.CodeResourceExhausted, errors.New("x")),
	} {
		base := startWithUser(t, &userStub{err: err})
		resp, e, _ := send(t, base, refreshPath, "application/json", "{}", withRefresh("x")...)
		if resp.StatusCode == 401 || e.Error == nil || len(resp.Cookies()) != 0 {
			t.Errorf("%s: %d %+v cookies %v: the cookies must stay", name, resp.StatusCode, e, resp.Cookies())
		}
	}
}

func TestARefusedServiceTokenNeverClearsCookies(t *testing.T) {
	// The callee answers UNAUTHENTICATED with the X-Service-Auth marker when our service token is
	// refused: a deployment fault, not a shopper's dead session.
	base := startWithUserRefusing(t)
	resp, e, _ := send(t, base, refreshPath, "application/json", "{}", withRefresh("x")...)
	if resp.StatusCode != 503 || e.Error == nil || e.Error.Code != "UNAVAILABLE" || len(resp.Cookies()) != 0 {
		t.Errorf("%d %+v cookies %v, want 503 and no cookie change", resp.StatusCode, e, resp.Cookies())
	}
}

func TestInvalidRefreshesDoNotOpenTheBreaker(t *testing.T) {
	u := &userStub{err: connect.NewError(connect.CodeUnauthenticated, errors.New("invalid refresh token"))}
	base := startWithUser(t, u)
	for range 40 {
		send(t, base, refreshPath, "application/json", "{}", withRefresh("x")...)
	}
	u.setErr(nil)
	if resp, _, raw := send(t, base, refreshPath, "application/json", "{}", withRefresh("x")...); resp.StatusCode != 200 {
		t.Errorf("after 40 invalid tokens the next good call got %d %s: the breaker opened", resp.StatusCode, raw)
	}
}

func TestLogoutClearsBothCookiesAndAnUnknownTokenIsASuccess(t *testing.T) {
	u := &userStub{}
	base := startWithUser(t, u)
	for name, hdr := range map[string][]string{"with a token": withRefresh("refresh-1"), "without one": nil} {
		resp, e, _ := send(t, base, logoutPath, "application/json", "{}", hdr...)
		if resp.StatusCode != 200 || !e.Success ||
			!isCleared(cookieNamed(resp, "__Host-access"), "/", http.SameSiteLaxMode) ||
			!isCleared(cookieNamed(resp, refreshName), "/api/v1/auth", http.SameSiteStrictMode) {
			t.Errorf("%s: %d %+v cookies %v", name, resp.StatusCode, e, resp.Cookies())
		}
	}
	if len(u.gotRefr) != 1 || u.gotRefr[0] != "refresh-1" {
		t.Errorf("user was asked to revoke %v, want only the real token", u.gotRefr)
	}
}

func TestLogoutWhileUserIsDownSaysSoAndKeepsTheCookies(t *testing.T) {
	base := startWithUser(t, &userStub{err: connect.NewError(connect.CodeUnavailable, errors.New("down"))})
	resp, _, _ := send(t, base, logoutPath, "application/json", "{}", withRefresh("refresh-1")...)
	if resp.StatusCode != 503 || len(resp.Cookies()) != 0 {
		t.Errorf("%d cookies %v", resp.StatusCode, resp.Cookies())
	}
}

func TestRefreshAndLogoutNeedAnEmptyJSONObjectFromTheSameOrigin(t *testing.T) {
	u := &userStub{}
	base := startWithUser(t, u)
	for _, p := range []string{refreshPath, logoutPath} {
		for name, tc := range map[string]struct {
			ct, body string
			hdr      []string
			status   int
		}{
			"form post":           {"application/x-www-form-urlencoded", "a=b", nil, 415},
			"no content type":     {"", "{}", nil, 415},
			"a body with a field": {"application/json", `{"refreshToken":"x"}`, nil, 400},
			"a non-empty body":    {"application/json", `{} {}`, nil, 400},
			"cross-site":          {"application/json", "{}", []string{"Sec-Fetch-Site", "cross-site"}, 403},
			"same-site":           {"application/json", "{}", []string{"Sec-Fetch-Site", "same-site"}, 403},
			"same-origin":         {"application/json", "{}", []string{"Sec-Fetch-Site", "same-origin"}, 200},
			"no fetch metadata":   {"application/json", "{}", nil, 200},
		} {
			hdr := append(withRefresh("refresh-1"), tc.hdr...)
			resp, _, raw := send(t, base, p, tc.ct, tc.body, hdr...)
			if resp.StatusCode != tc.status {
				t.Errorf("%s %s: %d %s, want %d", p, name, resp.StatusCode, raw, tc.status)
			}
			if tc.status != 200 && len(resp.Cookies()) != 0 {
				t.Errorf("%s %s: a refused request changed cookies", p, name)
			}
		}
	}
	if got := u.seen(); got != 4 {
		t.Errorf("user saw %d calls, want only the 4 accepted ones", got)
	}
}
