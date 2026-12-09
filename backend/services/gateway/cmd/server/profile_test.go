package main

import (
	"bytes"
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
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	cartv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1/cartv1connect"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/csrf"
)

// profileStub is the user service as the gateway's profile calls see it: like the real one it
// verifies X-User-Token with its own keys, and it records what each call carried.
type profileStub struct {
	userv1connect.UnimplementedUserServiceHandler
	issuer *authn.Issuer

	mu    sync.Mutex
	calls []profileCall

	acctErr error // what the account calls answer with, when set
	staff   bool  // what GetProfile says about staff roles
}

type profileCall struct{ proc, header, caller string }

func (u *profileStub) enter(procedure string, h http.Header, needsUser bool) error {
	tok := h.Get(authn.UserTokenHeader)
	id, _, res := u.issuer.Verify(tok)
	u.mu.Lock()
	u.calls = append(u.calls, profileCall{procedure, tok, id})
	u.mu.Unlock()
	if needsUser && res != authn.Valid {
		return connect.NewError(connect.CodeUnauthenticated, nil)
	}
	return nil
}

func (u *profileStub) count(proc string) (n int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, c := range u.calls {
		if c.proc == proc || proc == "" {
			n++
		}
	}
	return n
}

func (u *profileStub) last() profileCall {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.calls[len(u.calls)-1]
}

const childID = "0197e4c2-0000-7000-8000-00000000c001"

var theChild = &userv1.Child{Id: childID, Nickname: "Bé Sóc", BirthMonth: "2026-03", Gender: "FEMALE"}
var theAddress = &userv1.Address{Id: "a-1", Label: "Nhà", RecipientName: "Mẹ", Phone: "+84912345678", ProvinceCode: "P1", WardCode: "W1", StreetLine: "1 A", IsDefault: true}

func (u *profileStub) GetProfile(_ context.Context, r *connect.Request[userv1.GetProfileRequest]) (*connect.Response[userv1.GetProfileResponse], error) {
	if err := u.enter(userv1connect.UserServiceGetProfileProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.GetProfileResponse{MaskedPhone: "+84 9** *** 678", IsStaff: u.staff, Children: []*userv1.Child{theChild}, Addresses: []*userv1.Address{theAddress},
		NotificationPreferences: []*userv1.NotificationPreference{{Topic: "ORDER", Enabled: true}},
		Consents:                []*userv1.Consent{{Purpose: "PERSONALIZATION"}, {Purpose: "MARKETING", Granted: true, PolicyVersion: "2026-09-01", UpdatedAt: timestamppb.New(time.Date(2026, 10, 1, 3, 4, 5, 0, time.UTC))}, {Purpose: "CHILD_DATA"}}}), nil
}

func (u *profileStub) SetConsent(_ context.Context, r *connect.Request[userv1.SetConsentRequest]) (*connect.Response[userv1.SetConsentResponse], error) {
	if err := u.enter(userv1connect.UserServiceSetConsentProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	if r.Msg.GetPolicyVersion() != "2026-09-01" {
		e := connect.NewError(connect.CodeFailedPrecondition, errors.New("x"))
		e.Meta().Set("Error-Reason", "POLICY_OUTDATED")
		return nil, e
	}
	return connect.NewResponse(&userv1.SetConsentResponse{Consent: &userv1.Consent{Purpose: r.Msg.GetPurpose(), Granted: r.Msg.GetGranted(), PolicyVersion: "2026-09-01"}, ChildrenDeleted: 1}), nil
}

func (u *profileStub) AddChild(_ context.Context, r *connect.Request[userv1.AddChildRequest]) (*connect.Response[userv1.AddChildResponse], error) {
	if err := u.enter(userv1connect.UserServiceAddChildProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.AddChildResponse{Child: theChild}), nil
}

func (u *profileStub) UpdateChild(_ context.Context, r *connect.Request[userv1.UpdateChildRequest]) (*connect.Response[userv1.UpdateChildResponse], error) {
	if err := u.enter(userv1connect.UserServiceUpdateChildProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.UpdateChildResponse{Child: theChild}), nil
}

func (u *profileStub) RemoveChild(_ context.Context, r *connect.Request[userv1.RemoveChildRequest]) (*connect.Response[userv1.RemoveChildResponse], error) {
	if err := u.enter(userv1connect.UserServiceRemoveChildProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.RemoveChildResponse{}), nil
}

func (u *profileStub) AddAddress(_ context.Context, r *connect.Request[userv1.AddAddressRequest]) (*connect.Response[userv1.AddAddressResponse], error) {
	if err := u.enter(userv1connect.UserServiceAddAddressProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.AddAddressResponse{Address: theAddress}), nil
}

func (u *profileStub) UpdateAddress(_ context.Context, r *connect.Request[userv1.UpdateAddressRequest]) (*connect.Response[userv1.UpdateAddressResponse], error) {
	if err := u.enter(userv1connect.UserServiceUpdateAddressProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.UpdateAddressResponse{Address: theAddress}), nil
}

func (u *profileStub) RemoveAddress(_ context.Context, r *connect.Request[userv1.RemoveAddressRequest]) (*connect.Response[userv1.RemoveAddressResponse], error) {
	if err := u.enter(userv1connect.UserServiceRemoveAddressProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.RemoveAddressResponse{}), nil
}

func (u *profileStub) SetDefaultAddress(_ context.Context, r *connect.Request[userv1.SetDefaultAddressRequest]) (*connect.Response[userv1.SetDefaultAddressResponse], error) {
	if err := u.enter(userv1connect.UserServiceSetDefaultAddressProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.SetDefaultAddressResponse{Address: theAddress}), nil
}

func (u *profileStub) UpdateNotificationPreferences(_ context.Context, r *connect.Request[userv1.UpdateNotificationPreferencesRequest]) (*connect.Response[userv1.UpdateNotificationPreferencesResponse], error) {
	if err := u.enter(userv1connect.UserServiceUpdateNotificationPreferencesProcedure, r.Header(), true); err != nil {
		return nil, err
	}
	return connect.NewResponse(&userv1.UpdateNotificationPreferencesResponse{Preferences: []*userv1.NotificationPreference{{Topic: "TIP", Enabled: true}}}), nil
}

func (u *profileStub) ListProvinces(_ context.Context, r *connect.Request[userv1.ListProvincesRequest]) (*connect.Response[userv1.ListProvincesResponse], error) {
	_ = u.enter(userv1connect.UserServiceListProvincesProcedure, r.Header(), false)
	return connect.NewResponse(&userv1.ListProvincesResponse{Provinces: []*userv1.Division{{Code: "P1", Name: "Hà Nội"}}}), nil
}

func (u *profileStub) ListWards(_ context.Context, r *connect.Request[userv1.ListWardsRequest]) (*connect.Response[userv1.ListWardsResponse], error) {
	_ = u.enter(userv1connect.UserServiceListWardsProcedure, r.Header(), false)
	return connect.NewResponse(&userv1.ListWardsResponse{Wards: []*userv1.Division{{Code: "W1", Name: "Phường B"}}}), nil
}

// profileGW is a gateway wired as main wires it (the real serve), with keys from a JWKS server
// and a user stub behind it.
type profileGW struct {
	base   string
	issuer *authn.Issuer
	user   *profileStub
	cart   *cartStub
	csrf   csrf.Keys
}

func startProfileGW(t *testing.T, env string, cacheURL ...config.SecretFile) *profileGW {
	t.Helper()
	return startProfileGWLogging(t, io.Discard, env, cacheURL...)
}

// startProfileGWLogging is startProfileGW with the gateway's log lines going to logs.
func startProfileGWLogging(t *testing.T, logs io.Writer, env string, cacheURL ...config.SecretFile) *profileGW {
	t.Helper()
	issuer, err := authn.NewIssuer(jwtSeed)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(issuer.JWKSHandler())
	t.Cleanup(jwks.Close)
	u := &profileStub{issuer: issuer}
	path, h := userv1connect.NewUserServiceHandler(u, connect.WithInterceptors(gatewayOnly(t, "user", userv1.File_user_v1_user_proto.Services().ByName("UserService"))))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	cs := &cartStub{issuer: issuer}
	cartPath, cartHandler := cartv1connect.NewCartServiceHandler(cs, connect.WithInterceptors(gatewayOnly(t, "cart", cartv1.File_cart_v1_cart_proto.Services().ByName("CartService"))))
	cartMux := http.NewServeMux()
	cartMux.Handle(cartPath, cartHandler)
	cartSrv := httptest.NewUnstartedServer(cartMux)
	cartSrv.Config.Protocols = new(http.Protocols)
	cartSrv.Config.Protocols.SetHTTP1(true)
	cartSrv.Config.Protocols.SetUnencryptedHTTP2(true)
	cartSrv.Start()
	t.Cleanup(cartSrv.Close)
	keys, _ := csrf.ParseKeys(csrfKey)
	g := &profileGW{issuer: issuer, user: u, cart: cs, csrf: keys}
	g.base = startGatewayLogging(t, logs, func(c *Config) { c.UserJWKSURL = jwks.URL; c.UserURL = srv.URL; c.CartURL = cartSrv.URL }, env, serveStub(t, &stub{}).URL, time.Second, cacheURL...)
	// The keys load in the background: until they have, every token is anonymous and viewer is null.
	warm := g.token(t, "warmup", "sid-0")
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if env == "dev" { // a signed-in viewer
			if _, r := g.do(t, `{ viewer { id } }`, nil, bearer(warm)); r.Data["viewer"] != nil && string(r.Data["viewer"]) != "null" {
				return g
			}
		} else if resp, _ := g.do(t, `{ __typename }`, nil, bearer("junk")); resp.StatusCode == http.StatusUnauthorized { // text is refused outside dev, a bad token is refused first
			return g
		}
		if time.Now().After(deadline) {
			t.Fatal("the gateway never loaded the keys")
		}
	}
}

type gqlReply struct {
	Data   map[string]json.RawMessage `json:"data"`
	Errors []struct {
		Message    string         `json:"message"`
		Extensions map[string]any `json:"extensions"`
	} `json:"errors"`
}

func (r gqlReply) code() any {
	if len(r.Errors) == 0 {
		return nil
	}
	return r.Errors[0].Extensions["code"]
}

// do posts a query (dev: as text) with the given variables and headers.
func (g *profileGW) do(t *testing.T, query string, vars map[string]any, hs ...http.Header) (*http.Response, gqlReply) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
	req, _ := http.NewRequest(http.MethodPost, g.base+"/api/graphql", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for _, h := range hs {
		for k, v := range h {
			req.Header[k] = append(req.Header[k], v...)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var r gqlReply
	_ = json.Unmarshal(raw, &r)
	return resp, r
}

func (g *profileGW) token(t *testing.T, user, sid string) string {
	t.Helper()
	tok, err := g.issuer.Issue(user, sid)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// browser is what a signed-in browser sends: the access cookie, the CSRF cookie and, if csrfHeader, the header.
func browser(access, csrfToken string, csrfHeader bool) http.Header {
	h := http.Header{"Cookie": {"__Host-access=" + access + "; __Host-csrf=" + csrfToken}}
	if csrfHeader {
		h.Set("X-CSRF-Token", csrfToken)
	}
	return h
}

const addChildMutation = `mutation($input: ChildInput!) { addChild(input: $input) { child { id nickname } userErrors { code } } }`

var childVars = map[string]any{"input": map[string]any{"nickname": "Bé Sóc", "birthMonth": "2026-03"}}

// B4.4 left this for the first real mutation: through the real serve (session middleware, rate
// limiter, gqlgen, RequireCSRF, user client) a cookie-authenticated write needs the CSRF token.
func TestACookieMutationNeedsAValidCSRFTokenEndToEnd(t *testing.T) {
	g := startProfileGW(t, "dev")
	access := g.token(t, "u-1", "sid-1")
	good, _ := g.csrf.Issue("sid-1")
	otherSession, _ := g.csrf.Issue("sid-2")

	for name, tc := range map[string]struct {
		h      http.Header
		status int
		reason any
	}{
		"no csrf token at all":           {http.Header{"Cookie": {"__Host-access=" + access}}, 403, "CSRF"},
		"cookie and header, bad MAC":     {browser(access, strings.Repeat("A", 22)+"."+strings.Repeat("B", 43), true), 403, "CSRF"},
		"a token of another session":     {browser(access, otherSession, true), 403, "CSRF"},
		"header without the csrf cookie": {http.Header{"Cookie": {"__Host-access=" + access}, "X-Csrf-Token": {good}}, 403, "CSRF"},
		"the cookie without the header":  {browser(access, good, false), 403, "CSRF"},
		"another site":                   {func() http.Header { h := browser(access, good, true); h.Set("Sec-Fetch-Site", "same-site"); return h }(), 403, "CSRF"},
	} {
		before := g.user.count(userv1connect.UserServiceAddChildProcedure)
		resp, r := g.do(t, addChildMutation, childVars, tc.h)
		if resp.StatusCode != tc.status || r.code() != "FORBIDDEN" || len(r.Errors) != 1 || r.Errors[0].Extensions["reason"] != tc.reason {
			t.Errorf("%s: %d %+v", name, resp.StatusCode, r.Errors)
		}
		if g.user.count(userv1connect.UserServiceAddChildProcedure) != before {
			t.Errorf("%s: user was called", name)
		}
	}

	resp, r := g.do(t, addChildMutation, childVars, browser(access, good, true))
	if resp.StatusCode != 200 || len(r.Errors) != 0 || !strings.Contains(string(r.Data["addChild"]), childID) {
		t.Errorf("with the token: %d %+v %s", resp.StatusCode, r.Errors, r.Data["addChild"])
	}
	// Bearer is not a browser credential: no CSRF token is asked for.
	resp, r = g.do(t, addChildMutation, childVars, bearer(access))
	if resp.StatusCode != 200 || len(r.Errors) != 0 || !strings.Contains(string(r.Data["addChild"]), childID) {
		t.Errorf("bearer: %d %+v", resp.StatusCode, r.Errors)
	}
	if n := g.user.count(userv1connect.UserServiceAddChildProcedure); n != 2 {
		t.Errorf("user saw %d AddChild calls, want the 2 that passed", n)
	}
}

func TestTheUserServiceIsToldWhoByTheVerifiedTokenOnly(t *testing.T) {
	g := startProfileGW(t, "dev")
	tok := g.token(t, "u-1", "sid-1")
	other := g.token(t, "u-2", "sid-9")

	// The token that was verified is the one that travels, and the user service reads u-1 from it.
	if _, r := g.do(t, `{ viewer { id phone } }`, nil, bearer(tok)); r.code() != nil {
		t.Fatalf("%+v", r.Errors)
	}
	if c := g.user.last(); c.proc != userv1connect.UserServiceGetProfileProcedure || c.header != tok || c.caller != "u-1" {
		t.Errorf("call = %+v", c)
	}
	if _, _ = g.do(t, `{ viewer { phone } }`, nil, bearer(other)); g.user.last().caller != "u-2" {
		t.Errorf("another user's token acted as %q", g.user.last().caller)
	}

	// Nothing unverified is ever forwarded: a token signed by someone else (even with a real
	// user's id) is refused by the gateway with 401, and an anonymous request sends nothing.
	n := g.user.count("")
	foreign, _ := mustIssuer(t, "0303030303030303030303030303030303030303030303030303030303030303").Issue("u-1", "sid-1")
	for name, h := range map[string]http.Header{"a foreign token in the header": bearer(foreign), "a foreign token in the cookie": cookie(foreign), "a junk cookie": cookie("junk"), "nothing": nil} {
		resp, r := g.do(t, addChildMutation, childVars, h)
		if name == "a foreign token in the header" && resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
		if name != "a foreign token in the header" && r.code() != "UNAUTHENTICATED" {
			t.Errorf("%s: %d %+v", name, resp.StatusCode, r.Errors)
		}
		g.do(t, `{ viewer { children { id } } provinces { code } }`, nil, h)
	}
	expired, _ := g.issuer.IssueAt("u-1", "sid-1", time.Now().Add(-time.Hour))
	if _, r := g.do(t, `{ viewer { children { id } } }`, nil, cookie(expired)); r.Errors[0].Extensions["reason"] != "TOKEN_EXPIRED" {
		t.Errorf("expired: %+v", r.Errors)
	}
	for _, c := range g.user.calls[n:] {
		if c.header != "" || c.proc != userv1connect.UserServiceListProvincesProcedure {
			t.Errorf("an unverified or anonymous request reached user: %+v", c)
		}
	}

	// A call that needs no user carries no token even when the shopper is signed in.
	if _, r := g.do(t, `{ provinces { code } wards(provinceCode: "P1") { code } }`, nil, bearer(tok)); r.code() != nil {
		t.Fatalf("%+v", r.Errors)
	}
	for _, c := range g.user.calls[len(g.user.calls)-2:] {
		if c.header != "" {
			t.Errorf("%s got a user token", c.proc)
		}
	}
}

func TestViewerCallsUserOnlyForTheFieldsItSelects(t *testing.T) {
	g := startProfileGW(t, "dev")
	tok := g.token(t, "u-1", "sid-1")
	if _, r := g.do(t, `{ viewer { id } }`, nil, bearer(tok)); r.code() != nil || g.user.count("") != 0 {
		t.Errorf("viewer{id}: %+v, %d user calls", r.Errors, g.user.count(""))
	}
	_, r := g.do(t, `{ viewer { id phone children { nickname birthMonth gender } addresses { phone isDefault } notificationPreferences { topic enabled } } }`, nil, bearer(tok))
	if r.code() != nil || g.user.count("") != 1 || g.user.count(userv1connect.UserServiceGetProfileProcedure) != 1 {
		t.Fatalf("%+v, %d user calls", r.Errors, g.user.count(""))
	}
	for _, want := range []string{`"phone":"+84 9** *** 678"`, `"nickname":"Bé Sóc"`, `"gender":"FEMALE"`, `"topic":"ORDER"`} {
		if !strings.Contains(string(r.Data["viewer"]), want) {
			t.Errorf("viewer = %s, missing %s", r.Data["viewer"], want)
		}
	}
	if _, r := g.do(t, `{ viewer { children { id } } }`, nil, bearer(tok)); r.code() != nil || g.user.count("") != 2 {
		t.Errorf("viewer{children}: %+v, %d user calls in all", r.Errors, g.user.count(""))
	}
}

func mustIssuer(t *testing.T, seed string) *authn.Issuer {
	t.Helper()
	i, err := authn.NewIssuer(seed)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

// Every registered document runs outside dev, the new ones too: signed in, against a user that answers.
func TestEveryRegisteredProfileDocumentRuns(t *testing.T) {
	var manifest map[string]string
	if err := json.Unmarshal(documents, &manifest); err != nil {
		t.Fatal(err)
	}
	g := startProfileGW(t, "prod")
	tok := g.token(t, "u-1", "sid-1")
	ran := 0
	for hash, text := range manifest {
		if !isProfileDocument(text) {
			continue
		}
		input := map[string]any{"nickname": "Bé", "birthMonth": "2026-03"}
		if strings.Contains(text, "AddressInput") {
			input = map[string]any{"label": "Nhà", "recipientName": "Mẹ", "phone": "0912345678", "provinceCode": "P1", "wardCode": "W1", "streetLine": "1 A"}
		}
		body, _ := json.Marshal(map[string]any{
			"variables": map[string]any{"id": childID, "input": input, "provinceCode": "P1", "preferences": []any{map[string]any{"topic": "TIP", "enabled": true}},
				"purpose": "MARKETING", "granted": true, "policyVersion": "2026-09-01", "requestId": strings.Repeat("ab", 16), "otp": "123456"},
			"extensions": map[string]any{"persistedQuery": map[string]any{"version": 1, "sha256Hash": hash}},
		})
		req, _ := http.NewRequest(http.MethodPost, g.base+"/api/graphql", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		var r gqlReply
		_ = json.Unmarshal(raw, &r)
		if len(r.Errors) > 0 || len(r.Data) == 0 {
			t.Errorf("%.60s...: %s", strings.Join(strings.Fields(text), " "), raw)
		}
		ran++
	}
	if ran != 14 {
		t.Errorf("%d profile documents ran, want 14 (the manifest is stale: run pnpm generate)", ran)
	}
}

// isProfileDocument is a document that needs the user service and a signed-in shopper: the other
// documents run in TestEveryRegisteredDocumentRuns against catalog alone.
func isProfileDocument(text string) bool {
	for _, w := range []string{"Profile", "Provinces", "Wards", "Child", "Address", "Notification", "Consent", "AccountDeletion", "DeleteAccount"} {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// The rate limiter charges one token per HTTP request, from the strictest root field, so a document
// with k mutations would cost one token for k writes. Complexity caps k at 5, but the bucket does
// not know it: keep every registered document to one write until the limiter prices by field count.
func TestNoRegisteredDocumentHoldsMoreThanOneMutation(t *testing.T) {
	var manifest map[string]string
	if err := json.Unmarshal(documents, &manifest); err != nil {
		t.Fatal(err)
	}
	for _, text := range manifest {
		doc, err := parser.ParseQuery(&ast.Source{Input: text})
		if err != nil {
			t.Fatal(err)
		}
		for _, op := range doc.Operations {
			if op.Operation == ast.Mutation && len(op.SelectionSet) > 1 {
				t.Errorf("%s has %d root mutations: the rate limit counts one request (ratelimit.go price)", op.Name, len(op.SelectionSet))
			}
		}
	}
}

const setConsentMutation = `mutation($p: ConsentPurpose!, $g: Boolean!, $v: String!) { setConsent(purpose: $p, granted: $g, policyVersion: $v) { consent { purpose granted policyVersion } childrenDeleted userErrors { code } } }`

// The second mutation, through the real serve: a browser's cookie needs the CSRF token (no line of
// RequireCSRF is special-cased for it), the answer reaches the shopper, and an old policy version is POLICY_OUTDATED.
func TestSetConsentEndToEnd(t *testing.T) {
	g := startProfileGW(t, "dev")
	access := g.token(t, "u-1", "sid-1")
	good, _ := g.csrf.Issue("sid-1")
	vars := func(v string) map[string]any { return map[string]any{"p": "CHILD_DATA", "g": false, "v": v} }

	before := g.user.count(userv1connect.UserServiceSetConsentProcedure)
	for name, h := range map[string]http.Header{"no csrf token": {"Cookie": {"__Host-access=" + access}}, "no header": browser(access, good, false)} {
		resp, r := g.do(t, setConsentMutation, vars("2026-09-01"), h)
		if resp.StatusCode != 403 || r.code() != "FORBIDDEN" || g.user.count(userv1connect.UserServiceSetConsentProcedure) != before {
			t.Errorf("%s: %d %+v, user called: %v", name, resp.StatusCode, r.Errors, g.user.count(userv1connect.UserServiceSetConsentProcedure) != before)
		}
	}
	resp, r := g.do(t, setConsentMutation, vars("2026-09-01"), browser(access, good, true))
	if resp.StatusCode != 200 || len(r.Errors) != 0 || !strings.Contains(string(r.Data["setConsent"]), `"childrenDeleted":1`) || g.user.last().caller != "u-1" {
		t.Errorf("with the token: %d %+v %s", resp.StatusCode, r.Errors, r.Data["setConsent"])
	}
	if _, r := g.do(t, setConsentMutation, vars("2025-01-01"), bearer(access)); len(r.Errors) != 0 ||
		!strings.Contains(string(r.Data["setConsent"]), `"consent":null`) || !strings.Contains(string(r.Data["setConsent"]), `"userErrors":[{"code":"POLICY_OUTDATED"}]`) {
		t.Errorf("an old version: %+v %s, want the user error POLICY_OUTDATED", r.Errors, r.Data["setConsent"])
	}
	// And the viewer reads the answers back, with null for what was never answered.
	_, r = g.do(t, `{ viewer { consents { purpose granted policyVersion updatedAt } } }`, nil, bearer(access))
	if r.code() != nil || !strings.Contains(string(r.Data["viewer"]), `{"purpose":"PERSONALIZATION","granted":false,"policyVersion":null,"updatedAt":null}`) ||
		!strings.Contains(string(r.Data["viewer"]), `{"purpose":"MARKETING","granted":true,"policyVersion":"2026-09-01","updatedAt":"2026-10-01T03:04:05Z"}`) {
		t.Errorf("%+v %s", r.Errors, r.Data["viewer"])
	}
}
