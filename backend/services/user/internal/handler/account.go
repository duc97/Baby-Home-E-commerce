package handler

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// AccountUseCases is the account side of the service layer (service.Account). Like the profile
// ones, the caller comes from the verified token; sid is the token's session.
type AccountUseCases interface {
	RequestDeletionOtp(ctx context.Context, userID, sid string) (requestID string, err error)
	Delete(ctx context.Context, userID, sid, requestID, code string) error
	Export(ctx context.Context, userID, sid string) (model.Export, error)
}

// RequestAccountDeletionOtp implements UserService.RequestAccountDeletionOtp.
func (s *UserServer) RequestAccountDeletionOtp(ctx context.Context, _ *connect.Request[userv1.RequestAccountDeletionOtpRequest]) (*connect.Response[userv1.RequestAccountDeletionOtpResponse], error) {
	uid, sid, err := callerSession(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	id, err := s.account.RequestDeletionOtp(ctx, uid, sid)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.RequestAccountDeletionOtpResponse{RequestId: id}), nil
}

// DeleteAccount implements UserService.DeleteAccount.
func (s *UserServer) DeleteAccount(ctx context.Context, req *connect.Request[userv1.DeleteAccountRequest]) (*connect.Response[userv1.DeleteAccountResponse], error) {
	uid, sid, err := callerSession(ctx)
	if err == nil {
		err = s.account.Delete(ctx, uid, sid, req.Msg.GetRequestId(), req.Msg.GetOtp())
	}
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.DeleteAccountResponse{}), nil
}

// ExportMyData implements UserService.ExportMyData.
func (s *UserServer) ExportMyData(ctx context.Context, _ *connect.Request[userv1.ExportMyDataRequest]) (*connect.Response[userv1.ExportMyDataResponse], error) {
	uid, sid, err := callerSession(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	e, err := s.account.Export(ctx, uid, sid)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	out := &userv1.ExportMyDataResponse{SchemaVersion: model.ExportSchemaVersion, ExportedAt: timestamppb.New(e.ExportedAt),
		Phone: e.Phone, CreatedAt: timestamppb.New(e.CreatedAt), NotificationPreferences: prefMsgs(e.Prefs)}
	for _, c := range e.Children {
		out.Children = append(out.Children, childMsg(c))
	}
	for _, a := range e.Addresses {
		out.Addresses = append(out.Addresses, addressMsg(a))
	}
	for _, c := range e.Consents {
		out.Consents = append(out.Consents, &userv1.ConsentRecord{Purpose: c.Purpose, Granted: c.Granted, PolicyVersion: c.PolicyVersion, Source: c.Source, CreatedAt: timestamppb.New(c.CreatedAt)})
	}
	for _, g := range e.Roles {
		out.Roles = append(out.Roles, &userv1.RoleGrant{Role: g.Role, GrantedAt: timestamppb.New(g.GrantedAt)})
	}
	return connect.NewResponse(out), nil
}
