package authn

import (
	"context"
	"errors"
	"slices"

	"connectrpc.com/connect"
	"github.com/google/uuid"
)

// StaffVerifier checks the staff token (Verifier of the admin audience).
type StaffVerifier interface {
	VerifyStaff(ctx context.Context, raw string) (Claims, Result)
}

type staffKey struct{}

// StaffFrom returns the account RequireRole put in the context.
func StaffFrom(ctx context.Context) (uuid.UUID, bool) {
	a, _ := ctx.Value(staffKey{}).(uuid.UUID)
	return a, a != uuid.Nil
}

// RequireRole puts the account of a valid X-Staff-Token that carries the role in the context, and refuses everything
// else before the RPC runs: UNAUTHENTICATED without a token, an invalid or expired one, or the shopper's;
// PERMISSION_DENIED without the role in its roles claim; UNAVAILABLE while the admin keys have not been fetched
// (nothing can be said about the token yet). The service decides this itself from the signed claim, whatever the
// gateway did: the gateway has additionally asked user whether the session is live and the role still held. It runs
// after the service token check and never on a service that also uses ForwardedUser. The token is never logged.
func RequireRole(v StaffVerifier, role string) connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			c, res := v.VerifyStaff(ctx, req.Header().Get(StaffTokenHeader))
			switch res {
			case Valid:
			case Unavailable:
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("staff keys not loaded"))
			default:
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("staff token required"))
			}
			actor, err := uuid.Parse(c.UserID)
			if err != nil || actor == uuid.Nil {
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("staff token required"))
			}
			if !slices.Contains(c.Roles, role) {
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("missing role "+role))
			}
			return next(context.WithValue(ctx, staffKey{}, actor), req)
		}
	})
}
