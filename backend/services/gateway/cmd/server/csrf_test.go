package main

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/csrf"
)

func isCSRFCookie(c *http.Cookie) bool {
	return c != nil && c.Name == "__Host-csrf" && c.Value != "" && !c.HttpOnly && c.Secure && c.Path == "/" && c.SameSite == http.SameSiteLaxMode && c.Domain == ""
}

func TestVerifySetsThreeCookiesAndOnlyTheCSRFOneIsReadableByScripts(t *testing.T) {
	base := startWithUser(t, &userStub{})
	resp, _, raw := send(t, base, verifyPath, "application/json", verifyJSON)
	a, r, c := cookieNamed(resp, "__Host-access"), cookieNamed(resp, refreshName), cookieNamed(resp, "__Host-csrf")
	if a == nil || !a.HttpOnly || r == nil || !r.HttpOnly || !isCSRFCookie(c) {
		t.Fatalf("cookies: access=%+v refresh=%+v csrf=%+v", a, r, c)
	}
	if c.MaxAge != r.MaxAge { // the CSRF token lives as long as the session it belongs to
		t.Errorf("csrf Max-Age %d, refresh %d", c.MaxAge, r.MaxAge)
	}
	keys, _ := csrf.ParseKeys(csrfKey)
	if !keys.Valid("fam-1", c.Value) || keys.Valid("fam-2", c.Value) {
		t.Errorf("the csrf token is not bound to the session of the access token")
	}
	if strings.Contains(raw, c.Value) {
		t.Errorf("the csrf token is in the body")
	}
}

func TestRefreshReissuesTheCSRFCookieAndLogoutClearsItLikeItWasSet(t *testing.T) {
	base := startWithUser(t, &userStub{})
	resp, _, _ := send(t, base, refreshPath, "application/json", "{}", withRefresh("refresh-1")...)
	if c := cookieNamed(resp, "__Host-csrf"); !isCSRFCookie(c) {
		t.Errorf("refresh: csrf cookie = %+v", c)
	}
	resp, _, _ = send(t, base, logoutPath, "application/json", "{}", withRefresh("refresh-1")...)
	c := cookieNamed(resp, "__Host-csrf")
	if c == nil || c.Value != "" || c.MaxAge != -1 || c.Path != "/" || !c.Secure || c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Domain != "" {
		t.Errorf("logout: csrf cookie = %+v", c)
	}
}

func TestVerifyRefusesAnotherSite(t *testing.T) {
	u := &userStub{}
	base := startWithUser(t, u)
	for _, site := range []string{"cross-site", "same-site"} {
		resp, _, _ := send(t, base, verifyPath, "application/json", verifyJSON, "Sec-Fetch-Site", site)
		if resp.StatusCode != 403 || len(resp.Cookies()) != 0 || u.seen() != 0 {
			t.Errorf("%s: %d cookies %v, user saw %d", site, resp.StatusCode, resp.Cookies(), u.seen())
		}
	}
}

func TestThereIsNoGETTransport(t *testing.T) {
	base := startWithUser(t, &userStub{})
	resp, err := http.Get(base + "/api/graphql?query=mutation%7Bx%7D")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET /api/graphql = %d, want 405", resp.StatusCode)
	}
}

func TestStartupRefusesAShortOrMissingCSRFKey(t *testing.T) {
	for name, key := range map[string]string{"short": strings.Repeat("0c", 16), "not hex": strings.Repeat("zz", 32), "empty": ""} {
		cfg := Config{Env: "dev", CatalogMaxInFlight: 1, UserMaxInFlight: 1, CartMaxInFlight: 1, ServiceKey: secretOf(t, serviceKeySeed), CSRFKeys: secretOf(t, key)}
		err := serve(context.Background(), slog.New(slog.DiscardHandler), new(slog.LevelVar), cfg)
		if err == nil || !strings.Contains(err.Error(), "GATEWAY_CSRF_KEYS_FILE") || strings.Contains(err.Error(), key) && key != "" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
