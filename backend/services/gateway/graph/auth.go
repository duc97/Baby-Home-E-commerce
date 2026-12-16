package graph

import (
	"context"
	"errors"
	"slices"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

// RequireCSRF refuses a mutation that a signed-in shopper sends with the cookie but without a
// valid CSRF token (session.Identity.CSRFValid): GraphQL error FORBIDDEN / reason CSRF, which the
// client answers by refreshing once and retrying, and an HTTP 403 (session.RefuseCSRF). SameSite=Lax
// is not enough alone (a hijacked sibling subdomain is same-site, docs/backend-plan.html §6.1).
// Bearer requests need no token (a cross-site form cannot set the header), and an anonymous or
// expired cookie carries no privilege to forge: the resolver answers UNAUTHENTICATED.
// The check is on the operation type, so a mutation added later is covered without anyone remembering.
// Caveat: a future mutation that acts for an anonymous shopper through another cookie (a server-side
// guest cart, say) is not covered by this and must be CSRF-checked too. REST writes need the same rule.
func RequireCSRF() graphql.OperationMiddleware {
	return func(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
		id := session.From(ctx)
		if op := graphql.GetOperationContext(ctx).Operation; op != nil && op.Operation == ast.Mutation && id.UserID != "" && id.ViaCookie && !id.CSRFValid {
			session.RefuseCSRF(ctx)
			return graphql.OneShot(&graphql.Response{Errors: gqlerror.List{{
				Message: "forbidden", Extensions: map[string]any{"code": "FORBIDDEN", "reason": "CSRF"},
			}}})
		}
		return next(ctx)
	}
}

// signedIn is nil when the request carries a verified access token, else the error to answer with.
// The user service is told who the shopper is by the forwarded token (internal/user), never by an argument.
func signedIn(ctx context.Context) error {
	id := session.From(ctx)
	switch {
	case id.Unavailable:
		return model.ErrAuthUnavailable
	case id.Expired:
		return model.ErrTokenExpired
	case id.UserID == "":
		return model.ErrUnauthenticated
	}
	return nil
}

// profileFields are the Viewer fields that need the user service.
var profileFields = []string{"phone", "children", "addresses", "notificationPreferences", "consents"}

// viewer is the resolver of Query.viewer: the identity the session middleware put in ctx, and the
// profile from user only when the query selects one of its fields (`viewer { id }` makes no call).
func (r *Resolver) viewer(ctx context.Context) (*model.Viewer, error) {
	switch err := signedIn(ctx); {
	case errors.Is(err, model.ErrUnauthenticated):
		return nil, nil // anonymous
	case err != nil:
		return nil, err
	}
	if !slices.ContainsFunc(graphql.CollectAllFields(ctx), func(f string) bool { return slices.Contains(profileFields, f) }) {
		return &model.Viewer{ID: session.From(ctx).UserID}, nil
	}
	v, err := r.Users.Profile(ctx)
	if err != nil {
		return nil, err
	}
	v.ID = session.From(ctx).UserID
	return v, nil
}
