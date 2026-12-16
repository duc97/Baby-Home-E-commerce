// Package handler serves config.v1 over connect-go: parse, call the service, map the result or the error. No business logic.
package handler

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1/configv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/model"
)

// Allow says which callers may call what (go-common/authn): only the gateway calls the operators' side. Default deny.
// The devices' side is not here: a device is no service, it carries its own credential (DeviceAuth).
var Allow = authn.Allow{
	// The operators' side (admin.go): the service token here, the operator's own token checked by RequireRole.
	configv1connect.ConfigAdminServicePutConfigProcedure:      {"gateway"},
	configv1connect.ConfigAdminServiceGetAdminConfigProcedure: {"gateway"},
	configv1connect.ConfigAdminServiceListVersionsProcedure:   {"gateway"},
	configv1connect.ConfigAdminServiceGetScopeStatusProcedure: {"gateway"},
	configv1connect.ConfigAdminServiceRegisterDeviceProcedure: {"gateway"},
	configv1connect.ConfigAdminServiceRevokeDeviceProcedure:   {"gateway"},
}

// reasonHeader carries the machine-readable reason of a refusal (the gateway reads it).
const reasonHeader = "Error-Reason"

func toConnect(ctx context.Context, log *slog.Logger, err error) error {
	var reason *model.Reason
	switch {
	case errors.As(err, &reason): // a refusal with a code: a code per kind, the reason in a header
		code := connect.CodeInvalidArgument
		if errors.Is(err, model.ErrFailedPrecondition) {
			code = connect.CodeFailedPrecondition
		}
		e := connect.NewError(code, errors.New(reason.Code))
		e.Meta().Set(reasonHeader, reason.Code)
		return e
	case errors.Is(err, model.ErrUnauthenticated):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated"))
	case errors.Is(err, model.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, model.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, errors.New("not found"))
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, errors.New("request canceled"))
	case errors.Is(err, context.DeadlineExceeded), postgres.Unreachable(err):
		log.WarnContext(ctx, "config rpc: unavailable", "error", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("unavailable"))
	default:
		log.ErrorContext(ctx, "config rpc failed", "error", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}
