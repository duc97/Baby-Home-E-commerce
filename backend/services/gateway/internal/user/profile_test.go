package user_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/catalog"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

type spy struct {
	userv1connect.UnimplementedUserServiceHandler
	mu         sync.Mutex
	headers    map[string]string // procedure -> X-User-Token received
	err        error
	gotConsent *userv1.SetConsentRequest
}

func (s *spy) note(proc string, h http.Header) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.headers[proc] = h.Get(authn.UserTokenHeader)
}

func (s *spy) GetProfile(_ context.Context, r *connect.Request[userv1.GetProfileRequest]) (*connect.Response[userv1.GetProfileResponse], error) {
	s.note("GetProfile", r.Header())
	return connect.NewResponse(&userv1.GetProfileResponse{MaskedPhone: "+84 9** *** 678", Children: []*userv1.Child{{Id: "c", Gender: ""}}}), s.err
}

func (s *spy) ListProvinces(_ context.Context, r *connect.Request[userv1.ListProvincesRequest]) (*connect.Response[userv1.ListProvincesResponse], error) {
	s.note("ListProvinces", r.Header())
	return connect.NewResponse(&userv1.ListProvincesResponse{}), nil
}

func (s *spy) SetConsent(_ context.Context, r *connect.Request[userv1.SetConsentRequest]) (*connect.Response[userv1.SetConsentResponse], error) {
	s.note("SetConsent", r.Header())
	s.gotConsent = r.Msg
	return connect.NewResponse(&userv1.SetConsentResponse{Consent: &userv1.Consent{Purpose: r.Msg.GetPurpose(), Granted: r.Msg.GetGranted()}, ChildrenDeleted: 3}), s.err
}

func (s *spy) RemoveChild(_ context.Context, r *connect.Request[userv1.RemoveChildRequest]) (*connect.Response[userv1.RemoveChildResponse], error) {
	s.note("RemoveChild", r.Header())
	return nil, s.err
}

func newClient(t *testing.T, s *spy) *user.Client {
	t.Helper()
	s.headers = map[string]string{}
	return serve(t, s)
}

func serve(t *testing.T, s userv1connect.UserServiceHandler) *user.Client {
	t.Helper()
	path, h := userv1connect.NewUserServiceHandler(s)
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return user.New(catalog.HTTPClient(), srv.URL, time.Second, user.Resilience{MaxInFlight: 4, Logger: slog.New(slog.DiscardHandler)})
}

func TestTheVerifiedTokenTravelsOnlyWithTheCallsThatNeedAUser(t *testing.T) {
	for name, tc := range map[string]struct {
		id   session.Identity
		want string
	}{
		"signed in":              {session.Identity{UserID: "u-1", Token: "the-token"}, "the-token"},
		"anonymous":              {session.Identity{}, ""},
		"expired":                {session.Identity{Expired: true}, ""},
		"no keys yet":            {session.Identity{Unavailable: true}, ""},
		"a token without a user": {session.Identity{Token: "stray"}, ""},
	} {
		s := &spy{}
		c := newClient(t, s)
		ctx := session.With(context.Background(), tc.id)
		if _, err := c.Profile(ctx); err != nil {
			t.Fatal(err)
		}
		_ = c.RemoveChild(ctx, "x")
		if _, err := c.Provinces(ctx); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"GetProfile": tc.want, "RemoveChild": tc.want, "ListProvinces": ""} // reference data never carries a token
		for proc, w := range want {
			if got, ok := s.headers[proc]; !ok || got != w {
				t.Errorf("%s: %s sent %q (seen %v), want %q", name, proc, got, ok, w)
			}
		}
	}
}

func TestUserAnswersBecomeTheModelsErrors(t *testing.T) {
	for _, tc := range []struct {
		code connect.Code
		want error
	}{
		{connect.CodeUnauthenticated, model.ErrTokenExpired}, {connect.CodeNotFound, model.ErrNotFound},
		{connect.CodeInvalidArgument, model.ErrInvalidArgument}, {connect.CodeResourceExhausted, model.ErrLimitReached},
		{connect.CodeUnavailable, model.ErrUnavailable}, {connect.CodeInternal, model.ErrUnavailable},
	} {
		c := newClient(t, &spy{err: connect.NewError(tc.code, errors.New("x"))})
		if err := c.RemoveChild(session.With(context.Background(), session.Identity{UserID: "u", Token: "t"}), "x"); !errors.Is(err, tc.want) {
			t.Errorf("%v → %v, want %v", tc.code, err, tc.want)
		}
	}
}

func TestAnEmptyGenderIsNullAndAProfileIsNeverNil(t *testing.T) {
	c := newClient(t, &spy{})
	v, err := c.Profile(session.With(context.Background(), session.Identity{UserID: "u", Token: "t"}))
	if err != nil || v.Children[0].Gender != nil || v.Addresses == nil || v.Phone != "+84 9** *** 678" {
		t.Errorf("%+v, %v", v, err)
	}
}

// FAILED_PRECONDITION is also the captcha's code: only the reason header says which it is.
func TestUserReasonsBecomeTheirOwnErrors(t *testing.T) {
	reason := func(r string) error {
		e := connect.NewError(connect.CodeFailedPrecondition, errors.New("x"))
		if r != "" {
			e.Meta().Set("Error-Reason", r)
		}
		return e
	}
	ctx := session.With(context.Background(), session.Identity{UserID: "u", Token: "t"})
	for r, want := range map[string]error{"POLICY_OUTDATED": model.ErrPolicyOutdated, "CONSENT_REQUIRED": model.ErrConsentRequired} {
		s := &spy{err: reason(r)}
		if _, err := newClient(t, s).SetConsent(ctx, model.ConsentPurposeMarketing, true, "v"); !errors.Is(err, want) {
			t.Errorf("%s → %v, want %v", r, err, want)
		}
	}
	// With no reason it is not a consent error (it is the captcha's code, which the profile calls never send).
	if _, err := newClient(t, &spy{err: reason("")}).SetConsent(ctx, model.ConsentPurposeMarketing, true, "v"); errors.Is(err, model.ErrPolicyOutdated) || errors.Is(err, model.ErrConsentRequired) {
		t.Errorf("a precondition with no reason became %v", err)
	}
}

func TestSetConsentCarriesItsFieldsAndTheTokenAndMapsTheAnswer(t *testing.T) {
	s := &spy{}
	c := newClient(t, s)
	got, err := c.SetConsent(session.With(context.Background(), session.Identity{UserID: "u", Token: "the-token"}), model.ConsentPurposeChildData, false, "2026-09-01")
	if err != nil || got.ChildrenDeleted != 3 || got.Consent.Purpose != model.ConsentPurposeChildData || got.Consent.Granted || got.Consent.PolicyVersion != nil || got.Consent.UpdatedAt != nil {
		t.Fatalf("%+v %v", got, err)
	}
	if s.headers["SetConsent"] != "the-token" || s.gotConsent.GetPurpose() != "CHILD_DATA" || s.gotConsent.GetGranted() || s.gotConsent.GetPolicyVersion() != "2026-09-01" {
		t.Errorf("user got token %q and %v", s.headers["SetConsent"], s.gotConsent)
	}
}
