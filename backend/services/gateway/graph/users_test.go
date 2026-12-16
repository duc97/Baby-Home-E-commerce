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
func (f *fakeUsers) RemoveChild(context.Context, string) error   { f.calls++; return f.err }
func (f *fakeUsers) DeleteAccount(context.Context, string, string) error {
	f.calls++
	return f.err
}
func (f *fakeUsers) RequestAccountDeletionOtp(context.Context) (string, error) { return "r1", f.err }
func (f *fakeUsers) UpdateChild(_ context.Context, id string, _ model.ChildInput) (*model.Child, error) {
	return &model.Child{ID: id}, f.err
}
func (f *fakeUsers) AddAddress(context.Context, model.AddressInput) (*model.Address, error) {
	return &model.Address{ID: "a1"}, f.err
}
func (f *fakeUsers) UpdateAddress(_ context.Context, id string, _ model.AddressInput) (*model.Address, error) {
	return &model.Address{ID: id}, f.err
}
func (f *fakeUsers) SetDefaultAddress(_ context.Context, id string) (*model.Address, error) {
	return &model.Address{ID: id}, f.err
}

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
	const mutation = `mutation { addChild(input: {nickname: "a", birthMonth: "2026-03"}) { child { id } userErrors { code } } }`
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
	if r := asShopper(t, u, session.Identity{}, `mutation { removeAddress(id: "x") { removedAddressId } }`); code(r) != "UNAUTHENTICATED" || u.calls != 0 {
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

// What the shopper can act on is data in userErrors (backend-plan.html §3.3); the rest stays in errors.
func TestRefusalsAreUserErrorsAndTheRestStayErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{model.ErrNotFound, "NOT_FOUND"}, {model.ErrLimitReached, "LIMIT_REACHED"}, {model.ErrPolicyOutdated, "POLICY_OUTDATED"}, {model.ErrConsentRequired, "CONSENT_REQUIRED"},
		{model.ErrRoleHeld, "ROLE_HELD"}, {model.ErrInvalidOTP, "INVALID_OTP"}, {model.ErrOTPExpired, "OTP_EXPIRED"},
	} {
		r := asShopper(t, &fakeUsers{err: tc.err}, signedIn, `mutation { addChild(input: {nickname: "a", birthMonth: "2026-03"}) { child { id } userErrors { code message } } }`)
		var p struct {
			Child      *struct{ ID string }
			UserErrors []struct{ Code, Message string }
		}
		if err := json.Unmarshal(r.Data["addChild"], &p); err != nil || r.Errors != nil || p.Child != nil || len(p.UserErrors) != 1 || p.UserErrors[0].Code != tc.want {
			t.Errorf("%v → %s %+v, want the user error %s", tc.err, r.Data["addChild"], r.Errors, tc.want)
		}
	}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{model.ErrInvalidArgument, "BAD_USER_INPUT"},
		{model.ErrTokenExpired, "UNAUTHENTICATED"}, {model.ErrUnavailable, "SERVICE_UNAVAILABLE"}, {fmt.Errorf("pq: boom +84912345678"), "INTERNAL"},
	} {
		r := asShopper(t, &fakeUsers{err: tc.err}, signedIn, `mutation { addChild(input: {nickname: "a", birthMonth: "2026-03"}) { child { id } userErrors { code } } }`)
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
			fmt.Fprintf(&b, ` a%d: addChild(input: {nickname: "a", birthMonth: "2026-03"}) { child { id } }`, i)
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
	// A mutation's payload may carry what the mutation wrote, as long as only Mutation returns that payload.
	payloads := map[string]bool{}
	for _, f := range schema.Mutation.Fields {
		payloads[f.Type.Name()] = true
	}
	for name, def := range schema.Types {
		for _, f := range def.Fields {
			if payloads[f.Type.Name()] && name != "Mutation" && !strings.HasPrefix(name, "__") {
				t.Errorf("%s.%s returns the mutation payload %s outside Mutation", name, f.Name, f.Type.Name())
			}
		}
	}
	for name, def := range schema.Types {
		if strings.HasPrefix(name, "__") {
			continue
		}
		for _, f := range def.Fields {
			if personal[f.Type.Name()] && name != "Viewer" && name != "Mutation" && !payloads[name] {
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

// An account payload is the result or a user error, never both and never neither: the client
// branches on userErrors alone (storefront refused()).
func TestAnAccountPayloadIsItsResultOrAUserErrorNeverBoth(t *testing.T) {
	const child, addr = `{nickname: "a", birthMonth: "2026-03"}`, `{label: "Nhà", recipientName: "A", phone: "0912345678", provinceCode: "01", wardCode: "001", streetLine: "1 Phố"}`
	for _, m := range [][2]string{ // the call, then its result field
		{`addChild(input: ` + child + `)`, "child { id }"}, {`updateChild(id: "c1", input: ` + child + `)`, "child { id }"},
		{`removeChild(id: "c1")`, "removedChildId"}, {`addAddress(input: ` + addr + `)`, "address { id }"},
		{`updateAddress(id: "a1", input: ` + addr + `)`, "address { id }"}, {`removeAddress(id: "a1")`, "removedAddressId"},
		{`setDefaultAddress(id: "a1")`, "address { id }"}, {`setConsent(purpose: MARKETING, granted: true, policyVersion: "v1")`, "consent { granted }"},
		{`requestAccountDeletionOtp`, "requestId"}, {`deleteAccount(requestId: "r1", otp: "123456")`, "ok"},
	} {
		name, result := strings.SplitN(m[0], "(", 2)[0], strings.Fields(m[1])[0]
		for _, refused := range []bool{false, true} {
			u := &fakeUsers{}
			if refused {
				u.err = model.ErrNotFound
			}
			r := asShopper(t, u, signedIn, "mutation { "+m[0]+" { "+m[1]+" userErrors { code } } }")
			var p map[string]json.RawMessage
			if err := json.Unmarshal(r.Data[name], &p); err != nil || r.Errors != nil {
				t.Fatalf("%s (refused %v): %s %+v", name, refused, r.Data[name], r.Errors)
			}
			got := string(p[result]) != "null" && string(p[result]) != "false"
			if got == refused || (string(p["userErrors"]) == "[]") == refused {
				t.Errorf("%s (refused %v): %s, want exactly one of %s and a user error", name, refused, r.Data[name], result)
			}
		}
	}
}

// Every mutation follows the payload convention (backend-plan.html §3.3), so a new one cannot skip it.
// mergeCart reports per line in `notes` instead, by design.
func TestEveryMutationReturnsAPayloadWithUserErrors(t *testing.T) {
	schema := graph.NewExecutableSchema(graph.Config{}).Schema()
	for _, f := range schema.Mutation.Fields {
		if f.Type.Name() == "MergeCartPayload" {
			continue
		}
		ue := schema.Types[f.Type.Name()].Fields.ForName("userErrors")
		if !f.Type.NonNull || ue == nil || ue.Type.String() != "["+ue.Type.Name()+"!]!" {
			t.Errorf("Mutation.%s: %s, want a non-null payload with userErrors: [X!]!", f.Name, f.Type)
		}
	}
}
