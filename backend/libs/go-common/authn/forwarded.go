package authn

import (
	"context"
	"errors"

	"connectrpc.com/connect"
)

// TokenVerifier checks the access token a gateway forwards (Verifier).
type TokenVerifier interface {
	Verify(ctx context.Context, raw string) (userID, sid string, r Result)
}

// Caller is the shopper a forwarded call acts for, and the token that says so (to pass on to user).
type Caller struct{ ID, Token string }

type callerKey struct{}

// CallerFrom returns the shopper ForwardedUser put in the context.
func CallerFrom(ctx context.Context) (Caller, bool) {
	c, ok := ctx.Value(callerKey{}).(Caller)
	return c, ok && c.ID != ""
}

// ForwardedUser puts the user named by the X-User-Token in the context, and refuses the call when
// there is none: every RPC of the services that use it is for a signed-in shopper. A missing,
// invalid or expired token is UNAUTHENTICATED; while user's keys have not been fetched yet nothing
// can be said about the token, which is UNAVAILABLE (retry), not a reason to sign the shopper out.
// It runs after the service token check, and the token is never logged. The session (sid) is not
// checked: such a service is not worth a call to user, so a revoked session's token works there
// until it expires (15 minutes).
func ForwardedUser(v TokenVerifier) connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			raw := req.Header().Get(UserTokenHeader)
			id, _, r := v.Verify(ctx, raw)
			switch r {
			case Valid:
				return next(context.WithValue(ctx, callerKey{}, Caller{ID: id, Token: raw}), req)
			case Unavailable:
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("keys not loaded yet"))
			default:
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated"))
			}
		}
	})
}
