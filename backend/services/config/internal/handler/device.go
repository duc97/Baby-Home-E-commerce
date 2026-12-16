package handler

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	configv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1/configv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/model"
)

// DeviceUseCases is what the device handler needs from the service layer (service.Device).
type DeviceUseCases interface {
	Head(ctx context.Context, scopeID string) (model.Head, error)
	Get(ctx context.Context, scopeID string, version int64) (model.Config, error)
	ReportApplied(ctx context.Context, a model.Applied) error
}

// DeviceServer implements config.v1.ConfigDeviceService.
type DeviceServer struct {
	uc  DeviceUseCases
	log *slog.Logger
}

var _ configv1connect.ConfigDeviceServiceHandler = (*DeviceServer)(nil)

// NewDeviceServer returns the handler.
func NewDeviceServer(uc DeviceUseCases, logger *slog.Logger) *DeviceServer {
	return &DeviceServer{uc: uc, log: logger}
}

// GetHead implements ConfigDeviceService.GetHead.
func (s *DeviceServer) GetHead(ctx context.Context, req *connect.Request[configv1.GetHeadRequest]) (*connect.Response[configv1.GetHeadResponse], error) {
	d, err := authenticated(ctx, req.Msg.GetScopeId())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	h, err := s.uc.Head(ctx, d.scope)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&configv1.GetHeadResponse{Version: h.Version, SchemaVersion: h.SchemaVersion}), nil
}

// GetConfig implements ConfigDeviceService.GetConfig.
func (s *DeviceServer) GetConfig(ctx context.Context, req *connect.Request[configv1.GetConfigRequest]) (*connect.Response[configv1.GetConfigResponse], error) {
	d, err := authenticated(ctx, req.Msg.GetScopeId())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	c, err := s.uc.Get(ctx, d.scope, req.Msg.GetVersion())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&configv1.GetConfigResponse{Config: configMsg(c)}), nil
}

// ReportApplied implements ConfigDeviceService.ReportApplied.
func (s *DeviceServer) ReportApplied(ctx context.Context, req *connect.Request[configv1.ReportAppliedRequest]) (*connect.Response[configv1.ReportAppliedResponse], error) {
	m := req.Msg
	d, err := authenticated(ctx, m.GetScopeId()) // the device id of the message is not read: a report is the caller's own
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	err = s.uc.ReportApplied(ctx, model.Applied{DeviceID: d.id, ScopeID: d.scope, Version: m.GetVersion(), SchemaMax: m.GetSchemaMax(),
		Status: statusName(m.GetStatus()), Error: m.GetError()})
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&configv1.ReportAppliedResponse{}), nil
}

func configMsg(c model.Config) *configv1.Config {
	return &configv1.Config{ScopeId: c.ScopeID, Version: c.Version, SchemaVersion: c.SchemaVersion, Payload: c.Payload, Comment: c.Comment, CreatedAt: timestamppb.New(c.CreatedAt)}
}

// statusName is the status in the form the database uses; "" for an unspecified one, which the service refuses.
func statusName(s configv1.AppliedStatus) string {
	switch s {
	case configv1.AppliedStatus_APPLIED_STATUS_APPLIED:
		return model.StatusApplied
	case configv1.AppliedStatus_APPLIED_STATUS_REJECTED:
		return model.StatusRejected
	case configv1.AppliedStatus_APPLIED_STATUS_PENDING_RESTART:
		return model.StatusPendingRestart
	}
	return ""
}

func statusMsg(s string) configv1.AppliedStatus {
	switch s {
	case model.StatusApplied:
		return configv1.AppliedStatus_APPLIED_STATUS_APPLIED
	case model.StatusRejected:
		return configv1.AppliedStatus_APPLIED_STATUS_REJECTED
	case model.StatusPendingRestart:
		return configv1.AppliedStatus_APPLIED_STATUS_PENDING_RESTART
	}
	return configv1.AppliedStatus_APPLIED_STATUS_UNSPECIFIED
}
