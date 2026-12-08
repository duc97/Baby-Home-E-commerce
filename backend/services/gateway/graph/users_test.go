package graph_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

// fakeUsers counts calls and answers with err when set.
type fakeUsers struct {
	graph.Users
	calls int
	err   error
}

func (f *fakeUsers) Profile(context.Context) (*model.Viewer, error) {
	f.calls++
	return &model.Viewer{Phone: "+84 9** *** 678", Children: []*model.Child{}, Addresses: []*model.Address{}, NotificationPreferences: []*model.NotificationPreference{}}, f.err
}

func (f *fakeUsers) AddChild(context.Context, model.ChildInput) (*model.Child, error) {
	f.calls++
	return &model.Child{ID: "c1", Nickname: "Bé"}, f.err
}

func (f *fakeUsers) SetConsent(_ context.Context, purpose model.ConsentPurpose, granted bool, _ string) (*model.SetConsentPayload, error) {
	f.calls++
	return &model.SetConsentPayload{Consent: &model.Consent{Purpose: purpose, Granted: granted}, ChildrenDeleted: 2}, f.err
}

func (f *fakeUsers) RemoveAddress(context.Context, string) error { f.calls++; return f.err }

func (f *fakeUsers) Provinces(context.Context) ([]*model.Division, error) {
	f.calls++
	return []*model.Division{{Code: "P1", Name: "Hà Nội"}}, f.err
}

// asShopper runs a query through the real handler with the identity the session middleware would have set.
func asShopper(t *testing.T, u *fakeUsers, id session.Identity, query string) response {
	t.Helper()
	var logs bytes.Buffer
	srv := handler.New(graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{Users: u}, Complexity: graph.Complexity()}))
	srv.AddTransport(transport.POST{})
	graph.Limit(srv)
	srv.SetErrorPresenter(graph.PresentError(slog.New(slog.NewTextHandler(&logs, nil))))
	body, _ := json.Marshal(map[string]string{"query": query})
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body)).WithContext(session.With(context.Background(), id))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	raw, _ := io.ReadAll(rec.Result().Body)
	var r response
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatalf("%q: %v", raw, err)
	}
	return r
}

var signedIn = session.Identity{UserID: "u-1", Token: "tok"}

func TestOnlyASignedInShopperReachesTheUserService(t *testing.T) {
	const mutation = `mutation { addChild(input: {nickname: "a", birthMonth: "2026-03"}) { id } }`
	for name, tc := range map[string]struct {
		id   session.Identity
		want any
		sub  string
	}{
		"anonymous":   {session.Identity{}, "UNAUTHENTICATED", ""},
		"expired":     {session.Identity{Expired: true}, "UNAUTHENTICATED", "TOKEN_EXPIRED"},
		"no keys yet": {session.Identity{Unavailable: true}, "UNAVAILABLE", ""},
		"signed in":   {signedIn, nil, ""},
	} {
		u := &fakeUsers{}
		r := asShopper(t, u, tc.id, mutation)
		if code(r) != tc.want {
			t.Errorf("%s: %+v", name, r.Errors)
		}
		if tc.sub != "" && r.Errors[0].Extensions["reason"] != tc.sub {
			t.Errorf("%s: reason %v", name, r.Errors[0].Extensions["reason"])
		}
		if (u.calls == 1) != (tc.want == nil) {
			t.Errorf("%s: %d user calls", name, u.calls)
		}
	}
	// the same for the other write that returns nothing
	u := &fakeUsers{}
	if r := asShopper(t, u, session.Identity{}, `mutation { removeAddress(id: "x") }`); code(r) != "UNAUTHENTICATED" || u.calls != 0 {
		t.Errorf("anonymous removeAddress: %+v, %d calls", r.Errors, u.calls)
	}
}

func TestViewerAsksUserOnlyForWhatItSelects(t *testing.T) {
	for query, calls := range map[string]int{
		`{ viewer { id } }`:                                  0,
		`{ viewer { id __typename } }`:                       0,
		`{ viewer { phone } }`:                               1,
		`{ viewer { consents { purpose granted } } }`:        1,
		`{ viewer { children { id } } }`:                     1,
		`{ viewer { ...F } } fragment F on Viewer { phone }`: 1,
		`{ viewer { id phone children { id } addresses { id } notificationPreferences { topic } } }`: 1,
	} {
		u := &fakeUsers{}
		r := asShopper(t, u, signedIn, query)
		if r.Errors != nil || u.calls != calls {
			t.Errorf("%s: %d user calls, want %d (%+v)", query, u.calls, calls, r.Errors)
		}
	}
	u := &fakeUsers{}
	if r := asShopper(t, u, session.Identity{}, `{ viewer { phone } }`); string(r.Data["viewer"]) != "null" || u.calls != 0 {
		t.Errorf("anonymous viewer: %+v, %d calls", r, u.calls)
	}
}

func TestUserErrorsReachTheClientAsTheirCodes(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{model.ErrNotFound, "NOT_FOUND"}, {model.ErrLimitReached, "LIMIT_REACHED"}, {model.ErrPolicyOutdated, "POLICY_OUTDATED"}, {model.ErrConsentRequired, "CONSENT_REQUIRED"}, {model.ErrInvalidArgument, "BAD_USER_INPUT"},
		{model.ErrTokenExpired, "UNAUTHENTICATED"}, {model.ErrUnavailable, "SERVICE_UNAVAILABLE"}, {fmt.Errorf("pq: boom +84912345678"), "INTERNAL"},
	} {
		r := asShopper(t, &fakeUsers{err: tc.err}, signedIn, `mutation { addChild(input: {nickname: "a", birthMonth: "2026-03"}) { id } }`)
		if code(r) != tc.want {
			t.Errorf("%v → %v, want %s", tc.err, code(r), tc.want)
		}
		if strings.Contains(r.Errors[0].Message, "boom") {
			t.Errorf("an internal error's text reached the client: %q", r.Errors[0].Message)
		}
	}
}

func TestProvincesNeedNoSignIn(t *testing.T) {
	u := &fakeUsers{}
	if r := asShopper(t, u, session.Identity{}, `{ provinces { code name } }`); r.Errors != nil || u.calls != 1 {
		t.Errorf("%+v, %d calls", r.Errors, u.calls)
	}
}

// A document is limited in what it may ask: writes are dear enough that one request holds only a few.
func TestAFloodOfWritesInOneDocumentIsRefused(t *testing.T) {
	doc := func(n int) string {
		var b strings.Builder
		b.WriteString("mutation {")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, ` a%d: addChild(input: {nickname: "a", birthMonth: "2026-03"}) { id }`, i)
		}
		return b.String() + "}"
	}
	if r := asShopper(t, &fakeUsers{}, signedIn, doc(5)); r.Errors != nil {
		t.Errorf("5 writes: %+v", r.Errors)
	}
	u := &fakeUsers{}
	if r := asShopper(t, u, signedIn, doc(7)); code(r) != "COMPLEXITY_LIMIT_EXCEEDED" || u.calls != 0 {
		t.Errorf("7 writes: %+v, %d calls", r.Errors, u.calls)
	}
}

// Object-level authorisation starts in the schema: children and addresses hang off Viewer only,
// there is no way to reach a user or a record by id, and no write names a user.
func TestTheSchemaHasNoWayToAnotherUsersData(t *testing.T) {
	schema := graph.NewExecutableSchema(graph.Config{}).Schema()
	personal := map[string]bool{"Child": true, "Address": true, "NotificationPreference": true}
	for name, def := range schema.Types {
		if strings.HasPrefix(name, "__") {
			continue
		}
		for _, f := range def.Fields {
			if personal[f.Type.Name()] && name != "Viewer" && name != "Mutation" {
				t.Errorf("%s.%s exposes personal data outside Viewer", name, f.Name)
			}
			for _, a := range f.Arguments {
				if n := strings.ToLower(a.Name); strings.Contains(n, "user") || n == "owner" || n == "customer" {
					t.Errorf("%s.%s takes %q: a caller must not name a user", name, f.Name, a.Name)
				}
			}
		}
	}
	for _, f := range schema.Query.Fields {
		if f.Name == "node" || f.Name == "nodes" || f.Name == "user" || f.Name == "child" || f.Name == "address" {
			t.Errorf("Query.%s exists", f.Name)
		}
	}
	for _, in := range []string{"ChildInput", "AddressInput", "NotificationPreferenceInput"} {
		for _, f := range schema.Types[in].Fields {
			if strings.Contains(strings.ToLower(f.Name), "user") {
				t.Errorf("%s.%s names a user", in, f.Name)
			}
		}
	}
	// Viewer's id field comes from the token, and a mutation's `id` is a child or address id, never a user.
	for _, f := range schema.Mutation.Fields {
		if f.Type.Name() == "User" || f.Type.Name() == "Viewer" {
			t.Errorf("Mutation.%s returns %s", f.Name, f.Type.Name())
		}
	}
}

func TestSetConsentTakesOnlyTheThreeChoicesAndAnswersTheCount(t *testing.T) {
	const ok = `mutation { setConsent(purpose: CHILD_DATA, granted: false, policyVersion: "2026-09-01") { consent { purpose granted policyVersion updatedAt } childrenDeleted } }`
	u := &fakeUsers{}
	r := asShopper(t, u, signedIn, ok)
	if r.Errors != nil || u.calls != 1 || !strings.Contains(string(r.Data["setConsent"]), `"childrenDeleted":2`) || !strings.Contains(string(r.Data["setConsent"]), `"purpose":"CHILD_DATA"`) {
		t.Errorf("%+v %d %s", r.Errors, u.calls, r.Data["setConsent"])
	}
	for name, q := range map[string]string{
		"TERMS is not settable":     `mutation { setConsent(purpose: TERMS, granted: true, policyVersion: "2026-09-01") { childrenDeleted } }`,
		"a lower-case purpose":      `mutation { setConsent(purpose: marketing, granted: true, policyVersion: "2026-09-01") { childrenDeleted } }`,
		"no policy version":         `mutation { setConsent(purpose: MARKETING, granted: true) { childrenDeleted } }`,
		"no answer":                 `mutation { setConsent(purpose: MARKETING, policyVersion: "2026-09-01") { childrenDeleted } }`,
		"a source the client picks": `mutation { setConsent(purpose: MARKETING, granted: true, policyVersion: "2026-09-01", source: IOS) { childrenDeleted } }`,
	} {
		u := &fakeUsers{}
		if r := asShopper(t, u, signedIn, q); r.Errors == nil || u.calls != 0 {
			t.Errorf("%s: %+v, %d user calls", name, r.Errors, u.calls)
		}
	}
	u = &fakeUsers{}
	if r := asShopper(t, u, session.Identity{}, ok); code(r) != "UNAUTHENTICATED" || u.calls != 0 {
		t.Errorf("anonymous: %+v, %d calls", r.Errors, u.calls)
	}
}
