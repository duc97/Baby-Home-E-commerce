package authn_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
)

// seed is the hex seed made of one repeated byte, enough to tell keys apart in a test.
func seed(b byte) string { return hex.EncodeToString([]byte(strings.Repeat(string([]byte{b}), 32))) }

func issuer(t *testing.T, seeds ...string) *authn.Issuer {
	t.Helper()
	i, err := authn.NewIssuer(strings.Join(seeds, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	return i
}

// jwksServer serves the JWKS of whichever issuer is current, and counts the requests.
type jwksServer struct {
	*httptest.Server
	hits atomic.Int64
	mu   sync.Mutex
	cur  *authn.Issuer
}

func newJWKS(t *testing.T, i *authn.Issuer) *jwksServer {
	t.Helper()
	s := &jwksServer{cur: i}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		s.mu.Lock()
		h := s.cur.JWKSHandler()
		s.mu.Unlock()
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *jwksServer) publish(i *authn.Issuer) { s.mu.Lock(); s.cur = i; s.mu.Unlock() }

func verifier(t *testing.T, url string, tweak ...func(*authn.VerifierConfig)) *authn.Verifier {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cfg := authn.VerifierConfig{URL: url, RetryMin: 10 * time.Millisecond}
	for _, f := range tweak {
		f(&cfg)
	}
	return authn.NewVerifier(ctx, cfg)
}

// loaded waits until the verifier accepts a token the issuer just made: the first fetch is done.
func loaded(t *testing.T, v *authn.Verifier, i *authn.Issuer) {
	t.Helper()
	tok, _ := i.Issue("probe", "sid-1")
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if _, _, r := v.Verify(context.Background(), tok); r == authn.Valid {
			return
		}
	}
	t.Fatal("the verifier never loaded the keys")
}

func verify(v *authn.Verifier, tok string) authn.Result {
	_, _, r := v.Verify(context.Background(), tok)
	return r
}

func TestAValidTokenCarriesTheUser(t *testing.T) {
	i := issuer(t, seed(1))
	v := verifier(t, newJWKS(t, i).URL)
	loaded(t, v, i)
	tok, _ := i.Issue("u-42", "sid-1")
	if id, sid, r := v.Verify(context.Background(), tok); r != authn.Valid || id != "u-42" || sid != "sid-1" {
		t.Errorf("Verify = %q, %v, want u-42, Valid", id, r)
	}
	if verify(v, "") != authn.NoToken {
		t.Error("an empty token is not NoToken")
	}
}

func TestATokenWithoutSidIsStillValid(t *testing.T) {
	i := issuer(t, seed(1))
	v := verifier(t, newJWKS(t, i).URL)
	loaded(t, v, i)
	tok, _ := i.Issue("u-42", "")
	if id, sid, r := v.Verify(context.Background(), tok); r != authn.Valid || id != "u-42" || sid != "" {
		t.Errorf("Verify = %q, %q, %v, want u-42, no sid, Valid", id, sid, r)
	}
}

func TestTokensThatMustBeRefused(t *testing.T) {
	i := issuer(t, seed(1))
	v := verifier(t, newJWKS(t, i).URL)
	loaded(t, v, i)
	good, _ := i.Issue("u-1", "sid-1")
	pub := ed25519.NewKeyFromSeed([]byte(strings.Repeat("\x01", 32))).Public().(ed25519.PublicKey)
	now := time.Now()
	claims := func(mod func(*jwt.RegisteredClaims)) jwt.RegisteredClaims {
		c := jwt.RegisteredClaims{Issuer: "user", Subject: "u-1", Audience: jwt.ClaimStrings{"public"}, ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute))}
		mod(&c)
		return c
	}
	sign := func(m jwt.SigningMethod, key any, c jwt.RegisteredClaims) string {
		tok := jwt.NewWithClaims(m, c)
		tok.Header["kid"] = "any"
		s, err := tok.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	// Same key as the issuer, so only the claim under test is wrong.
	other := ed25519.NewKeyFromSeed([]byte(strings.Repeat("\x01", 32)))
	forged := func(mod func(*jwt.RegisteredClaims)) string {
		tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims(mod))
		tok.Header["kid"] = firstKid(t, i)
		s, _ := tok.SignedString(other)
		return s
	}
	flipped := []byte(good)
	flipped[len(flipped)-3] ^= 1 // one character of the signature

	for name, tc := range map[string]struct {
		tok  string
		want authn.Result
	}{
		"one changed character": {string(flipped), authn.Invalid},
		"expired":               {forged(func(c *jwt.RegisteredClaims) { c.ExpiresAt = jwt.NewNumericDate(now.Add(-time.Hour)) }), authn.Expired},
		"admin audience":        {forged(func(c *jwt.RegisteredClaims) { c.Audience = jwt.ClaimStrings{"admin"} }), authn.Invalid},
		"wrong issuer":          {forged(func(c *jwt.RegisteredClaims) { c.Issuer = "gateway" }), authn.Invalid},
		"no expiry":             {forged(func(c *jwt.RegisteredClaims) { c.ExpiresAt = nil }), authn.Invalid},
		"no subject":            {forged(func(c *jwt.RegisteredClaims) { c.Subject = "" }), authn.Invalid},
		"expired and wrong aud": {forged(func(c *jwt.RegisteredClaims) {
			c.ExpiresAt = jwt.NewNumericDate(now.Add(-time.Hour))
			c.Audience = jwt.ClaimStrings{"admin"}
		}), authn.Invalid},
		"alg none":                        {sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, claims(func(*jwt.RegisteredClaims) {})), authn.Invalid},
		"HS256 keyed with the public key": {sign(jwt.SigningMethodHS256, []byte(pub), claims(func(*jwt.RegisteredClaims) {})), authn.Invalid},
		"not a token":                     {"abc.def.ghi", authn.Invalid},
	} {
		if got := verify(v, tc.tok); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	// An expired token whose signature is wrong is not "expired": that would invite a refresh for a forgery.
	other2 := ed25519.NewKeyFromSeed([]byte(strings.Repeat("\x02", 32)))
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims(func(c *jwt.RegisteredClaims) { c.ExpiresAt = jwt.NewNumericDate(now.Add(-time.Hour)) }))
	tok.Header["kid"] = firstKid(t, i)
	s, _ := tok.SignedString(other2)
	if got := verify(v, s); got != authn.Invalid {
		t.Errorf("expired with a bad signature: %v, want Invalid", got)
	}
}

func firstKid(t *testing.T, i *authn.Issuer) string {
	t.Helper()
	rec := httptest.NewRecorder()
	i.JWKSHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	var doc struct{ Keys []struct{ Kid string } }
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Keys[0].Kid
}

func TestAnExpiredTokenIsRefusedBeyondTheLeewayOnly(t *testing.T) {
	i := issuer(t, seed(1))
	v := verifier(t, newJWKS(t, i).URL)
	loaded(t, v, i)
	for age, want := range map[time.Duration]authn.Result{
		authn.AccessTTL + 10*time.Second: authn.Valid, // inside the 30 s leeway
		authn.AccessTTL + time.Minute:    authn.Expired,
	} {
		tok, _ := i.IssueAt("u", "sid-1", time.Now().Add(-age))
		if got := verify(v, tok); got != want {
			t.Errorf("a token %v old: %v, want %v", age, got, want)
		}
	}
}

func TestAValidTokenStillWorksWhenUserIsGone(t *testing.T) {
	i := issuer(t, seed(1))
	srv := newJWKS(t, i)
	v := verifier(t, srv.URL)
	loaded(t, v, i)
	srv.Close()
	tok, _ := i.Issue("u-1", "sid-1")
	if got := verify(v, tok); got != authn.Valid {
		t.Errorf("with user down: %v, want Valid", got)
	}
}

func TestNothingIsAcceptedBeforeTheFirstFetchAndTheFetchIsRetried(t *testing.T) {
	i := issuer(t, seed(1))
	var up atomic.Bool
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !up.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		i.JWKSHandler().ServeHTTP(w, r)
	}))
	defer srv.Close()
	v := verifier(t, srv.URL)
	tok, _ := i.Issue("u-1", "sid-1")
	time.Sleep(60 * time.Millisecond)
	if got := verify(v, tok); got != authn.Unavailable {
		t.Errorf("before any key: %v, want Unavailable", got)
	}
	if hits.Load() < 2 {
		t.Errorf("%d fetches while down, want retries", hits.Load())
	}
	up.Store(true)
	loaded(t, v, i)
}

func TestAKeyRotatedInIsPickedUpByOneRefetch(t *testing.T) {
	oldI, newI := issuer(t, seed(1)), issuer(t, seed(1), seed(2))
	srv := newJWKS(t, oldI)
	v := verifier(t, srv.URL, func(c *authn.VerifierConfig) { c.MinRefetch = 50 * time.Millisecond })
	loaded(t, v, oldI)
	time.Sleep(60 * time.Millisecond) // past the minimum interval since the first fetch
	srv.publish(newI)
	newOnly := issuer(t, seed(2))
	tok, _ := newOnly.Issue("u-2", "sid-1")

	before := srv.hits.Load()
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() { verify(v, tok) })
	}
	wg.Wait()
	if got := srv.hits.Load() - before; got != 1 {
		t.Errorf("%d refetches for 100 concurrent requests, want exactly 1", got)
	}
	if got := verify(v, tok); got != authn.Valid {
		t.Errorf("after the refetch: %v, want Valid", got)
	}
}

func TestUnknownKidsCannotMakeUserBusy(t *testing.T) {
	i := issuer(t, seed(1))
	srv := newJWKS(t, i)
	v := verifier(t, srv.URL) // the default 30 s minimum interval
	loaded(t, v, i)
	junk, _ := issuer(t, seed(9)).Issue("x", "sid-1") // a kid nobody published
	before := srv.hits.Load()
	for range 50 {
		verify(v, junk)
	}
	if got := srv.hits.Load() - before; got > 1 {
		t.Errorf("%d fetches inside the minimum interval", got)
	}
}

func TestOnlyEd25519KeysAreTaken(t *testing.T) {
	i := issuer(t, seed(1))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		i.JWKSHandler().ServeHTTP(rec, r)
		var doc struct{ Keys []map[string]string }
		_ = json.Unmarshal(rec.Body.Bytes(), &doc)
		doc.Keys = append(doc.Keys,
			map[string]string{"kty": "RSA", "kid": "rsa", "n": "AQAB", "e": "AQAB"},
			map[string]string{"kty": "OKP", "crv": "X25519", "kid": "x", "x": doc.Keys[0]["x"]},
			map[string]string{"kty": "OKP", "crv": "Ed25519", "kid": "short", "x": "AAAA"})
		_ = json.NewEncoder(w).Encode(doc)
	}))
	defer srv.Close()
	v := verifier(t, srv.URL)
	loaded(t, v, i)
	if got := verify(v, mustIssue(t, i)); got != authn.Valid {
		t.Errorf("the real key was lost among the others: %v", got)
	}
}

func mustIssue(t *testing.T, i *authn.Issuer) string {
	t.Helper()
	tok, err := i.Issue("u", "sid-1")
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestTheJWKSListsEveryKeyWithItsKidAndCaches(t *testing.T) {
	i := issuer(t, seed(1), seed(2))
	rec := httptest.NewRecorder()
	i.JWKSHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/jwks.json", nil))
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=300" {
		t.Errorf("Cache-Control = %q", cc)
	}
	var doc struct {
		Keys []struct{ Kty, Crv, X, Kid string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil || len(doc.Keys) != 2 {
		t.Fatalf("keys = %v, %v", doc, err)
	}
	for n, b := range []byte{1, 2} {
		pub := ed25519.NewKeyFromSeed([]byte(strings.Repeat(string([]byte{b}), 32))).Public().(ed25519.PublicKey)
		k := doc.Keys[n]
		if k.Kty != "OKP" || k.Crv != "Ed25519" || k.X == "" || k.Kid == "" || k.Kid == doc.Keys[1-n].Kid {
			t.Errorf("key %d = %+v", n, k)
		}
		// RFC 7638 thumbprint: the kid is derived from the key alone.
		sum := sha256.Sum256([]byte(`{"crv":"Ed25519","kty":"OKP","x":"` + base64.RawURLEncoding.EncodeToString(pub) + `"}`))
		if want := base64.RawURLEncoding.EncodeToString(sum[:]); k.Kid != want {
			t.Errorf("kid %d = %s, want the thumbprint %s", n, k.Kid, want)
		}
	}
	// The first key signs, and the token says which one.
	tok := mustIssue(t, i)
	parsed, _, err := jwt.NewParser().ParseUnverified(tok, jwt.MapClaims{})
	if err != nil || parsed.Header["kid"] != doc.Keys[0].Kid || parsed.Header["alg"] != "EdDSA" {
		t.Errorf("header = %v, %v", parsed.Header, err)
	}
}

func TestSeedsAreChecked(t *testing.T) {
	for name, text := range map[string]string{
		"empty":    "",
		"short":    "abcd",
		"not hex":  strings.Repeat("zz", 32),
		"too long": strings.Repeat("ab", 33),
		"one bad":  seed(1) + "\nabcd",
	} {
		_, err := authn.NewIssuer(text)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "abcd") || strings.Contains(err.Error(), "zz") {
			t.Errorf("%s: the error echoes the key: %v", name, err)
		}
	}
	if _, err := authn.NewIssuer("\n" + seed(1) + "\n\n" + seed(2) + "\n"); err != nil {
		t.Errorf("blank lines: %v", err)
	}
}

// RFC 8037 Appendix A.3: the thumbprint of the Ed25519 key of Appendix A.2.
func TestTheKidIsTheRFC8037Thumbprint(t *testing.T) {
	x, err := base64.RawURLEncoding.DecodeString("11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := authn.KeyIDForTest(x), "kPrK_qmxVWaYVA9wwBF6Iuo3vVzz7TxHCTwXBygrS4k"; got != want {
		t.Errorf("kid = %s, want %s", got, want)
	}
}

// The issuer verifies its own tokens with the gateway's rules and no network: B4.5's forwarded token.
func TestIssuerVerifiesItsOwnTokensOnly(t *testing.T) {
	mine, other := issuer(t, seed(1)), issuer(t, seed(2))
	good, _ := mine.Issue("u-1", "sid-1")
	old, _ := mine.IssueAt("u-1", "sid-1", time.Now().Add(-time.Hour))
	foreign, _ := other.Issue("u-1", "sid-1")
	flipped := []byte(good)
	flipped[len(flipped)-3] ^= 1
	// the admin audience, signed with this issuer's own key and kid: not a shopper's token
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{1}, 32))
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.RegisteredClaims{Issuer: "user", Subject: "u-1", Audience: jwt.ClaimStrings{"admin"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))})
	tok.Header["kid"] = authn.KeyIDForTest(key.Public().(ed25519.PublicKey))
	admin, _ := tok.SignedString(key)
	if u, sid, r := mine.Verify(good); r != authn.Valid || u != "u-1" || sid != "sid-1" {
		t.Errorf("good: %q %q %v", u, sid, r)
	}
	for name, tc := range map[string]struct {
		tok  string
		want authn.Result
	}{
		"empty": {"", authn.NoToken}, "expired": {old, authn.Expired}, "another issuer": {foreign, authn.Invalid},
		"flipped": {string(flipped), authn.Invalid}, "wrong audience": {admin, authn.Invalid}, "garbage": {"a.b.c", authn.Invalid},
	} {
		if u, _, r := mine.Verify(tc.tok); r != tc.want || u != "" {
			t.Errorf("%s: %q %v, want %v", name, u, r, tc.want)
		}
	}
}

// Staff tokens and shoppers' tokens never verify as each other, whichever key set and audience is asked.
func TestStaffAndShopperTokensDoNotCross(t *testing.T) {
	shopper := issuer(t, seed(1))
	staff, err := authn.NewAdminIssuer(seed(2))
	if err != nil {
		t.Fatal(err)
	}
	sTok, _ := shopper.Issue("u-1", "sid-1")
	aTok, exp, err := staff.IssueRoles("u-1", "sid-2", []string{"ADMIN"})
	if err != nil || time.Until(exp) > authn.AdminTTL || time.Until(exp) < authn.AdminTTL-time.Minute {
		t.Fatalf("IssueRoles: expires %v, %v", exp, err)
	}
	if u, sid, r := staff.Verify(aTok); r != authn.Valid || u != "u-1" || sid != "sid-2" {
		t.Errorf("staff verifies its own token: %q %q %v", u, sid, r)
	}
	if _, _, r := staff.Verify(sTok); r != authn.Invalid {
		t.Errorf("staff issuer accepted a shopper's token: %v", r)
	}
	if _, _, r := shopper.Verify(aTok); r != authn.Invalid {
		t.Errorf("shopper issuer accepted a staff token: %v", r)
	}
	// The same key set under both audiences: only the audience tells them apart.
	same, _ := authn.NewAdminIssuer(seed(1))
	sameTok, _, _ := same.IssueRoles("u-1", "sid-2", nil)
	pub := verifier(t, newJWKS(t, shopper).URL)
	loaded(t, pub, shopper)
	if verify(pub, sameTok) != authn.Invalid {
		t.Error("the public verifier accepted a token of the admin audience")
	}
	adm := verifier(t, newJWKS(t, same).URL, func(c *authn.VerifierConfig) { c.Audience = authn.AdminAudience })
	for deadline := time.Now().Add(3 * time.Second); verify(adm, sameTok) != authn.Valid && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	if verify(adm, sameTok) != authn.Valid || verify(adm, sTok) != authn.Invalid {
		t.Error("the admin verifier must accept the admin token and refuse the public one")
	}
}

// VerifyStaff returns the roles claim, from the issuer and from a verifier of the admin audience; a
// shopper's token (no roles) and a refused one carry none.
func TestVerifyStaffReturnsTheRoles(t *testing.T) {
	staff, err := authn.NewAdminIssuer(seed(3))
	if err != nil {
		t.Fatal(err)
	}
	tok, _, _ := staff.IssueRoles("u-1", "sid-9", []string{"ADMIN", "SUPPORT"})
	want := authn.Claims{UserID: "u-1", SID: "sid-9", Roles: []string{"ADMIN", "SUPPORT"}}
	if c, r := staff.VerifyStaff(tok); r != authn.Valid || !reflect.DeepEqual(c, want) {
		t.Errorf("issuer: %+v, %v", c, r)
	}
	v := verifier(t, newJWKS(t, staff).URL, func(c *authn.VerifierConfig) { c.Audience = authn.AdminAudience })
	for deadline := time.Now().Add(3 * time.Second); verify(v, tok) != authn.Valid && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	if c, r := v.VerifyStaff(context.Background(), tok); r != authn.Valid || !reflect.DeepEqual(c, want) {
		t.Errorf("verifier: %+v, %v", c, r)
	}
	if c, r := v.VerifyStaff(context.Background(), "junk"); r != authn.Invalid || c.UserID != "" || c.Roles != nil {
		t.Errorf("junk: %+v, %v", c, r)
	}
}
