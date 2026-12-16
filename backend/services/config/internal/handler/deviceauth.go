package handler

import (
	"context"
	"log/slog"
	"strings"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/model"
)

// DeviceAuthenticator checks a device's credential and returns the scope it is bound to (service.Device).
type DeviceAuthenticator interface {
	Authenticate(ctx context.Context, deviceID, token string) (string, error)
}

// deviceIDHeader names the device; the token travels as "Authorization: Bearer <token>".
const deviceIDHeader = "X-Device-Id"

type deviceKey struct{}

type device struct{ id, scope string }

// DeviceAuth authenticates the devices' calls and puts the device and its scope in the context.
func DeviceAuth(uc DeviceAuthenticator, logger *slog.Logger) connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			id := req.Header().Get(deviceIDHeader)
			token, ok := strings.CutPrefix(req.Header().Get("Authorization"), "Bearer ")
			if !ok {
				token = "" // not a bearer header: no token
			}
			scope, err := uc.Authenticate(ctx, id, token)
			if err != nil {
				return nil, toConnect(ctx, logger, err)
			}
			return next(context.WithValue(ctx, deviceKey{}, device{id, scope}), req)
		}
	})
}

// authenticated is the calling device. asked is the scope a request names: empty is the device's own, any other is NOT_FOUND
// (no word on whether it exists). Without DeviceAuth in front there is no device: refused.
func authenticated(ctx context.Context, asked string) (device, error) {
	d, ok := ctx.Value(deviceKey{}).(device)
	switch {
	case !ok:
		return device{}, model.ErrUnauthenticated
	case asked != "" && asked != d.scope:
		return device{}, model.ErrNotFound
	}
	return d, nil
}
