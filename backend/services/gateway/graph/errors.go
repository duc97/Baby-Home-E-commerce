package graph

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
)

// PresentError turns a resolver error into the GraphQL error the client sees, with its code in
// extensions.code (docs/backend-plan.html §3.3). Only errors meant for clients keep their text;
// anything unexpected becomes a fixed INTERNAL message and is logged in full.
//
// GraphQL answers errors with HTTP 200, so the errors that are ours (INTERNAL, *UNAVAILABLE) are also
// counted in graphql.server.errors: the alert on the error rate reads it next to the HTTP metrics (one request with several failing fields counts once per error, so the ratio can overstate).
func PresentError(logger *slog.Logger) graphql.ErrorPresenterFunc {
	ours, _ := otel.Meter("gateway").Int64Counter("graphql.server.errors")
	return func(ctx context.Context, err error) *gqlerror.Error {
		gerr := graphql.DefaultErrorPresenter(ctx, err)
		var gqlErr *gqlerror.Error
		if errors.As(err, &gqlErr) && gqlErr.Err == nil { // a wrapped resolver error has an Err
			// gqlgen's own: an unreadable, oversized or invalid request, a parse or validation
			// failure. Most carry a code; the rest are the client's mistake, never ours.
			if gerr.Extensions["code"] == nil {
				gerr.Extensions = map[string]any{"code": "BAD_USER_INPUT"}
			}
			return gerr
		}
		code, msg := "INTERNAL", "internal error"
		switch {
		case errors.Is(err, model.ErrNotFound):
			code, msg = "NOT_FOUND", "not found"
		case errors.Is(err, model.ErrUnauthenticated):
			code, msg = "UNAUTHENTICATED", "unauthenticated"
		case errors.Is(err, model.ErrLimitReached):
			code, msg = "LIMIT_REACHED", "limit reached"
		case errors.Is(err, model.ErrPolicyOutdated):
			code, msg = "POLICY_OUTDATED", "policy version outdated"
		case errors.Is(err, model.ErrConsentRequired):
			code, msg = "CONSENT_REQUIRED", "consent required"
		case errors.Is(err, model.ErrRoleHeld):
			code, msg = "ROLE_HELD", "revoke the role before deleting the account"
		case errors.Is(err, model.ErrInvalidOTP):
			code, msg = "INVALID_OTP", "the code is wrong"
		case errors.Is(err, model.ErrOTPExpired):
			code, msg = "OTP_EXPIRED", "the code has expired"
		case errors.Is(err, model.ErrRateLimited):
			code, msg = "RATE_LIMITED", "too many attempts"
		case errors.Is(err, model.ErrAuthUnavailable):
			code, msg = "UNAVAILABLE", "sign-in is temporarily unavailable"
		case errors.Is(err, model.ErrTokenExpired):
			gerr.Message, gerr.Extensions = "unauthenticated", map[string]any{"code": "UNAUTHENTICATED", "reason": "TOKEN_EXPIRED"}
			return gerr
		case errors.Is(err, model.ErrInvalidArgument):
			code, msg = "BAD_USER_INPUT", err.Error()
		case errors.Is(err, model.ErrShed): // the breaker logs when it changes state; a line per refused call would flood
			code, msg = "SERVICE_UNAVAILABLE", "service temporarily unavailable"
		case errors.Is(err, model.ErrUnavailable):
			logger.WarnContext(ctx, "graphql: service unavailable", "error", err)
			code, msg = "SERVICE_UNAVAILABLE", "service temporarily unavailable"
		case errors.Is(err, context.Canceled): // the client went away: nothing to log
			code, msg = "CANCELED", "request canceled"
		default:
			logger.ErrorContext(ctx, "graphql: resolver failed", "error", err)
		}
		gerr.Message, gerr.Extensions = msg, map[string]any{"code": code}
		if code == "INTERNAL" || code == "SERVICE_UNAVAILABLE" || code == "UNAVAILABLE" {
			ours.Add(ctx, 1, metric.WithAttributes(attribute.String("code", code)))
		}
		return gerr
	}
}

// Recover turns a panic in a resolver into an error, so one bad request cannot take the process
// down. The stack travels in the error: PresentError logs it once, with the request id.
func Recover(_ context.Context, v any) error {
	return fmt.Errorf("panic: %v\n%s", v, debug.Stack())
}
