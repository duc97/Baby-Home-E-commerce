package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

const jwtSeed = "0202020202020202020202020202020202020202020202020202020202020202"

// signedIn is a running gateway whose keys come from a JWKS server the test can stop, plus the
// issuer that makes tokens it accepts.
type signedIn struct {
	base   string
	issuer *authn.Issuer
	jwks   *httptest.Server
	logs   *syncBuffer
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func startSignedIn(t *testing.T) *signedIn {
	t.Helper()
	issuer, err := authn.NewIssuer(jwtSeed)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(issuer.JWKSHandler())
	t.Cleanup(jwks.Close)
	s := &signedIn{issuer: issuer, jwks: jwks, logs: &syncBuffer{}}
	s.base = startGatewayLogging(t, s.logs, func(c *Config) { c.UserJWKSURL = jwks.URL }, "dev", serveStub(t, &stub{}).URL, time.Second)
	good, _ := issuer.Issue("warmup", "sid-1")
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) { // the keys load in the background
		if resp, _ := s.viewer(t, http.Header{"Authorization": {"Bearer " + good}}); resp.StatusCode == http.StatusOK {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatal("the gateway never loaded the keys")
		}
	}
}

type viewerReply struct {
	Data struct {
		Viewer     *struct{ ID string }  `json:"viewer"`
		Categories []struct{ ID string } `json:"categories"`
	} `json:"data"`
	Errors []struct {
		Message    string         `json:"message"`
		Extensions map[string]any `json:"extensions"`
	} `json:"errors"`
}

// viewer asks `{ viewer { id } categories { id } }` with the given headers: the second field is public.
func (s *signedIn) viewer(t *testing.T, h http.Header) (*http.Response, viewerReply) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"query": `{ viewer { id } categories(locale: EN) { id } }`})
	req, _ := http.NewRequest(http.MethodPost, s.base+"/api/graphql", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range h {
		req.Header[k] = v
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var r viewerReply
	_ = json.Unmarshal(raw, &r)
	return resp, r
}

func bearer(tok string) http.Header { return http.Header{"Authorization": {"Bearer " + tok}} }
func cookie(tok string) http.Header { return http.Header{"Cookie": {session.CookieName + "=" + tok}} }

func TestATokenInTheCookieOrTheHeaderSignsTheShopperIn(t *testing.T) {
	s := startSignedIn(t)
	tok, _ := s.issuer.Issue("u-42", "sid-1")
	for name, h := range map[string]http.Header{"cookie": cookie(tok), "header": bearer(tok)} {
		resp, r := s.viewer(t, h)
		if resp.StatusCode != http.StatusOK || r.Data.Viewer == nil || r.Data.Viewer.ID != "u-42" || len(r.Errors) != 0 {
			t.Errorf("%s: %d %+v", name, resp.StatusCode, r)
		}
	}
}

func TestNoTokenIsAnAnonymousShopper(t *testing.T) {
	s := startSignedIn(t)
	resp, r := s.viewer(t, nil)
	if resp.StatusCode != http.StatusOK || r.Data.Viewer != nil || len(r.Errors) != 0 || len(r.Data.Categories) != 1 {
		t.Errorf("anonymous: %d %+v", resp.StatusCode, r)
	}
}

func TestTheHeaderWinsAndOnlyBearerIsUnderstood(t *testing.T) {
	s := startSignedIn(t)
	tok, _ := s.issuer.Issue("u-1", "sid-1")
	both := func(header, ck string) http.Header {
		h := http.Header{}
		h.Set("Authorization", header)
		h.Set("Cookie", session.CookieName+"="+ck)
		return h
	}
	for name, tc := range map[string]struct {
		h    http.Header
		want int
	}{
		"a good header over a junk cookie":  {both("Bearer "+tok, "junk"), http.StatusOK},
		"a good cookie under a junk header": {both("Bearer junk", tok), http.StatusUnauthorized},
		"another scheme":                    {http.Header{"Authorization": {"Basic dTpw"}}, http.StatusUnauthorized},
		"an empty bearer":                   {http.Header{"Authorization": {"Bearer "}}, http.StatusUnauthorized},
	} {
		if resp, _ := s.viewer(t, tc.h); resp.StatusCode != tc.want {
			t.Errorf("%s: %d, want %d", name, resp.StatusCode, tc.want)
		}
	}
}

func TestATokenThatIsNotRightRefusesTheWholeRequest(t *testing.T) {
	s := startSignedIn(t)
	good, _ := s.issuer.Issue("u-1", "sid-1")
	flipped := []byte(good)
	flipped[len(flipped)-3] ^= 1
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{2}, 32)) // the real signing key: only the claims differ
	craft := func(m jwt.SigningMethod, k any, mod func(*jwt.RegisteredClaims)) string {
		c := jwt.RegisteredClaims{Issuer: "user", Subject: "u-1", Audience: jwt.ClaimStrings{"public"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))}
		mod(&c)
		tok := jwt.NewWithClaims(m, c)
		tok.Header["kid"] = kidOf(t, good)
		out, err := tok.SignedString(k)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	none := func(*jwt.RegisteredClaims) {}
	for name, tok := range map[string]string{
		"one changed character":           string(flipped),
		"the admin audience":              craft(jwt.SigningMethodEdDSA, key, func(c *jwt.RegisteredClaims) { c.Audience = jwt.ClaimStrings{"admin"} }),
		"another issuer":                  craft(jwt.SigningMethodEdDSA, key, func(c *jwt.RegisteredClaims) { c.Issuer = "gateway" }),
		"alg none":                        craft(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, none),
		"HS256 keyed with the public key": craft(jwt.SigningMethodHS256, []byte(key.Public().(ed25519.PublicKey)), none),
		"garbage":                         "not.a.token",
	} {
		// From the header an API client must see the refusal.
		resp, r := s.viewer(t, bearer(tok))
		if resp.StatusCode != http.StatusUnauthorized || len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "UNAUTHENTICATED" || len(r.Errors[0].Message) > 20 {
			t.Errorf("%s via header: %d %+v", name, resp.StatusCode, r)
		}
		// From the cookie the shopper is anonymous (public data works) and the cookie is cleared.
		resp, r = s.viewer(t, cookie(tok))
		if resp.StatusCode != http.StatusOK || r.Data.Viewer != nil || len(r.Errors) != 0 || len(r.Data.Categories) != 1 {
			t.Errorf("%s via cookie: %d %+v", name, resp.StatusCode, r)
		}
		var cleared *http.Cookie
		for _, c := range resp.Cookies() {
			if c.Name == session.CookieName {
				cleared = c
			}
		}
		if cleared == nil || cleared.Value != "" || cleared.MaxAge >= 0 || cleared.Path != "/" || !cleared.Secure || !cleared.HttpOnly || cleared.SameSite != http.SameSiteLaxMode {
			t.Errorf("%s: the bad cookie was not cleared: %+v", name, cleared)
		}
	}
}

func TestWithoutKeysEveryShopperIsAnonymousAndViewerSaysUnavailable(t *testing.T) {
	// The JWKS URL points at nothing: the gateway started while user was down.
	issuer, _ := authn.NewIssuer(jwtSeed)
	s := &signedIn{issuer: issuer, logs: &syncBuffer{}}
	s.base = startGatewayLogging(t, s.logs, func(*Config) {}, "dev", serveStub(t, &stub{}).URL, time.Second)
	tok, _ := issuer.Issue("u-1", "sid-1")
	for name, h := range map[string]http.Header{"cookie": cookie(tok), "header": bearer(tok), "none": nil} {
		resp, r := s.viewer(t, h)
		if resp.StatusCode != http.StatusOK || len(r.Data.Categories) != 1 || r.Data.Viewer != nil {
			t.Errorf("%s: %d %+v", name, resp.StatusCode, r)
			continue
		}
		if want := name != "none"; want != (len(r.Errors) == 1 && r.Errors[0].Extensions["code"] == "UNAVAILABLE") || (!want && len(r.Errors) != 0) {
			t.Errorf("%s: errors = %+v", name, r.Errors)
		}
	}
	if !strings.Contains(s.logs.String(), "no JWKS loaded") {
		t.Error("no WARN logged")
	}
}

func kidOf(t *testing.T, token string) string {
	t.Helper()
	parsed, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Header["kid"].(string)
}

func TestAnExpiredTokenIsAnonymousAndTheViewerSaysSo(t *testing.T) {
	s := startSignedIn(t)
	old, _ := s.issuer.IssueAt("u-1", "sid-1", time.Now().Add(-time.Hour))
	resp, r := s.viewer(t, cookie(old))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "UNAUTHENTICATED" || r.Errors[0].Extensions["reason"] != "TOKEN_EXPIRED" {
		t.Errorf("errors = %+v", r.Errors)
	}
	if r.Data.Viewer != nil || len(r.Data.Categories) != 1 { // the public field in the same request still answers
		t.Errorf("data = %+v", r.Data)
	}
}

func TestAValidTokenStillWorksWithUserStopped(t *testing.T) {
	s := startSignedIn(t)
	s.jwks.Close() // user is gone after the gateway has its keys
	tok, _ := s.issuer.Issue("u-7", "sid-1")
	if resp, r := s.viewer(t, bearer(tok)); resp.StatusCode != http.StatusOK || r.Data.Viewer == nil || r.Data.Viewer.ID != "u-7" {
		t.Errorf("%d %+v", resp.StatusCode, r)
	}
}

func TestNoTokenOrCookieEverReachesTheLogs(t *testing.T) {
	s := startSignedIn(t)
	tok, _ := s.issuer.Issue("u-9", "sid-1")
	s.viewer(t, bearer(tok))
	s.viewer(t, cookie(tok))
	s.viewer(t, bearer("junk-token-value"))
	logs := s.logs.String()
	if !strings.Contains(logs, `"http request"`) {
		t.Fatalf("no request was logged: %s", logs)
	}
	for _, leak := range []string{tok, tok[:40], "junk-token-value", "Bearer", session.CookieName} {
		if strings.Contains(logs, leak) {
			t.Errorf("the logs contain %q", leak)
		}
	}
}
