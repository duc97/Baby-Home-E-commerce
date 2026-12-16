package staffapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	configv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1"
)

type fakeConfig struct {
	StaffConfig
	put *configv1.PutConfigRequest
	reg *configv1.RegisterDeviceRequest
	rev *configv1.RevokeDeviceRequest
	err error
}

func (f *fakeConfig) RegisterDevice(_ context.Context, r *configv1.RegisterDeviceRequest) (*configv1.RegisterDeviceResponse, error) {
	f.reg = r
	return &configv1.RegisterDeviceResponse{Token: "tok"}, f.err
}

func (f *fakeConfig) RevokeDevice(_ context.Context, r *configv1.RevokeDeviceRequest) (*configv1.RevokeDeviceResponse, error) {
	f.rev = r
	return &configv1.RevokeDeviceResponse{}, f.err
}

func (f *fakeConfig) PutConfig(_ context.Context, r *configv1.PutConfigRequest) (*configv1.PutConfigResponse, error) {
	f.put = r
	return &configv1.PutConfigResponse{Version: 4}, f.err
}

func (f *fakeConfig) GetAdminConfig(context.Context, *configv1.GetAdminConfigRequest) (*configv1.GetAdminConfigResponse, error) {
	return &configv1.GetAdminConfigResponse{Config: &configv1.Config{ScopeId: "site-a", Version: 4, Payload: []byte(`{"fps":15}`)}}, f.err
}

func do(fn http.HandlerFunc, method, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.SetPathValue("scope", "site-a")
	r.SetPathValue("device", "cam-1")
	w := httptest.NewRecorder()
	fn(w, r)
	return w
}

// The operator sends and reads the payload as the JSON object; the scope comes from the path.
func TestConfigPayloadTravelsAsPlainJSONAndTheScopeComesFromThePath(t *testing.T) {
	f := &fakeConfig{}
	h := &StaffAdminHandler{config: f, log: slog.New(slog.DiscardHandler)}
	if w := do(h.putConfig, http.MethodPut, `{"expectedVersion":3,"schemaVersion":1,"payload":{"fps":15},"comment":"c"}`); w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	if f.put.GetScopeId() != "site-a" || f.put.GetExpectedVersion() != 3 || string(f.put.GetPayload()) != `{"fps":15}` {
		t.Errorf("config got %v", f.put)
	}
	if w := do(h.putConfig, http.MethodPut, `{"scopeId":"other","payload":{}}`); w.Code != 400 {
		t.Errorf("an unknown field: %d, want 400", w.Code)
	}
	if w := do(h.getConfig, http.MethodGet, ""); !strings.Contains(w.Body.String(), `"payload":{"fps":15}`) {
		t.Errorf("get: %s", w.Body)
	}
}

// config's reasons are answered as their own 409s; anything else is a 503.
func TestConfigsRefusalsAreAnsweredWithTheirReason(t *testing.T) {
	for reason, want := range map[string]string{"": "UNAVAILABLE", "VERSION_CONFLICT": "VERSION_CONFLICT", "SCHEMA_TOO_NEW": "SCHEMA_TOO_NEW", "DEVICE_EXISTS": "DEVICE_EXISTS"} {
		e := connect.NewError(connect.CodeFailedPrecondition, nil)
		e.Meta().Set("Error-Reason", reason)
		h := &StaffAdminHandler{config: &fakeConfig{err: e}, log: slog.New(slog.DiscardHandler)}
		if w := do(h.putConfig, http.MethodPut, `{"payload":{}}`); !strings.Contains(w.Body.String(), want) {
			t.Errorf("%q: %d %s, want %s", reason, w.Code, w.Body, want)
		}
	}
}

// The scope comes from the path and the device id from the body; the token is in the answer; a revoke names the device in the path.
func TestADeviceIsRegisteredForTheScopeInThePathAndRevokedByItsID(t *testing.T) {
	f := &fakeConfig{}
	h := &StaffAdminHandler{config: f, log: slog.New(slog.DiscardHandler)}
	if w := do(h.registerDevice, http.MethodPost, `{"deviceId":"cam-1"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"token":"tok"`) {
		t.Fatalf("register: %d %s", w.Code, w.Body)
	}
	if f.reg.GetScopeId() != "site-a" || f.reg.GetDeviceId() != "cam-1" {
		t.Errorf("config got %v", f.reg)
	}
	if w := do(h.registerDevice, http.MethodPost, `{"deviceId":"cam-1","scopeId":"other"}`); w.Code != 400 {
		t.Errorf("a scope in the body: %d, want 400", w.Code)
	}
	if w := do(h.revokeDevice, http.MethodPost, ``); w.Code != 200 || f.rev.GetDeviceId() != "cam-1" {
		t.Errorf("revoke: %d %v", w.Code, f.rev)
	}
}
