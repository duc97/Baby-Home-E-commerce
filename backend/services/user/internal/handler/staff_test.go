package handler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// spyStaff records the acting admin of each call and answers err.
type spyStaff struct {
	who   []string // "userID/sid"
	roles []string // what Authorize was given
	err   error
}

func (s *spyStaff) see(u, sid string) { s.who = append(s.who, u+"/"+sid) }

func (s *spyStaff) List(_ context.Context, u, sid string) ([]model.StaffMember, error) {
	s.see(u, sid)
	return []model.StaffMember{{UserID: "t", MaskedPhone: "+84 9** *** 567", Passkeys: 2, Roles: []model.RoleGrant{{Role: "ADMIN"}}}}, s.err
}

func (s *spyStaff) Grant(_ context.Context, u, sid, _, _ string) (string, bool, error) {
	s.see(u, sid)
	return "t", false, s.err
}

func (s *spyStaff) Reveal(_ context.Context, u, sid, _ string) (model.StaffMember, error) {
	s.see(u, sid)
	return model.StaffMember{}, s.err
}

func (s *spyStaff) Authorize(_ context.Context, u, sid string, roles []string) error {
	s.see(u, sid)
	s.roles = roles
	return s.err
}

func (s *spyStaff) ResolveCustomers(_ context.Context, u, sid string, _ []string) (ids, unmatched []string, err error) {
	s.see(u, sid)
	return []string{"c1"}, []string{"0912"}, s.err
}

func (s *spyStaff) Revoke(_ context.Context, u, sid, _, _ string) (string, error) {
	s.see(u, sid)
	return "", s.err
}

func (s *spyStaff) EnrollCode(_ context.Context, u, sid, _ string) (string, error) {
	s.see(u, sid)
	return "p1", s.err
}

func (s *spyStaff) Approvals(_ context.Context, u, sid string) ([]model.PendingAction, error) {
	s.see(u, sid)
	return []model.PendingAction{{ID: "p1", Action: "role.grant", Role: "ADMIN"}}, s.err
}

func (s *spyStaff) Approve(_ context.Context, u, sid, _ string) (string, time.Time, error) {
	s.see(u, sid)
	return "CODE", time.Now(), s.err
}

func (s *spyStaff) Passkeys(_ context.Context, u, sid string) ([]model.PasskeyInfo, error) {
	s.see(u, sid)
	return []model.PasskeyInfo{{ID: "k1"}}, s.err
}

func (s *spyStaff) RevokePasskey(_ context.Context, u, sid, _ string) error {
	s.see(u, sid)
	return s.err
}

func (s *spyStaff) LogoutAll(_ context.Context, u, sid string) error { s.see(u, sid); return s.err }

func (s *spyStaff) Reject(_ context.Context, u, sid, _ string) error { s.see(u, sid); return s.err }

// staffEnv serves the RPCs behind both forwarding interceptors, as main wires them.
func staffEnv(t *testing.T, spy *spyStaff) (c userv1connect.UserServiceClient, shopper, staff *authn.Issuer) {
	t.Helper()
	shopper = issuer(t, 1)
	staff, err := authn.NewAdminIssuer(strings.Repeat("7", 64))
	if err != nil {
		t.Fatal(err)
	}
	s := handler.NewUserServer(fake{}, fakeSessions{}, fakeTokens{}, &spyProfile{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).WithStaff(spy)
	mux := http.NewServeMux()
	mux.Handle(userv1connect.NewUserServiceHandler(s, connect.WithInterceptors(handler.ForwardedUser(shopper), handler.ForwardedStaff(staff))))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return userv1connect.NewUserServiceClient(http.DefaultClient, srv.URL), shopper, staff
}

func staffCalls(c userv1connect.UserServiceClient, hs map[string]string) map[string]error {
	ctx := context.Background()
	with := func(h http.Header) http.Header {
		for k, v := range hs {
			h.Set(k, v)
		}
		return h
	}
	out := map[string]error{}
	l := connect.NewRequest(&userv1.ListStaffRequest{})
	with(l.Header())
	_, out["ListStaff"] = c.ListStaff(ctx, l)
	g := connect.NewRequest(&userv1.GrantRoleRequest{})
	with(g.Header())
	_, out["GrantRole"] = c.GrantRole(ctx, g)
	r := connect.NewRequest(&userv1.RevokeRoleRequest{})
	with(r.Header())
	_, out["RevokeRole"] = c.RevokeRole(ctx, r)
	e := connect.NewRequest(&userv1.IssueEnrollCodeRequest{})
	with(e.Header())
	_, out["IssueEnrollCode"] = c.IssueEnrollCode(ctx, e)
	la := connect.NewRequest(&userv1.ListApprovalsRequest{})
	with(la.Header())
	_, out["ListApprovals"] = c.ListApprovals(ctx, la)
	ap := connect.NewRequest(&userv1.ApproveActionRequest{})
	with(ap.Header())
	_, out["ApproveAction"] = c.ApproveAction(ctx, ap)
	rj := connect.NewRequest(&userv1.RejectActionRequest{})
	with(rj.Header())
	_, out["RejectAction"] = c.RejectAction(ctx, rj)
	lp := connect.NewRequest(&userv1.ListMyPasskeysRequest{})
	with(lp.Header())
	_, out["ListMyPasskeys"] = c.ListMyPasskeys(ctx, lp)
	rp := connect.NewRequest(&userv1.RevokeMyPasskeyRequest{})
	with(rp.Header())
	_, out["RevokeMyPasskey"] = c.RevokeMyPasskey(ctx, rp)
	lo := connect.NewRequest(&userv1.LogoutAllSessionsRequest{})
	with(lo.Header())
	_, out["LogoutAllSessions"] = c.LogoutAllSessions(ctx, lo)
	a := connect.NewRequest(&userv1.AuthorizeStaffRequest{})
	with(a.Header())
	_, out["AuthorizeStaff"] = c.AuthorizeStaff(ctx, a)
	rc := connect.NewRequest(&userv1.ResolveCustomersRequest{Phones: []string{"0912345678"}})
	with(rc.Header())
	_, out["ResolveCustomers"] = c.ResolveCustomers(ctx, rc)
	return out
}

func TestStaffRPCsActAsTheStaffTokenAccountOnly(t *testing.T) {
	spy := &spyStaff{}
	c, shopper, staff := staffEnv(t, spy)
	good, _, _ := staff.IssueRoles("admin-1", "sid-1", []string{"ADMIN"})
	old, _ := staff.IssueAt("admin-1", "sid-1", time.Now().Add(-time.Hour))
	mine, _ := shopper.Issue("admin-1", "sid-1") // the same account's shopper token
	for name, hs := range map[string]map[string]string{
		"nothing":                       nil,
		"garbage":                       {authn.StaffTokenHeader: "x.y.z"},
		"expired":                       {authn.StaffTokenHeader: old},
		"the shopper token as staff":    {authn.StaffTokenHeader: mine},
		"the shopper token as the user": {authn.UserTokenHeader: mine},
		"a staff token as the user":     {authn.UserTokenHeader: good},
		"both shopper tokens":           {authn.UserTokenHeader: mine, authn.StaffTokenHeader: mine},
	} {
		for rpc, err := range staffCalls(c, hs) {
			if connect.CodeOf(err) != connect.CodeUnauthenticated {
				t.Errorf("%s, %s: %v, want Unauthenticated", name, rpc, err)
			}
		}
	}
	if len(spy.who) != 0 {
		t.Fatalf("a use case ran for %v without a staff token", spy.who)
	}
	for rpc, err := range staffCalls(c, map[string]string{authn.StaffTokenHeader: good}) {
		if err != nil {
			t.Errorf("%s: %v", rpc, err)
		}
	}
	for _, w := range spy.who {
		if w != "admin-1/sid-1" {
			t.Errorf("a use case ran for %q", w)
		}
	}
	if len(spy.who) != 12 {
		t.Errorf("%d use cases ran, want 12", len(spy.who))
	}
	if !slices.Equal(spy.roles, []string{"ADMIN"}) { // the roles claim of the verified token, not a message field
		t.Errorf("Authorize got roles %v, want [ADMIN]", spy.roles)
	}
}

func TestStaffErrorsMapToTheirCodes(t *testing.T) {
	spy := &spyStaff{}
	c, _, staff := staffEnv(t, spy)
	tok, _, _ := staff.IssueRoles("admin-1", "sid-1", []string{"ADMIN"})
	for _, tc := range []struct {
		err    error
		code   connect.Code
		reason string
	}{
		{model.ErrUnauthenticated, connect.CodeUnauthenticated, ""},
		{model.ErrForbidden, connect.CodePermissionDenied, ""},
		{model.ErrInvalidArgument, connect.CodeInvalidArgument, ""},
		{model.ErrNotFound, connect.CodeNotFound, ""},
		{model.ErrRoleExists, connect.CodeAlreadyExists, ""},
		{model.ErrLastAdmin, connect.CodeFailedPrecondition, "LAST_ADMIN"},
		{model.ErrLastPasskey, connect.CodeFailedPrecondition, "LAST_PASSKEY"},
		{model.ErrUnavailable, connect.CodeUnavailable, ""},
		{errors.New("boom"), connect.CodeInternal, ""},
	} {
		spy.err = tc.err
		for rpc, err := range staffCalls(c, map[string]string{authn.StaffTokenHeader: tok}) {
			var ce *connect.Error
			if !errors.As(err, &ce) || ce.Code() != tc.code || ce.Meta().Get(handler.ReasonHeader) != tc.reason || strings.Contains(ce.Error(), "boom") {
				t.Errorf("%v on %s: %v, want %v %q", tc.err, rpc, err, tc.code, tc.reason)
			}
		}
	}
}
