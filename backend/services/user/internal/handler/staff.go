package handler

import (
	"context"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// StaffUseCases is staff management (service.Staff). The acting admin is the first two arguments
// after ctx: the verified staff token's account and session, never a message field.
type StaffUseCases interface {
	List(ctx context.Context, userID, sid string) ([]model.StaffMember, error)
	Grant(ctx context.Context, userID, sid, phone, role string) (id string, pending bool, err error)
	Revoke(ctx context.Context, userID, sid, target, role string) (pendingID string, err error)
	EnrollCode(ctx context.Context, userID, sid, target string) (pendingID string, err error)
	Approvals(ctx context.Context, userID, sid string) ([]model.PendingAction, error)
	Approve(ctx context.Context, userID, sid, id string) (code string, expires time.Time, err error)
	Reject(ctx context.Context, userID, sid, id string) error
	Passkeys(ctx context.Context, userID, sid string) ([]model.PasskeyInfo, error)
	RevokePasskey(ctx context.Context, userID, sid, id string) error
	LogoutAll(ctx context.Context, userID, sid string) error
	Reveal(ctx context.Context, userID, sid, target string) (model.StaffMember, error)
	Authorize(ctx context.Context, userID, sid string, roles []string) error
	ResolveCustomers(ctx context.Context, userID, sid string, phones []string) (ids, unmatched []string, err error)
}

// WithStaff sets staff management; main always calls it.
func (s *UserServer) WithStaff(a StaffUseCases) *UserServer { s.staff = a; return s }

type staffKey struct{}

type staffWho struct {
	userID, sid string
	roles       []string // as the token says; Authorize checks them against Postgres
}

// StaffVerifier checks the staff token the gateway forwards (authn.Issuer made with NewAdminIssuer).
type StaffVerifier interface {
	VerifyStaff(raw string) (authn.Claims, authn.Result)
}

// ForwardedStaff puts the admin named by a valid X-Staff-Token (checked with the admin issuer: audience
// admin) in the context, under a key of its own. The staff RPCs read only that, never the shopper's
// caller(): an admin's shopper token, in either header, is no staff identity. It must run after the
// service token check. The token is never logged.
func ForwardedStaff(v StaffVerifier) connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if raw := req.Header().Get(authn.StaffTokenHeader); raw != "" {
				if c, r := v.VerifyStaff(raw); r == authn.Valid {
					ctx = context.WithValue(ctx, staffKey{}, staffWho{c.UserID, c.SID, c.Roles})
				}
			}
			return next(ctx, req)
		}
	})
}

func staffCaller(ctx context.Context) (staffWho, error) {
	if w, _ := ctx.Value(staffKey{}).(staffWho); w.userID != "" && w.sid != "" {
		return w, nil
	}
	return staffWho{}, model.ErrUnauthenticated
}

// ListStaff implements UserService.ListStaff.
func (s *UserServer) ListStaff(ctx context.Context, _ *connect.Request[userv1.ListStaffRequest]) (*connect.Response[userv1.ListStaffResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	ms, err := s.staff.List(ctx, w.userID, w.sid)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	out := make([]*userv1.StaffMember, len(ms))
	for i, m := range ms {
		roles := make([]*userv1.StaffRole, len(m.Roles))
		for j, r := range m.Roles {
			roles[j] = &userv1.StaffRole{Role: r.Role, GrantedAt: timestamppb.New(r.GrantedAt)}
		}
		out[i] = &userv1.StaffMember{UserId: m.UserID, MaskedPhone: m.MaskedPhone, Phone: m.Phone, FullName: m.FullName, Roles: roles, Passkeys: int32(m.Passkeys)} // #nosec G115 -- a handful of passkeys
	}
	return connect.NewResponse(&userv1.ListStaffResponse{Staff: out}), nil
}

// RevealStaffContact implements UserService.RevealStaffContact.
func (s *UserServer) RevealStaffContact(ctx context.Context, req *connect.Request[userv1.RevealStaffContactRequest]) (*connect.Response[userv1.RevealStaffContactResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	m, err := s.staff.Reveal(ctx, w.userID, w.sid, req.Msg.GetUserId())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.RevealStaffContactResponse{Phone: m.Phone, FullName: m.FullName}), nil
}

// GrantRole implements UserService.GrantRole.
func (s *UserServer) GrantRole(ctx context.Context, req *connect.Request[userv1.GrantRoleRequest]) (*connect.Response[userv1.GrantRoleResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	id, pending, err := s.staff.Grant(ctx, w.userID, w.sid, req.Msg.GetPhone(), req.Msg.GetRole())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	telemetry.Count(ctx, "staff_change_total", "action", "grant")
	if pending {
		return connect.NewResponse(&userv1.GrantRoleResponse{PendingId: id}), nil
	}
	return connect.NewResponse(&userv1.GrantRoleResponse{UserId: id}), nil
}

// RevokeRole implements UserService.RevokeRole.
func (s *UserServer) RevokeRole(ctx context.Context, req *connect.Request[userv1.RevokeRoleRequest]) (*connect.Response[userv1.RevokeRoleResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	id, err := s.staff.Revoke(ctx, w.userID, w.sid, req.Msg.GetUserId(), req.Msg.GetRole())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	telemetry.Count(ctx, "staff_change_total", "action", "revoke")
	return connect.NewResponse(&userv1.RevokeRoleResponse{PendingId: id}), nil
}

// IssueEnrollCode implements UserService.IssueEnrollCode.
func (s *UserServer) IssueEnrollCode(ctx context.Context, req *connect.Request[userv1.IssueEnrollCodeRequest]) (*connect.Response[userv1.IssueEnrollCodeResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	id, err := s.staff.EnrollCode(ctx, w.userID, w.sid, req.Msg.GetUserId())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	telemetry.Count(ctx, "staff_change_total", "action", "enroll_code")
	return connect.NewResponse(&userv1.IssueEnrollCodeResponse{PendingId: id}), nil
}

// ListApprovals implements UserService.ListApprovals.
func (s *UserServer) ListApprovals(ctx context.Context, _ *connect.Request[userv1.ListApprovalsRequest]) (*connect.Response[userv1.ListApprovalsResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	ps, err := s.staff.Approvals(ctx, w.userID, w.sid)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	out := make([]*userv1.Approval, len(ps))
	for i, p := range ps {
		out[i] = &userv1.Approval{Id: p.ID, Action: p.Action, TargetUserId: p.TargetUser, Role: p.Role, RequestedBy: p.RequestedBy,
			RequestedAt: timestamppb.New(p.RequestedAt), ExpiresAt: timestamppb.New(p.ExpiresAt)}
	}
	return connect.NewResponse(&userv1.ListApprovalsResponse{Approvals: out}), nil
}

// ApproveAction implements UserService.ApproveAction.
func (s *UserServer) ApproveAction(ctx context.Context, req *connect.Request[userv1.ApproveActionRequest]) (*connect.Response[userv1.ApproveActionResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	code, exp, err := s.staff.Approve(ctx, w.userID, w.sid, req.Msg.GetId())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	telemetry.Count(ctx, "staff_change_total", "action", "approve")
	res := &userv1.ApproveActionResponse{EnrollCode: code}
	if code != "" {
		res.ExpiresAt = timestamppb.New(exp)
	}
	return connect.NewResponse(res), nil
}

// RejectAction implements UserService.RejectAction.
func (s *UserServer) RejectAction(ctx context.Context, req *connect.Request[userv1.RejectActionRequest]) (*connect.Response[userv1.RejectActionResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	if err := s.staff.Reject(ctx, w.userID, w.sid, req.Msg.GetId()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.RejectActionResponse{}), nil
}

// ListMyPasskeys implements UserService.ListMyPasskeys.
func (s *UserServer) ListMyPasskeys(ctx context.Context, _ *connect.Request[userv1.ListMyPasskeysRequest]) (*connect.Response[userv1.ListMyPasskeysResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	ps, err := s.staff.Passkeys(ctx, w.userID, w.sid)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	out := make([]*userv1.Passkey, len(ps))
	for i, p := range ps {
		out[i] = &userv1.Passkey{Id: p.ID, Label: p.Label, CreatedAt: timestamppb.New(p.CreatedAt), BackupEligible: p.BackupEligible, BackupState: p.BackupState}
		if p.LastUsedAt != nil {
			out[i].LastUsedAt = timestamppb.New(*p.LastUsedAt)
		}
	}
	return connect.NewResponse(&userv1.ListMyPasskeysResponse{Passkeys: out}), nil
}

// RevokeMyPasskey implements UserService.RevokeMyPasskey.
func (s *UserServer) RevokeMyPasskey(ctx context.Context, req *connect.Request[userv1.RevokeMyPasskeyRequest]) (*connect.Response[userv1.RevokeMyPasskeyResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	if err := s.staff.RevokePasskey(ctx, w.userID, w.sid, req.Msg.GetId()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	telemetry.Count(ctx, "staff_change_total", "action", "passkey_revoke")
	return connect.NewResponse(&userv1.RevokeMyPasskeyResponse{}), nil
}

// LogoutAllSessions implements UserService.LogoutAllSessions.
func (s *UserServer) LogoutAllSessions(ctx context.Context, _ *connect.Request[userv1.LogoutAllSessionsRequest]) (*connect.Response[userv1.LogoutAllSessionsResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	if err := s.staff.LogoutAll(ctx, w.userID, w.sid); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.LogoutAllSessionsResponse{}), nil
}

// AuthorizeStaff implements UserService.AuthorizeStaff.
func (s *UserServer) AuthorizeStaff(ctx context.Context, _ *connect.Request[userv1.AuthorizeStaffRequest]) (*connect.Response[userv1.AuthorizeStaffResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	if err := s.staff.Authorize(ctx, w.userID, w.sid, w.roles); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.AuthorizeStaffResponse{}), nil
}

// ResolveCustomers implements UserService.ResolveCustomers.
func (s *UserServer) ResolveCustomers(ctx context.Context, req *connect.Request[userv1.ResolveCustomersRequest]) (*connect.Response[userv1.ResolveCustomersResponse], error) {
	w, err := staffCaller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	ids, unmatched, err := s.staff.ResolveCustomers(ctx, w.userID, w.sid, req.Msg.GetPhones())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.ResolveCustomersResponse{UserIds: ids, Unmatched: unmatched}), nil
}
