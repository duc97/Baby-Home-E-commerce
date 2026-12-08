package user

import (
	"context"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
)

// Staff management (B4.6c): the admin's verified access token rides in X-Staff-Token, set from the
// context by WithStaffToken. These calls fail with user's raw connect error, so the staff routes can
// tell its codes apart (mapError folds them into the shopper's vocabulary).

type staffTokenKey struct{}

// WithStaffToken makes the staff calls made with ctx carry token.
func WithStaffToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, staffTokenKey{}, token)
}

// StaffToken is the staff token WithStaffToken put in ctx, for the other services' admin calls.
func StaffToken(ctx context.Context) string {
	tok, _ := ctx.Value(staffTokenKey{}).(string)
	return tok
}

var needsStaff = map[string]bool{
	userv1connect.UserServiceBeginStepUpProcedure:        true,
	userv1connect.UserServiceFinishStepUpProcedure:       true,
	userv1connect.UserServiceConsumeStepUpProcedure:      true,
	userv1connect.UserServiceAuthorizeStaffProcedure:     true,
	userv1connect.UserServiceListStaffProcedure:          true,
	userv1connect.UserServiceRevealStaffContactProcedure: true,
	userv1connect.UserServiceGrantRoleProcedure:          true,
	userv1connect.UserServiceRevokeRoleProcedure:         true,
	userv1connect.UserServiceIssueEnrollCodeProcedure:    true,
	userv1connect.UserServiceListApprovalsProcedure:      true,
	userv1connect.UserServiceApproveActionProcedure:      true,
	userv1connect.UserServiceRejectActionProcedure:       true,
	userv1connect.UserServiceListMyPasskeysProcedure:     true,
	userv1connect.UserServiceRevokeMyPasskeyProcedure:    true,
	userv1connect.UserServiceLogoutAllSessionsProcedure:  true,
	userv1connect.UserServiceResolveCustomersProcedure:   true,
}

// forwardStaffToken adds the staff token to the staff calls and to nothing else.
func forwardStaffToken() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if tok := StaffToken(ctx); needsStaff[req.Spec().Procedure] && tok != "" {
				req.Header().Set(authn.StaffTokenHeader, tok)
			}
			return next(ctx, req)
		}
	})
}

// StaffRole and StaffMember are one account's roles as the admin app reads them.
type StaffRole struct {
	Role      string    `json:"role"`
	GrantedAt time.Time `json:"grantedAt"`
}

// StaffMember is an account that holds roles, with its name and phone (an ADMIN is the only reader).
type StaffMember struct {
	UserID      string      `json:"userId"`
	MaskedPhone string      `json:"maskedPhone"`
	Phone       string      `json:"phone"`
	FullName    string      `json:"fullName"`
	Roles       []StaffRole `json:"roles"`
	Passkeys    int         `json:"passkeys"`
}

// ListStaff lists the accounts that hold roles.
func (c *Client) ListStaff(ctx context.Context) ([]StaffMember, error) {
	m, err := callAs(ctx, c, c.rpc.ListStaff, &userv1.ListStaffRequest{}, nil)
	if err != nil {
		return nil, err
	}
	out := make([]StaffMember, len(m.GetStaff()))
	for i, s := range m.GetStaff() {
		out[i] = StaffMember{UserID: s.GetUserId(), MaskedPhone: s.GetMaskedPhone(), Phone: s.GetPhone(), FullName: s.GetFullName(), Roles: make([]StaffRole, len(s.GetRoles())), Passkeys: int(s.GetPasskeys())}
		for j, r := range s.GetRoles() {
			out[i].Roles[j] = StaffRole{Role: r.GetRole(), GrantedAt: r.GetGrantedAt().AsTime()}
		}
	}
	return out, nil
}

// GrantRole gives the account of phone the role and returns its id; granting ADMIN only files a request and returns its id as pendingID.
func (c *Client) GrantRole(ctx context.Context, phone, role string) (userID, pendingID string, err error) {
	m, err := callAs(ctx, c, c.rpc.GrantRole, &userv1.GrantRoleRequest{Phone: phone, Role: role}, nil)
	return m.GetUserId(), m.GetPendingId(), err
}

// RevokeRole takes the role from the account; revoking ADMIN only files a request (pendingID).
func (c *Client) RevokeRole(ctx context.Context, userID, role string) (pendingID string, err error) {
	m, err := callAs(ctx, c, c.rpc.RevokeRole, &userv1.RevokeRoleRequest{UserId: userID, Role: role}, nil)
	return m.GetPendingId(), err
}

// IssueEnrollCode files a request for a passkey enrollment code for the staff account; the code comes with the approval.
func (c *Client) IssueEnrollCode(ctx context.Context, userID string) (pendingID string, err error) {
	m, err := callAs(ctx, c, c.rpc.IssueEnrollCode, &userv1.IssueEnrollCodeRequest{UserId: userID}, nil)
	return m.GetPendingId(), err
}

// Approval is an ADMIN change that waits for a second ADMIN.
type Approval struct {
	ID          string    `json:"id"`
	Action      string    `json:"action"`
	TargetUser  string    `json:"targetUserId"`
	Role        string    `json:"role"`
	RequestedBy string    `json:"requestedBy"`
	RequestedAt time.Time `json:"requestedAt"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

// ListApprovals lists the requests that wait for a decision.
func (c *Client) ListApprovals(ctx context.Context) ([]Approval, error) {
	m, err := callAs(ctx, c, c.rpc.ListApprovals, &userv1.ListApprovalsRequest{}, nil)
	if err != nil {
		return nil, err
	}
	out := make([]Approval, len(m.GetApprovals()))
	for i, a := range m.GetApprovals() {
		out[i] = Approval{a.GetId(), a.GetAction(), a.GetTargetUserId(), a.GetRole(), a.GetRequestedBy(), a.GetRequestedAt().AsTime(), a.GetExpiresAt().AsTime()}
	}
	return out, nil
}

// ApproveAction runs a waiting change; for an enrollment request it returns the one-time code, else "".
func (c *Client) ApproveAction(ctx context.Context, id string) (code string, expires time.Time, err error) {
	m, err := callAs(ctx, c, c.rpc.ApproveAction, &userv1.ApproveActionRequest{Id: id}, nil)
	return m.GetEnrollCode(), m.GetExpiresAt().AsTime(), err
}

// RejectAction closes a waiting change without running it.
func (c *Client) RejectAction(ctx context.Context, id string) error {
	_, err := callAs(ctx, c, c.rpc.RejectAction, &userv1.RejectActionRequest{Id: id}, nil)
	return err
}

// Passkey is one of the caller's own passkeys.
type Passkey struct {
	ID             string     `json:"id"`
	Label          string     `json:"label"`
	CreatedAt      time.Time  `json:"createdAt"`
	LastUsedAt     *time.Time `json:"lastUsedAt"`
	BackupEligible bool       `json:"backupEligible"`
	BackupState    bool       `json:"backupState"`
}

// ListMyPasskeys lists the caller's own passkeys.
func (c *Client) ListMyPasskeys(ctx context.Context) ([]Passkey, error) {
	m, err := callAs(ctx, c, c.rpc.ListMyPasskeys, &userv1.ListMyPasskeysRequest{}, nil)
	if err != nil {
		return nil, err
	}
	out := make([]Passkey, len(m.GetPasskeys()))
	for i, p := range m.GetPasskeys() {
		out[i] = Passkey{ID: p.GetId(), Label: p.GetLabel(), CreatedAt: p.GetCreatedAt().AsTime(), BackupEligible: p.GetBackupEligible(), BackupState: p.GetBackupState()}
		if p.GetLastUsedAt() != nil {
			t := p.GetLastUsedAt().AsTime()
			out[i].LastUsedAt = &t
		}
	}
	return out, nil
}

// RevokeMyPasskey deletes one of the caller's own passkeys.
func (c *Client) RevokeMyPasskey(ctx context.Context, id string) error {
	_, err := callAs(ctx, c, c.rpc.RevokeMyPasskey, &userv1.RevokeMyPasskeyRequest{Id: id}, nil)
	return err
}

// LogoutAllSessions ends every session of the caller.
func (c *Client) LogoutAllSessions(ctx context.Context) error {
	_, err := callAs(ctx, c, c.rpc.LogoutAllSessions, &userv1.LogoutAllSessionsRequest{}, nil)
	return err
}

// AuthorizeStaff asks user whether the admin's session is live and the account still ACTIVE and holding
// every role its token carries (B4.7a): what a route that acts through another service asks first. nil
// means yes; the failure is user's raw connect error (UNAUTHENTICATED: no session, PERMISSION_DENIED: a role is gone).
func (c *Client) AuthorizeStaff(ctx context.Context) error {
	_, err := callAs(ctx, c, c.rpc.AuthorizeStaff, &userv1.AuthorizeStaffRequest{}, nil)
	return err
}

// ResolveCustomers returns the ids of the ACTIVE accounts that have the phones, and the phones, as sent, that match none.
func (c *Client) ResolveCustomers(ctx context.Context, phones []string) (ids, unmatched []string, err error) {
	m, err := callAs(ctx, c, c.rpc.ResolveCustomers, &userv1.ResolveCustomersRequest{Phones: phones}, nil)
	return m.GetUserIds(), m.GetUnmatched(), err
}

// BeginStepUp starts the passkey signature for one dangerous write (method, path and the base64url sha256 of its body); options is the browser's request options.
func (c *Client) BeginStepUp(ctx context.Context, method, path, bodyHash string) (id string, options []byte, err error) {
	m, err := callAs(ctx, c, c.rpc.BeginStepUp, &userv1.BeginStepUpRequest{Method: method, Path: path, BodyHash: bodyHash}, nil)
	return m.GetId(), m.GetOptions(), err
}

// FinishStepUp verifies the browser's assertion; credential is its JSON, passed through.
func (c *Client) FinishStepUp(ctx context.Context, id string, credential []byte) error {
	_, err := callAs(ctx, c, c.rpc.FinishStepUp, &userv1.FinishStepUpRequest{Id: id, Credential: credential}, nil)
	return err
}

// ConsumeStepUp spends the step-up for exactly this request; the failure is user's raw connect error (reason STEP_UP_REQUIRED).
func (c *Client) ConsumeStepUp(ctx context.Context, id, method, path, bodyHash string) error {
	_, err := callAs(ctx, c, c.rpc.ConsumeStepUp, &userv1.ConsumeStepUpRequest{Id: id, Method: method, Path: path, BodyHash: bodyHash}, nil)
	return err
}

// RevealStaffContact returns one staff member's phone and name; user audits the read.
func (c *Client) RevealStaffContact(ctx context.Context, userID string) (phone, fullName string, err error) {
	m, err := callAs(ctx, c, c.rpc.RevealStaffContact, &userv1.RevealStaffContactRequest{UserId: userID}, nil)
	return m.GetPhone(), m.GetFullName(), err
}
