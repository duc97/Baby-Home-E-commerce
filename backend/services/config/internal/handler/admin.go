package handler

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	configv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1/configv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/model"
)

// AdminUseCases is what the admin handler needs from the service layer (service.Admin).
type AdminUseCases interface {
	Put(ctx context.Context, actor uuid.UUID, p model.Put) (int64, error)
	Get(ctx context.Context, scopeID string, version int64) (model.Config, error)
	ListVersions(ctx context.Context, scopeID string, size int32, token string) ([]model.VersionInfo, string, error)
	ScopeStatus(ctx context.Context, scopeID string) (model.ScopeStatus, error)
	RegisterDevice(ctx context.Context, actor uuid.UUID, scopeID, deviceID string) (string, error)
	RevokeDevice(ctx context.Context, actor uuid.UUID, deviceID string) error
}

// AdminServer implements config.v1.ConfigAdminService. It is mounted behind authn.RequireRole, which puts the operator's
// account in the context; the audit log names that account, never a field of a message.
type AdminServer struct {
	uc  AdminUseCases
	log *slog.Logger
}

var _ configv1connect.ConfigAdminServiceHandler = (*AdminServer)(nil)

// NewAdminServer returns the handler.
func NewAdminServer(uc AdminUseCases, logger *slog.Logger) *AdminServer {
	return &AdminServer{uc: uc, log: logger}
}

func actor(ctx context.Context) (uuid.UUID, error) {
	if a, ok := authn.StaffFrom(ctx); ok {
		return a, nil
	}
	return uuid.Nil, model.ErrUnauthenticated // not behind RequireRole: nothing to act as
}

// PutConfig implements ConfigAdminService.PutConfig.
func (s *AdminServer) PutConfig(ctx context.Context, req *connect.Request[configv1.PutConfigRequest]) (*connect.Response[configv1.PutConfigResponse], error) {
	act, err := actor(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	m := req.Msg
	v, err := s.uc.Put(ctx, act, model.Put{ScopeID: m.GetScopeId(), ExpectedVersion: m.GetExpectedVersion(), SchemaVersion: m.GetSchemaVersion(), Payload: m.GetPayload(), Comment: m.GetComment()})
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&configv1.PutConfigResponse{Version: v}), nil
}

// GetAdminConfig implements ConfigAdminService.GetAdminConfig.
func (s *AdminServer) GetAdminConfig(ctx context.Context, req *connect.Request[configv1.GetAdminConfigRequest]) (*connect.Response[configv1.GetAdminConfigResponse], error) {
	c, err := s.uc.Get(ctx, req.Msg.GetScopeId(), req.Msg.GetVersion())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&configv1.GetAdminConfigResponse{Config: configMsg(c)}), nil
}

// ListVersions implements ConfigAdminService.ListVersions.
func (s *AdminServer) ListVersions(ctx context.Context, req *connect.Request[configv1.ListVersionsRequest]) (*connect.Response[configv1.ListVersionsResponse], error) {
	vs, next, err := s.uc.ListVersions(ctx, req.Msg.GetScopeId(), req.Msg.GetPageSize(), req.Msg.GetPageToken())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	res := &configv1.ListVersionsResponse{NextPageToken: next}
	for _, v := range vs {
		res.Versions = append(res.Versions, &configv1.VersionInfo{Version: v.Version, SchemaVersion: v.SchemaVersion, Comment: v.Comment, CreatedBy: v.CreatedBy, CreatedAt: timestamppb.New(v.CreatedAt)})
	}
	return connect.NewResponse(res), nil
}

// GetScopeStatus implements ConfigAdminService.GetScopeStatus.
func (s *AdminServer) GetScopeStatus(ctx context.Context, req *connect.Request[configv1.GetScopeStatusRequest]) (*connect.Response[configv1.GetScopeStatusResponse], error) {
	st, err := s.uc.ScopeStatus(ctx, req.Msg.GetScopeId())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	res := &configv1.GetScopeStatusResponse{HeadVersion: st.Head.Version, HeadSchemaVersion: st.Head.SchemaVersion}
	for _, d := range st.Devices {
		res.Devices = append(res.Devices, &configv1.DeviceStatus{DeviceId: d.DeviceID, Version: d.Version, SchemaMax: d.SchemaMax,
			Status: statusMsg(d.Status), Error: d.Error, ReportedAt: timestamppb.New(d.ReportedAt)})
	}
	return connect.NewResponse(res), nil
}

// RegisterDevice implements ConfigAdminService.RegisterDevice. The token is only in the answer: it is never logged.
func (s *AdminServer) RegisterDevice(ctx context.Context, req *connect.Request[configv1.RegisterDeviceRequest]) (*connect.Response[configv1.RegisterDeviceResponse], error) {
	act, err := actor(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	token, err := s.uc.RegisterDevice(ctx, act, req.Msg.GetScopeId(), req.Msg.GetDeviceId())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&configv1.RegisterDeviceResponse{Token: token}), nil
}

// RevokeDevice implements ConfigAdminService.RevokeDevice.
func (s *AdminServer) RevokeDevice(ctx context.Context, req *connect.Request[configv1.RevokeDeviceRequest]) (*connect.Response[configv1.RevokeDeviceResponse], error) {
	act, err := actor(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	if err := s.uc.RevokeDevice(ctx, act, req.Msg.GetDeviceId()); err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&configv1.RevokeDeviceResponse{}), nil
}
