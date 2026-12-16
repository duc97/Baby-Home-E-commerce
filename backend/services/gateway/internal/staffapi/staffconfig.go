package staffapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	configv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/rest"
)

// Config routes, on the staff-api listener: a scope's versions, its head and what its devices have applied. Like the other
// routes the payload travels as the JSON object itself; a request passes RequireStaff and
// user's AuthorizeStaff, and config checks the token's role again. A rollback is a PUT of an older version's content.
const (
	configRoute   = "/admin/api/v1/config/scopes/{scope}/"
	maxConfigBody = 300 << 10 // config caps a payload at 256 KiB; the rest is the other fields
)

// StaffConfig is the config admin service as these routes need it (configsvc.Client).
type StaffConfig interface {
	PutConfig(ctx context.Context, r *configv1.PutConfigRequest) (*configv1.PutConfigResponse, error)
	GetAdminConfig(ctx context.Context, r *configv1.GetAdminConfigRequest) (*configv1.GetAdminConfigResponse, error)
	ListVersions(ctx context.Context, r *configv1.ListVersionsRequest) (*configv1.ListVersionsResponse, error)
	GetScopeStatus(ctx context.Context, r *configv1.GetScopeStatusRequest) (*configv1.GetScopeStatusResponse, error)
	RegisterDevice(ctx context.Context, r *configv1.RegisterDeviceRequest) (*configv1.RegisterDeviceResponse, error)
	RevokeDevice(ctx context.Context, r *configv1.RevokeDeviceRequest) (*configv1.RevokeDeviceResponse, error)
}

// WithConfig adds the config routes to the handler.
func (h *StaffAdminHandler) WithConfig(c StaffConfig) *StaffAdminHandler {
	h.config = c
	return h
}

// putBody is the operator's PUT: the payload is the JSON object itself, not the proto's base64 bytes.
type putBody struct {
	ExpectedVersion int64           `json:"expectedVersion"`
	SchemaVersion   int32           `json:"schemaVersion"`
	Comment         string          `json:"comment"`
	Payload         json.RawMessage `json:"payload"`
}

func (h *StaffAdminHandler) putConfig(w http.ResponseWriter, r *http.Request) {
	var b putBody
	if !rest.Decode(w, r, maxConfigBody, &b) {
		return
	}
	answer[*configv1.PutConfigResponse](h, w, r)(h.config.PutConfig(r.Context(), &configv1.PutConfigRequest{
		ScopeId: r.PathValue("scope"), ExpectedVersion: b.ExpectedVersion, SchemaVersion: b.SchemaVersion, Payload: b.Payload, Comment: b.Comment}))
}

// registerDevice answers with the device's token, the only time it is ever shown (the listener answers no-store).
func (h *StaffAdminHandler) registerDevice(w http.ResponseWriter, r *http.Request) {
	var b struct {
		DeviceID string `json:"deviceId"`
	}
	if !rest.Decode(w, r, 1<<10, &b) {
		return
	}
	answer[*configv1.RegisterDeviceResponse](h, w, r)(h.config.RegisterDevice(r.Context(), &configv1.RegisterDeviceRequest{ScopeId: r.PathValue("scope"), DeviceId: b.DeviceID}))
}

func (h *StaffAdminHandler) revokeDevice(w http.ResponseWriter, r *http.Request) {
	answer[*configv1.RevokeDeviceResponse](h, w, r)(h.config.RevokeDevice(r.Context(), &configv1.RevokeDeviceRequest{DeviceId: r.PathValue("device")}))
}

func (h *StaffAdminHandler) getConfig(w http.ResponseWriter, r *http.Request) {
	v, _ := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64) // absent or bad: 0, the head
	resp, err := h.config.GetAdminConfig(r.Context(), &configv1.GetAdminConfigRequest{ScopeId: r.PathValue("scope"), Version: v})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	c := resp.GetConfig()
	rest.OK(w, map[string]any{"scopeId": c.GetScopeId(), "version": c.GetVersion(), "schemaVersion": c.GetSchemaVersion(),
		"payload": json.RawMessage(c.GetPayload()), "comment": c.GetComment(), "createdAt": c.GetCreatedAt().AsTime()})
}

func (h *StaffAdminHandler) registerConfig(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	read, write := h.routes(require)
	mux.Handle("GET "+configRoute+"config", read(h.getConfig))
	mux.Handle("PUT "+configRoute+"config", write(h.putConfig))
	mux.Handle("POST "+configRoute+"devices", write(h.registerDevice))
	mux.Handle("POST /admin/api/v1/config/devices/{device}/revoke", write(h.revokeDevice))
	mux.Handle("GET "+configRoute+"versions", read(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		n, _ := strconv.ParseInt(q.Get("pageSize"), 10, 32)
		answer[*configv1.ListVersionsResponse](h, w, r)(h.config.ListVersions(r.Context(), &configv1.ListVersionsRequest{ScopeId: r.PathValue("scope"), PageSize: int32(n), PageToken: q.Get("pageToken")})) // #nosec G115 -- parsed with bitSize 32
	}))
	mux.Handle("GET "+configRoute+"status", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*configv1.GetScopeStatusResponse](h, w, r)(h.config.GetScopeStatus(r.Context(), &configv1.GetScopeStatusRequest{ScopeId: r.PathValue("scope")}))
	}))
}
