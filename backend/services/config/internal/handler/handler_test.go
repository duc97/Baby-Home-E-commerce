package handler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	configv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1/configv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/model"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// spyAdmin records what each write was made as; the use cases a test does not reach are the embedded nil interface's.
type spyAdmin struct {
	handler.AdminUseCases
	actors []uuid.UUID
	put    model.Put
	err    error

	registered, revoked string
}

func (s *spyAdmin) Put(_ context.Context, actor uuid.UUID, p model.Put) (int64, error) {
	s.actors, s.put = append(s.actors, actor), p
	return 7, s.err
}

func (s *spyAdmin) Get(context.Context, string, int64) (model.Config, error) {
	return model.Config{ScopeID: "site-a", Version: 3, SchemaVersion: 1, Payload: []byte(`{"fps":10}`), CreatedAt: time.Unix(1, 0)}, s.err
}

func (s *spyAdmin) ListVersions(context.Context, string, int32, string) ([]model.VersionInfo, string, error) {
	return []model.VersionInfo{{Version: 3, CreatedBy: "u", CreatedAt: time.Unix(1, 0)}}, "3", s.err
}

func (s *spyAdmin) RegisterDevice(_ context.Context, actor uuid.UUID, scopeID, deviceID string) (string, error) {
	s.actors, s.registered = append(s.actors, actor), scopeID+"/"+deviceID
	return "the-token", s.err
}

func (s *spyAdmin) RevokeDevice(_ context.Context, actor uuid.UUID, deviceID string) error {
	s.actors, s.revoked = append(s.actors, actor), deviceID
	return s.err
}

func (s *spyAdmin) ScopeStatus(context.Context, string) (model.ScopeStatus, error) {
	return model.ScopeStatus{Head: model.Head{Version: 3, SchemaVersion: 1}, Devices: []model.Applied{{DeviceID: "cam-1", Version: 2, SchemaMax: 1, Status: model.StatusPendingRestart, Error: "e", ReportedAt: time.Unix(1, 0)}}}, s.err
}

type spyDevice struct {
	handler.DeviceUseCases
	applied model.Applied
	err     error
}

// Authenticate knows one credential: device cam-1 with the token "good", bound to site-a.
func (s *spyDevice) Authenticate(_ context.Context, id, token string) (string, error) {
	if id != "cam-1" || token != "good" {
		return "", model.ErrUnauthenticated
	}
	return "site-a", nil
}

func (s *spyDevice) Head(context.Context, string) (model.Head, error) {
	return model.Head{Version: 4, SchemaVersion: 1}, s.err
}

func (s *spyDevice) Get(_ context.Context, _ string, v int64) (model.Config, error) {
	return model.Config{ScopeID: "site-a", Version: v, Payload: []byte(`{}`), CreatedAt: time.Unix(1, 0)}, s.err
}

func (s *spyDevice) ReportApplied(_ context.Context, a model.Applied) error {
	s.applied = a
	return s.err
}

func staffKeys(t *testing.T) (*authn.Issuer, *authn.Verifier) {
	t.Helper()
	iss, err := authn.NewAdminIssuer(strings.Repeat("7", 64))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(iss.JWKSHandler())
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	v := authn.NewVerifier(ctx, authn.VerifierConfig{URL: srv.URL, Audience: authn.AdminAudience})
	probe, _, _ := iss.IssueRoles("p", "s", nil)
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if _, r := v.VerifyStaff(ctx, probe); r == authn.Valid {
			return iss, v
		}
	}
	t.Fatal("the admin keys were never fetched")
	return nil, nil
}

func adminClient(t *testing.T, v authn.StaffVerifier, uc handler.AdminUseCases) configv1connect.ConfigAdminServiceClient {
	t.Helper()
	path, h := configv1connect.NewConfigAdminServiceHandler(handler.NewAdminServer(uc, quiet), connect.WithInterceptors(authn.RequireRole(v, "ADMIN")))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return configv1connect.NewConfigAdminServiceClient(http.DefaultClient, srv.URL)
}

type deviceUC interface {
	handler.DeviceUseCases
	handler.DeviceAuthenticator
}

func deviceClient(t *testing.T, uc deviceUC) configv1connect.ConfigDeviceServiceClient {
	t.Helper()
	path, h := configv1connect.NewConfigDeviceServiceHandler(handler.NewDeviceServer(uc, quiet), connect.WithInterceptors(handler.DeviceAuth(uc, quiet)))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return configv1connect.NewConfigDeviceServiceClient(http.DefaultClient, srv.URL)
}

// asDevice sends the request with a device's credential: its id and its bearer token.
func asDevice[T any](m *T, id, token string) *connect.Request[T] {
	r := connect.NewRequest(m)
	r.Header().Set("X-Device-Id", id)
	if token != "" {
		r.Header().Set("Authorization", "Bearer "+token)
	}
	return r
}

func withToken[T any](m *T, tok string) *connect.Request[T] {
	r := connect.NewRequest(m)
	if tok != "" {
		r.Header().Set(authn.StaffTokenHeader, tok)
	}
	return r
}

// Only an ADMIN gets in: not a SUPPORT or a CONTENT_EDITOR, not a missing or garbage token. A write acts as the token's
// account and reaches the use case as the operator made it.
func TestOnlyAnAdminMayWriteOrReadTheStaffSide(t *testing.T) {
	iss, v := staffKeys(t)
	spy := &spyAdmin{}
	c := adminClient(t, v, spy)
	ctx, acct := context.Background(), uuid.New()
	admin, _, _ := iss.IssueRoles(acct.String(), "sid", []string{"SUPPORT", "ADMIN"})
	editor, _, _ := iss.IssueRoles(acct.String(), "sid", []string{"CONTENT_EDITOR"})
	for name, tc := range map[string]struct {
		tok  string
		want connect.Code
	}{"no token": {"", connect.CodeUnauthenticated}, "garbage": {"x.y.z", connect.CodeUnauthenticated}, "a content editor": {editor, connect.CodePermissionDenied}} {
		_, werr := c.PutConfig(ctx, withToken(&configv1.PutConfigRequest{}, tc.tok))
		_, rerr := c.GetScopeStatus(ctx, withToken(&configv1.GetScopeStatusRequest{}, tc.tok))
		if connect.CodeOf(werr) != tc.want || connect.CodeOf(rerr) != tc.want {
			t.Errorf("%s: write %v, read %v, want %v", name, werr, rerr, tc.want)
		}
	}
	if len(spy.actors) != 0 {
		t.Fatal("a refused call reached the use case")
	}
	res, err := c.PutConfig(ctx, withToken(&configv1.PutConfigRequest{ScopeId: "site-a", ExpectedVersion: 6, SchemaVersion: 1, Payload: []byte(`{"fps":10}`), Comment: "why"}, admin))
	if err != nil || res.Msg.GetVersion() != 7 {
		t.Fatalf("%v, %v", res, err)
	}
	if spy.actors[0] != acct || spy.put.ScopeID != "site-a" || spy.put.ExpectedVersion != 6 || spy.put.SchemaVersion != 1 || string(spy.put.Payload) != `{"fps":10}` || spy.put.Comment != "why" {
		t.Errorf("actor %v, put %+v", spy.actors, spy.put)
	}
	cfg, err := c.GetAdminConfig(ctx, withToken(&configv1.GetAdminConfigRequest{ScopeId: "site-a"}, admin))
	if err != nil || cfg.Msg.GetConfig().GetVersion() != 3 || string(cfg.Msg.GetConfig().GetPayload()) != `{"fps":10}` {
		t.Errorf("%v, %v", cfg, err)
	}
	vs, err := c.ListVersions(ctx, withToken(&configv1.ListVersionsRequest{ScopeId: "site-a"}, admin))
	if err != nil || len(vs.Msg.GetVersions()) != 1 || vs.Msg.GetNextPageToken() != "3" || vs.Msg.GetVersions()[0].GetCreatedBy() != "u" {
		t.Errorf("%v, %v", vs, err)
	}
	st, err := c.GetScopeStatus(ctx, withToken(&configv1.GetScopeStatusRequest{ScopeId: "site-a"}, admin))
	if err != nil || st.Msg.GetHeadVersion() != 3 || len(st.Msg.GetDevices()) != 1 || st.Msg.GetDevices()[0].GetStatus() != configv1.AppliedStatus_APPLIED_STATUS_PENDING_RESTART {
		t.Errorf("%v, %v", st, err)
	}
}

// A refusal's code, and for the ones with a reason the Error-Reason header the gateway switches on; anything the caller
// cannot act on is INTERNAL and says nothing of the cause.
func TestARefusalCarriesItsCodeAndReason(t *testing.T) {
	iss, v := staffKeys(t)
	spy := &spyAdmin{}
	c := adminClient(t, v, spy)
	tok, _, _ := iss.IssueRoles(uuid.NewString(), "sid", []string{"ADMIN"})
	for err, want := range map[error]struct {
		code   connect.Code
		reason string
	}{
		model.ErrVersionConflict:                     {connect.CodeFailedPrecondition, "VERSION_CONFLICT"},
		model.ErrSchemaTooNew:                        {connect.CodeFailedPrecondition, "SCHEMA_TOO_NEW"},
		model.ErrNotFound:                            {connect.CodeNotFound, ""},
		errors.Join(model.ErrInvalidArgument):        {connect.CodeInvalidArgument, ""},
		context.Canceled:                             {connect.CodeCanceled, ""},
		context.DeadlineExceeded:                     {connect.CodeUnavailable, ""},
		errors.New("pq: secret detail of the cause"): {connect.CodeInternal, ""},
	} {
		spy.err = err
		_, got := c.PutConfig(context.Background(), withToken(&configv1.PutConfigRequest{ScopeId: "site-a"}, tok))
		var ce *connect.Error
		if connect.CodeOf(got) != want.code || !errors.As(got, &ce) || ce.Meta().Get("Error-Reason") != want.reason {
			t.Errorf("%v: %v, want %v with reason %q", err, got, want.code, want.reason)
		}
		if want.code == connect.CodeInternal && strings.Contains(got.Error(), "secret detail") {
			t.Errorf("an internal error leaked its cause: %v", got)
		}
	}
}

// Without RequireRole in front there is nobody to act as: the write is refused before it reaches the use case.
func TestAWriteWithNoStaffAccountInTheContextIsRefused(t *testing.T) {
	spy := &spyAdmin{}
	_, err := handler.NewAdminServer(spy, quiet).PutConfig(context.Background(), connect.NewRequest(&configv1.PutConfigRequest{}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated || len(spy.actors) != 0 {
		t.Errorf("%v, %d writes", err, len(spy.actors))
	}
}

func TestTheDeviceSideMapsStatusesAndErrors(t *testing.T) {
	spy := &spyDevice{}
	c := deviceClient(t, spy)
	ctx := context.Background()
	if h, err := c.GetHead(ctx, asDevice(&configv1.GetHeadRequest{ScopeId: "site-a"}, "cam-1", "good")); err != nil || h.Msg.GetVersion() != 4 || h.Msg.GetSchemaVersion() != 1 {
		t.Errorf("%v, %v", h, err)
	}
	if g, err := c.GetConfig(ctx, asDevice(&configv1.GetConfigRequest{ScopeId: "site-a", Version: 2}, "cam-1", "good")); err != nil || g.Msg.GetConfig().GetVersion() != 2 {
		t.Errorf("%v, %v", g, err)
	}
	for in, want := range map[configv1.AppliedStatus]string{
		configv1.AppliedStatus_APPLIED_STATUS_APPLIED:         model.StatusApplied,
		configv1.AppliedStatus_APPLIED_STATUS_REJECTED:        model.StatusRejected,
		configv1.AppliedStatus_APPLIED_STATUS_PENDING_RESTART: model.StatusPendingRestart,
		configv1.AppliedStatus_APPLIED_STATUS_UNSPECIFIED:     "", // the service refuses it
	} {
		if _, err := c.ReportApplied(ctx, asDevice(&configv1.ReportAppliedRequest{ScopeId: "site-a", Version: 2, SchemaMax: 1, Status: in, Error: "e"}, "cam-1", "good")); err != nil {
			t.Fatal(err)
		}
		if spy.applied.Status != want || spy.applied.DeviceID != "cam-1" || spy.applied.Version != 2 || spy.applied.SchemaMax != 1 || spy.applied.Error != "e" {
			t.Errorf("%v: %+v", in, spy.applied)
		}
	}
	spy.err = model.ErrNotFound
	if _, err := c.GetHead(ctx, asDevice(&configv1.GetHeadRequest{ScopeId: "site-a"}, "cam-1", "good")); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("a scope with no config: %v", err)
	}
}

// One answer for every way a credential can be wrong, and nothing reaches the use cases; a device asking for another
// scope is told that it is not found, whether or not that scope exists. The device id of a report is the credential's own.
func TestADeviceNeedsItsCredentialAndSeesItsOwnScopeOnly(t *testing.T) {
	spy := &spyDevice{}
	c := deviceClient(t, spy)
	ctx := context.Background()
	for name, r := range map[string]*connect.Request[configv1.GetHeadRequest]{
		"no credential":  connect.NewRequest(&configv1.GetHeadRequest{}),
		"no token":       asDevice(&configv1.GetHeadRequest{}, "cam-1", ""),
		"a wrong token":  asDevice(&configv1.GetHeadRequest{}, "cam-1", "bad"),
		"another device": asDevice(&configv1.GetHeadRequest{}, "cam-2", "good"),
		"a basic header": withAuth(&configv1.GetHeadRequest{}, "Basic good"),
		"a bare token":   withAuth(&configv1.GetHeadRequest{}, "good"),
	} {
		_, err := c.GetHead(ctx, r)
		var ce *connect.Error
		if connect.CodeOf(err) != connect.CodeUnauthenticated || !errors.As(err, &ce) || ce.Message() != "unauthenticated" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := c.GetHead(ctx, asDevice(&configv1.GetHeadRequest{}, "cam-1", "good")); err != nil {
		t.Errorf("an empty scope is the device's own: %v", err)
	}
	for _, other := range []string{"site-b", "nobody"} {
		if _, err := c.GetConfig(ctx, asDevice(&configv1.GetConfigRequest{ScopeId: other}, "cam-1", "good")); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("scope %s: %v", other, err)
		}
		if _, err := c.ReportApplied(ctx, asDevice(&configv1.ReportAppliedRequest{ScopeId: other}, "cam-1", "good")); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("a report for scope %s: %v", other, err)
		}
	}
	if _, err := c.ReportApplied(ctx, asDevice(&configv1.ReportAppliedRequest{Version: 1}, "cam-1", "good")); err != nil || spy.applied.DeviceID != "cam-1" || spy.applied.ScopeID != "site-a" {
		t.Errorf("%v, %+v", err, spy.applied)
	}
	// Without the interceptor in front there is no device at all: the server fails closed.
	if _, err := handler.NewDeviceServer(spy, quiet).GetHead(ctx, connect.NewRequest(&configv1.GetHeadRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("no DeviceAuth in front: %v", err)
	}
}

func withAuth[T any](m *T, header string) *connect.Request[T] {
	r := connect.NewRequest(m)
	r.Header().Set("X-Device-Id", "cam-1")
	r.Header().Set("Authorization", header)
	return r
}

// A device credential is made and ended by an ADMIN only, as the token's account.
func TestOnlyAnAdminMayRegisterOrRevokeADevice(t *testing.T) {
	iss, v := staffKeys(t)
	spy := &spyAdmin{}
	c := adminClient(t, v, spy)
	ctx, acct := context.Background(), uuid.New()
	editor, _, _ := iss.IssueRoles(acct.String(), "sid", []string{"CONTENT_EDITOR"})
	if _, err := c.RegisterDevice(ctx, withToken(&configv1.RegisterDeviceRequest{ScopeId: "site-a", DeviceId: "cam-1"}, editor)); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("register by a content editor: %v", err)
	}
	if _, err := c.RevokeDevice(ctx, withToken(&configv1.RevokeDeviceRequest{DeviceId: "cam-1"}, "")); connect.CodeOf(err) != connect.CodeUnauthenticated || len(spy.actors) != 0 {
		t.Errorf("revoke without a token: %v", err)
	}
	admin, _, _ := iss.IssueRoles(acct.String(), "sid", []string{"ADMIN"})
	res, err := c.RegisterDevice(ctx, withToken(&configv1.RegisterDeviceRequest{ScopeId: "site-a", DeviceId: "cam-1"}, admin))
	if err != nil || res.Msg.GetToken() != "the-token" || spy.registered != "site-a/cam-1" {
		t.Fatalf("%v, %v, %q", res, err, spy.registered)
	}
	if _, err := c.RevokeDevice(ctx, withToken(&configv1.RevokeDeviceRequest{DeviceId: "cam-1"}, admin)); err != nil || spy.revoked != "cam-1" || spy.actors[0] != acct || spy.actors[1] != acct {
		t.Errorf("%v, %q, %v", err, spy.revoked, spy.actors)
	}
	spy.err = model.ErrDeviceExists
	_, err = c.RegisterDevice(ctx, withToken(&configv1.RegisterDeviceRequest{ScopeId: "site-a", DeviceId: "cam-1"}, admin))
	var ce *connect.Error
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !errors.As(err, &ce) || ce.Meta().Get("Error-Reason") != "DEVICE_EXISTS" {
		t.Errorf("a taken id: %v", err)
	}
}

// Default deny: every operators' RPC has its caller listed, and only the gateway. The devices' RPCs are not listed: a
// device is no service and carries its own credential.
func TestEveryProcedureIsAllowedToTheGatewayOnly(t *testing.T) {
	for _, p := range []string{
		configv1connect.ConfigAdminServicePutConfigProcedure, configv1connect.ConfigAdminServiceGetAdminConfigProcedure,
		configv1connect.ConfigAdminServiceListVersionsProcedure, configv1connect.ConfigAdminServiceGetScopeStatusProcedure,
		configv1connect.ConfigAdminServiceRegisterDeviceProcedure, configv1connect.ConfigAdminServiceRevokeDeviceProcedure,
	} {
		if got := handler.Allow[p]; len(got) != 1 || got[0] != "gateway" {
			t.Errorf("%s: %v", p, got)
		}
	}
	if len(handler.Allow) != 6 {
		t.Errorf("%d procedures allowed, want 6", len(handler.Allow))
	}
}
