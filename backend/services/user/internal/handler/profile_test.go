package handler_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// spyProfile records for whom each use case ran; the rest of the interface is never reached here.
type spyProfile struct {
	handler.ProfileUseCases
	mu         sync.Mutex
	users      []string
	err        error // what AddChild answers
	gotChild   model.Child
	gotConsent []any
}

func (s *spyProfile) AddChild(_ context.Context, _ string, in model.Child) (model.Child, error) {
	s.gotChild = in
	return model.Child{}, s.err
}

func (s *spyProfile) Get(_ context.Context, u string) (model.Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users = append(s.users, u)
	return model.Profile{MaskedPhone: "+84 9** *** 678"}, nil
}

func (s *spyProfile) SetConsent(_ context.Context, u, purpose string, granted bool, version string) (model.SetConsentResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users, s.gotConsent = append(s.users, u), []any{purpose, granted, version}
	return model.SetConsentResult{Consent: model.Consent{Purpose: purpose, Granted: granted, PolicyVersion: version}, ChildrenDeleted: 2}, s.err
}

func (s *spyProfile) Provinces(context.Context) ([]model.Division, error) {
	return []model.Division{{Code: "P1", Name: "Hà Nội"}}, nil
}

func profileClient(t *testing.T, v handler.TokenVerifier, spy *spyProfile) userv1connect.UserServiceClient {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(userv1connect.NewUserServiceHandler(handler.NewUserServer(fake{}, fakeSessions{}, fakeTokens{}, spy, nil, slog.New(slog.NewTextHandler(io.Discard, nil))),
		connect.WithInterceptors(handler.ForwardedUser(v))))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return userv1connect.NewUserServiceClient(http.DefaultClient, srv.URL)
}

func issuer(t *testing.T, b byte) *authn.Issuer {
	t.Helper()
	i, err := authn.NewIssuer(strings.Repeat(string("0123456789abcdef"[b%16]), 64))
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func getProfile(c userv1connect.UserServiceClient, token string) error {
	req := connect.NewRequest(&userv1.GetProfileRequest{})
	if token != "" {
		req.Header().Set(authn.UserTokenHeader, token)
	}
	_, err := c.GetProfile(context.Background(), req)
	return err
}

// The caller is the sub of a token user itself signed, and nothing else: a missing, broken,
// expired, foreign or differently-signed token is UNAUTHENTICATED and reaches no use case.
func TestOnlyAValidForwardedTokenNamesTheCaller(t *testing.T) {
	mine, foreign := issuer(t, 1), issuer(t, 2)
	spy := &spyProfile{}
	c := profileClient(t, mine, spy)
	good, _ := mine.Issue("user-a", "sid-1")
	other, _ := mine.Issue("user-b", "sid-2")
	old, _ := mine.IssueAt("user-a", "sid-1", time.Now().Add(-time.Hour))
	alien, _ := foreign.Issue("user-a", "sid-1")
	flipped := []byte(good)
	flipped[len(flipped)-3] ^= 1

	for name, tok := range map[string]string{"none": "", "garbage": "x.y.z", "expired": old, "another issuer": alien, "one character changed": string(flipped)} {
		if err := getProfile(c, tok); connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("%s: %v, want Unauthenticated", name, err)
		}
	}
	if len(spy.users) != 0 {
		t.Fatalf("a use case ran for %v without a valid token", spy.users)
	}
	for tok, want := range map[string]string{good: "user-a", other: "user-b"} {
		if err := getProfile(c, tok); err != nil {
			t.Fatal(err)
		}
		if got := spy.users[len(spy.users)-1]; got != want {
			t.Errorf("the use case ran for %q, want %q", got, want)
		}
	}
}

// Reference data needs no user: a broken token on it changes nothing.
func TestReferenceDataNeedsNoToken(t *testing.T) {
	c := profileClient(t, issuer(t, 1), &spyProfile{})
	req := connect.NewRequest(&userv1.ListProvincesRequest{})
	req.Header().Set(authn.UserTokenHeader, "garbage")
	r, err := c.ListProvinces(context.Background(), req)
	if err != nil || len(r.Msg.GetProvinces()) != 1 {
		t.Errorf("%v %v", r, err)
	}
}

func TestProfileErrorsMapToOneCodeEach(t *testing.T) {
	mine := issuer(t, 1)
	tok, _ := mine.Issue("u", "s")
	for _, tc := range []struct {
		err  error
		want connect.Code
	}{
		{model.ErrUnauthenticated, connect.CodeUnauthenticated}, {model.ErrNotFound, connect.CodeNotFound},
		{model.ErrLimitReached, connect.CodeResourceExhausted}, {model.ErrInvalidArgument, connect.CodeInvalidArgument},
	} {
		c := profileClient(t, mine, &spyProfile{err: tc.err})
		req := connect.NewRequest(&userv1.AddChildRequest{})
		req.Header().Set(authn.UserTokenHeader, tok)
		if _, err := c.AddChild(context.Background(), req); connect.CodeOf(err) != tc.want {
			t.Errorf("%v → %v, want %v", tc.err, connect.CodeOf(err), tc.want)
		}
	}
}

// The message's fields reach the use case in their own slots: a swapped field would fail here.
func TestChildFieldsReachTheUseCaseByName(t *testing.T) {
	mine := issuer(t, 1)
	tok, _ := mine.Issue("u", "s")
	spy := &spyProfile{}
	req := connect.NewRequest(&userv1.AddChildRequest{Nickname: "nick", BirthMonth: "2026-03", Gender: "MALE"})
	req.Header().Set(authn.UserTokenHeader, tok)
	if _, err := profileClient(t, mine, spy).AddChild(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if want := (model.Child{Nickname: "nick", BirthMonth: "2026-03", Gender: "MALE"}); spy.gotChild != want {
		t.Errorf("got %+v, want %+v", spy.gotChild, want)
	}
}

// SetConsent acts for the token's user, passes the three fields in their own slots and reports the count.
func TestSetConsentActsForTheCallerAndAnswersWhatIsInForce(t *testing.T) {
	mine := issuer(t, 1)
	tok, _ := mine.Issue("user-a", "s")
	spy := &spyProfile{}
	c := profileClient(t, mine, spy)
	req := connect.NewRequest(&userv1.SetConsentRequest{Purpose: "CHILD_DATA", Granted: false, PolicyVersion: "2026-09-01"})
	if _, err := c.SetConsent(context.Background(), req); connect.CodeOf(err) != connect.CodeUnauthenticated || len(spy.users) != 0 {
		t.Fatalf("no token: %v, ran for %v", err, spy.users)
	}
	req.Header().Set(authn.UserTokenHeader, tok)
	r, err := c.SetConsent(context.Background(), req)
	if err != nil || r.Msg.GetChildrenDeleted() != 2 || r.Msg.GetConsent().GetPurpose() != "CHILD_DATA" || r.Msg.GetConsent().GetPolicyVersion() != "2026-09-01" ||
		spy.users[0] != "user-a" || spy.gotConsent[0] != "CHILD_DATA" || spy.gotConsent[1] != false || spy.gotConsent[2] != "2026-09-01" {
		t.Errorf("%v %v %v %v", r, err, spy.users, spy.gotConsent)
	}
}
