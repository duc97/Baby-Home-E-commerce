package authn_test

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
)

const (
	procDo    = "/test.v1.Svc/Do"
	procOther = "/test.v1.Svc/Other"
)

func pubHex(b byte) string {
	k := ed25519.NewKeyFromSeed([]byte(strings.Repeat(string([]byte{b}), 32)))
	return hex.EncodeToString(k.Public().(ed25519.PublicKey))
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// callee serves procDo and procOther as the service "catalog", trusting gateway (seed 1) and
// order (seed 2). Only order may call procDo; nobody is listed for procOther.
func callee(t *testing.T) string {
	t.Helper()
	ic, err := authn.NewServiceVerifier("catalog", "gateway:"+pubHex(1)+"\norder:"+pubHex(2),
		authn.Allow{procDo: {"order"}}, quiet())
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for _, p := range []string{procDo, procOther} {
		mux.Handle(p, connect.NewUnaryHandler(p, func(context.Context, *connect.Request[emptypb.Empty]) (*connect.Response[emptypb.Empty], error) {
			return connect.NewResponse(&emptypb.Empty{}), nil
		}, connect.WithInterceptors(ic)))
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func call(t *testing.T, url, proc string, ic ...connect.Interceptor) error {
	t.Helper()
	c := connect.NewClient[emptypb.Empty, emptypb.Empty](http.DefaultClient, url+proc, connect.WithInterceptors(ic...))
	_, err := c.CallUnary(context.Background(), connect.NewRequest(&emptypb.Empty{}))
	return err
}

func signer(t *testing.T, name string, b byte) *authn.ServiceSigner {
	t.Helper()
	s, err := authn.NewServiceSigner(name, seed(b))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestServiceCalls(t *testing.T) {
	url := callee(t)
	order, gateway := signer(t, "order", 2), signer(t, "gateway", 1)
	impostor := signer(t, "order", 7) // claims to be order with a key catalog was never given

	for name, tc := range map[string]struct {
		proc string
		ic   []connect.Interceptor
		want connect.Code // 0: allowed
	}{
		"no token":                         {procDo, nil, connect.CodeUnauthenticated},
		"gateway on an order-only call":    {procDo, []connect.Interceptor{gateway.To("catalog")}, connect.CodePermissionDenied},
		"order on its call":                {procDo, []connect.Interceptor{order.To("catalog")}, 0},
		"a token for another callee":       {procDo, []connect.Interceptor{order.To("user")}, connect.CodeUnauthenticated},
		"a known name, an unknown key":     {procDo, []connect.Interceptor{impostor.To("catalog")}, connect.CodeUnauthenticated},
		"a procedure nobody is listed for": {procOther, []connect.Interceptor{order.To("catalog")}, connect.CodePermissionDenied},
	} {
		err := call(t, url, tc.proc, tc.ic...)
		if tc.want == 0 && err != nil || tc.want != 0 && connect.CodeOf(err) != tc.want {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

func TestATokenThatIsNotAFreshServiceTokenIsRefused(t *testing.T) {
	url := callee(t)
	order := ed25519.NewKeyFromSeed([]byte(strings.Repeat("\x02", 32)))
	good, err := authn.NewServiceSigner("order", seed(2))
	if err != nil {
		t.Fatal(err)
	}
	kidTok := func(c jwt.RegisteredClaims, m jwt.SigningMethod, key any) string {
		tok := jwt.NewWithClaims(m, c)
		tok.Header["kid"] = headerKid(t, good)
		s, err := tok.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	now := time.Now()
	claims := func(mod func(*jwt.RegisteredClaims)) jwt.RegisteredClaims {
		c := jwt.RegisteredClaims{Issuer: "order", Audience: jwt.ClaimStrings{"catalog"}, ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute))}
		mod(&c)
		return c
	}
	for name, tok := range map[string]string{
		"expired": kidTok(claims(func(c *jwt.RegisteredClaims) { c.ExpiresAt = jwt.NewNumericDate(now.Add(-time.Minute)) }), jwt.SigningMethodEdDSA, order),
		"an hour of life": kidTok(claims(func(c *jwt.RegisteredClaims) {
			c.IssuedAt = jwt.NewNumericDate(now)
			c.ExpiresAt = jwt.NewNumericDate(now.Add(time.Hour))
		}), jwt.SigningMethodEdDSA, order),
		"no iat": kidTok(claims(func(*jwt.RegisteredClaims) {}), jwt.SigningMethodEdDSA, order),
		"no exp": kidTok(claims(func(c *jwt.RegisteredClaims) { c.ExpiresAt = nil }), jwt.SigningMethodEdDSA, order),
		"none":   kidTok(claims(func(*jwt.RegisteredClaims) {}), jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType),
		"hs256":  kidTok(claims(func(*jwt.RegisteredClaims) {}), jwt.SigningMethodHS256, []byte(pubHex(2))),
		// A shopper's access token, even one signed with a key catalog trusts as order's, has the wrong audience.
		"an access token": kidTok(claims(func(c *jwt.RegisteredClaims) { c.Audience = jwt.ClaimStrings{"public"}; c.Issuer = "user" }), jwt.SigningMethodEdDSA, order),
	} {
		req, _ := http.NewRequest(http.MethodPost, url+procDo, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(authn.ServiceTokenHeader, tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized { // connect's HTTP status for UNAUTHENTICATED
			t.Errorf("%s: HTTP %d, want 401", name, resp.StatusCode)
		}
	}
	// And the control: the same request with a real token goes through, so the 401s above are about the tokens.
	if err := call(t, url, procDo, good.To("catalog")); err != nil {
		t.Errorf("control: %v", err)
	}
}

func headerKid(t *testing.T, s *authn.ServiceSigner) string {
	t.Helper()
	tok, err := authn.SignForTest(s, "catalog", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	parsed, _, err := jwt.NewParser().ParseUnverified(tok, jwt.MapClaims{})
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Header["kid"].(string)
}

func TestACallerReusesItsTokenAndSignsAgainAfterHalfTheLifetime(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	ic := authn.CallerForTest(signer(t, "gateway", 1), "catalog", func() time.Time { return now })
	got := func() string {
		var tok string
		next := func(_ context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			tok = req.Header().Get(authn.ServiceTokenHeader)
			return nil, nil
		}
		_, _ = ic.WrapUnary(next)(context.Background(), connect.NewRequest(&emptypb.Empty{}))
		return tok
	}
	first := got()
	now = now.Add(29 * time.Second)
	if got() != first {
		t.Error("signed again before 30 s")
	}
	now = now.Add(2 * time.Second)
	if got() == first {
		t.Error("kept the token past 30 s")
	}
}

func TestTrustedCallersAreChecked(t *testing.T) {
	for name, text := range map[string]string{
		"empty":     "",
		"no name":   ":" + pubHex(1),
		"no colon":  pubHex(1),
		"short key": "gateway:abcd",
		"not hex":   "gateway:" + strings.Repeat("zz", 32),
	} {
		if _, err := authn.NewServiceVerifier("catalog", text, nil, quiet()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
