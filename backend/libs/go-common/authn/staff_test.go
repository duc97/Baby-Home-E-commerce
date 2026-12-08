package authn_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
)

type staff struct {
	c authn.Claims
	r authn.Result
}

func (s staff) VerifyStaff(context.Context, string) (authn.Claims, authn.Result) { return s.c, s.r }

// callStaff runs one unary call through RequireRole(…, "ADMIN") and returns its code, and the account the handler saw.
func callStaff(t *testing.T, v staff) (connect.Code, uuid.UUID) {
	t.Helper()
	var seen uuid.UUID
	h := authn.RequireRole(v, "ADMIN").WrapUnary(func(ctx context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
		seen, _ = authn.StaffFrom(ctx)
		return connect.NewResponse(&struct{}{}), nil
	})
	req := connect.NewRequest(&struct{}{})
	req.Header().Set(authn.StaffTokenHeader, "t")
	_, err := h(context.Background(), req)
	if err == nil {
		return 0, seen
	}
	return connect.CodeOf(err), seen
}

func TestRequireRole(t *testing.T) {
	id := uuid.NewString()
	for name, tc := range map[string]struct {
		v    staff
		want connect.Code
	}{
		"an admin passes":            {staff{authn.Claims{UserID: id, Roles: []string{"SUPPORT", "ADMIN"}}, authn.Valid}, 0},
		"another role is denied":     {staff{authn.Claims{UserID: id, Roles: []string{"SUPPORT"}}, authn.Valid}, connect.CodePermissionDenied},
		"no roles is denied":         {staff{authn.Claims{UserID: id}, authn.Valid}, connect.CodePermissionDenied},
		"an invalid token":           {staff{authn.Claims{UserID: id, Roles: []string{"ADMIN"}}, authn.Invalid}, connect.CodeUnauthenticated},
		"keys not loaded":            {staff{authn.Claims{}, authn.Unavailable}, connect.CodeUnavailable},
		"an account that is no uuid": {staff{authn.Claims{UserID: "x", Roles: []string{"ADMIN"}}, authn.Valid}, connect.CodeUnauthenticated},
		"the nil account":            {staff{authn.Claims{UserID: uuid.Nil.String(), Roles: []string{"ADMIN"}}, authn.Valid}, connect.CodeUnauthenticated},
	} {
		t.Run(name, func(t *testing.T) {
			got, seen := callStaff(t, tc.v)
			if got != tc.want || (got == 0) != (seen.String() == id) {
				t.Errorf("code %v, account %v, want %v", got, seen, tc.want)
			}
		})
	}
}
