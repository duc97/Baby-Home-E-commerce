package graph_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/csrf"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

var (
	keyA = strings.Repeat("0a", 32)
	keyB = strings.Repeat("0b", 32)
)

func mustKeys(t *testing.T, text string) csrf.Keys {
	t.Helper()
	k, err := csrf.ParseKeys(text)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// fakeVerifier: "A" is user a in session sid-a, "B" is user b in sid-b, "old" has no sid, "exp" is expired.
type fakeVerifier struct{}

func (fakeVerifier) Verify(_ context.Context, tok string) (string, string, authn.Result) {
	switch tok {
	case "A":
		return "a", "sid-a", authn.Valid
	case "B":
		return "b", "sid-b", authn.Valid
	case "old":
		return "a", "", authn.Valid
	case "":
		return "", "", authn.NoToken
	case "exp":
		return "", "", authn.Expired
	}
	return "", "", authn.Invalid
}

// gate runs the real session middleware and the real CSRF operation middleware, with an inner
// handler that stands in for gqlgen: it runs the operation and, like gqlgen, answers 200.
// reached says whether the operation ran; the body is the Identity's CSRFValid.
func gate(t *testing.T, op ast.Operation, keys csrf.Keys) (srv *httptest.Server, reached *bool) {
	t.Helper()
	reached = new(bool)
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := graphql.WithOperationContext(r.Context(), &graphql.OperationContext{Operation: &ast.OperationDefinition{Operation: op}})
		resp := graph.RequireCSRF()(ctx, func(context.Context) graphql.ResponseHandler {
			*reached = true
			return graphql.OneShot(&graphql.Response{Data: []byte(`{}`)})
		})(ctx)
		_, _ = io.WriteString(w, string(resp.Data)+string(errorsJSON(resp)))
	})
	srv = httptest.NewServer(session.Middleware(fakeVerifier{}, keys, slog.New(slog.DiscardHandler))(inner))
	t.Cleanup(srv.Close)
	return srv, reached
}

func errorsJSON(r *graphql.Response) []byte {
	if len(r.Errors) == 0 {
		return nil
	}
	return []byte(r.Errors[0].Extensions["code"].(string) + "/" + r.Errors[0].Extensions["reason"].(string))
}

// do sends a POST with the given session cookie, CSRF header and csrf cookie.
func do(t *testing.T, srv *httptest.Server, hdr map[string]string, cookies ...string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader("{}"))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	req.Header.Set("Cookie", strings.Join(cookies, "; "))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestCSRFIsCheckedOnACookieMutation(t *testing.T) {
	keys := mustKeys(t, keyA)
	forA, _ := keys.Issue("sid-a")
	forB, _ := keys.Issue("sid-b")
	other, _ := mustKeys(t, keyB).Issue("sid-a") // signed with a key nobody configured
	// well-formed, 22 + 1 + 43 characters, but not a MAC of this session: what a hostile subdomain can plant
	planted := strings.Repeat("A", 22) + "." + strings.Repeat("A", 43)
	access := func(tok string) string { return session.CookieName + "=" + tok }
	tossed := func(v string) string { return csrf.CookieName + "=" + v }
	hdr := func(v string) map[string]string { return map[string]string{csrf.HeaderName: v} }

	// Change the last character to one that differs from it: swapping in a fixed "A" left the
	// token unchanged whenever it already ended in "A" (about 1 run in 64).
	badMAC := forA[:len(forA)-1] + "A"
	if strings.HasSuffix(forA, "A") {
		badMAC = forA[:len(forA)-1] + "B"
	}
	for name, tc := range map[string]struct {
		h       map[string]string
		cookies []string
		want    bool
	}{
		"valid":                   {hdr(forA), []string{access("A"), tossed(forA)}, true},
		"no header":               {nil, []string{access("A"), tossed(forA)}, false},
		"no csrf cookie":          {hdr(forA), []string{access("A")}, false},
		"malformed":               {hdr("nope"), []string{access("A"), tossed("nope")}, false},
		"wrong mac":               {hdr(badMAC), []string{access("A"), tossed(badMAC)}, false},
		"header differs":          {hdr(forA), []string{access("A"), tossed(forB)}, false},
		"user A token, B session": {hdr(forA), []string{access("B"), tossed(forA)}, false},
		"unknown key":             {hdr(other), []string{access("A"), tossed(other)}, false},
		"cookie tossing":          {hdr(planted), []string{access("A"), tossed(planted)}, false},
		"cross-site":              {map[string]string{csrf.HeaderName: forA, "Sec-Fetch-Site": "cross-site"}, []string{access("A"), tossed(forA)}, false},
		"same-site (subdomain)":   {map[string]string{csrf.HeaderName: forA, "Sec-Fetch-Site": "same-site"}, []string{access("A"), tossed(forA)}, false},
		"same-origin says so":     {map[string]string{csrf.HeaderName: forA, "Sec-Fetch-Site": "same-origin"}, []string{access("A"), tossed(forA)}, true},
		"token issued before sid": {hdr(forA), []string{access("old"), tossed(forA)}, false},
	} {
		srv, reached := gate(t, ast.Mutation, keys)
		status, body := do(t, srv, tc.h, tc.cookies...)
		switch {
		case tc.want && (status != 200 || !*reached):
			t.Errorf("%s: %d %q reached=%v, want the mutation to run", name, status, body, *reached)
		case !tc.want && (status != 403 || *reached || !strings.Contains(body, "FORBIDDEN/CSRF")):
			t.Errorf("%s: %d %q reached=%v, want 403 FORBIDDEN/CSRF", name, status, body, *reached)
		}
	}
}

func TestOnlyAPrivilegedCookieMutationNeedsCSRF(t *testing.T) {
	keys := mustKeys(t, keyA)
	for name, tc := range map[string]struct {
		op      ast.Operation
		h       map[string]string
		cookies []string
	}{
		"bearer mutation":           {ast.Mutation, map[string]string{"Authorization": "Bearer A"}, nil},
		"anonymous mutation":        {ast.Mutation, nil, nil},
		"expired cookie mutation":   {ast.Mutation, nil, []string{session.CookieName + "=exp"}}, // the resolver answers TOKEN_EXPIRED
		"cookie query, no csrf":     {ast.Query, nil, []string{session.CookieName + "=A"}},
		"bearer wins over a cookie": {ast.Mutation, map[string]string{"Authorization": "Bearer A"}, []string{session.CookieName + "=B"}},
	} {
		srv, reached := gate(t, tc.op, keys)
		if status, body := do(t, srv, tc.h, tc.cookies...); status != 200 || !*reached {
			t.Errorf("%s: %d %q reached=%v, want it to run", name, status, body, *reached)
		}
	}
}

func TestAnOldKeyStillVerifies(t *testing.T) {
	old, _ := mustKeys(t, keyB).Issue("sid-a")
	srv, reached := gate(t, ast.Mutation, mustKeys(t, keyA+"\n"+keyB)) // keyB was rotated out of first place
	if status, body := do(t, srv, map[string]string{csrf.HeaderName: old}, session.CookieName+"=A", csrf.CookieName+"="+old); status != 200 || !*reached {
		t.Errorf("%d %q", status, body)
	}
}
