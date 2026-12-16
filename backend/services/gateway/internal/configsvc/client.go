// Package configsvc is the gateway's client of the config service for the operators' calls (the staff routes). Each call
// has a deadline and a bulkhead of its own, so a slow config costs the gateway a fast error and nothing else. Failures are
// config's raw connect errors, so the staff routes can read their codes and reasons; a call the bulkhead refused is
// model.ErrShed. The devices' calls do not pass through the gateway.
package configsvc

import (
	"context"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/sync/semaphore"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	configv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1/configv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

// Client calls config's operator API.
type Client struct {
	admin   configv1connect.ConfigAdminServiceClient
	timeout time.Duration
	slots   *semaphore.Weighted
}

// New returns a client of the config service at baseURL; httpClient speaks cleartext HTTP/2 (catalog.HTTPClient).
func New(httpClient *http.Client, baseURL string, timeout time.Duration, maxInFlight int, opts ...connect.ClientOption) *Client {
	return &Client{
		admin:   configv1connect.NewConfigAdminServiceClient(httpClient, baseURL, append([]connect.ClientOption{connect.WithGRPC()}, opts...)...),
		timeout: timeout,
		slots:   semaphore.NewWeighted(int64(maxInFlight)),
	}
}

// ForwardStaffToken adds the operator's X-Staff-Token (user.WithStaffToken) to the calls to config and to nothing else.
func ForwardStaffToken() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if tok := user.StaffToken(ctx); tok != "" && strings.HasPrefix(req.Spec().Procedure, "/"+configv1connect.ConfigAdminServiceName+"/") {
				req.Header().Set(authn.StaffTokenHeader, tok)
			}
			return next(ctx, req)
		}
	})
}

func call[Req, Resp any](ctx context.Context, c *Client, rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error), req *Req) (*Resp, error) {
	if !c.slots.TryAcquire(1) {
		return nil, model.ErrShed
	}
	defer c.slots.Release(1)
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := rpc(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

// PutConfig writes the next version of a scope.
func (c *Client) PutConfig(ctx context.Context, r *configv1.PutConfigRequest) (*configv1.PutConfigResponse, error) {
	return call(ctx, c, c.admin.PutConfig, r)
}

// GetAdminConfig returns a version of a scope (the head when the version is 0).
func (c *Client) GetAdminConfig(ctx context.Context, r *configv1.GetAdminConfigRequest) (*configv1.GetAdminConfigResponse, error) {
	return call(ctx, c, c.admin.GetAdminConfig, r)
}

// ListVersions returns a page of a scope's versions, newest first.
func (c *Client) ListVersions(ctx context.Context, r *configv1.ListVersionsRequest) (*configv1.ListVersionsResponse, error) {
	return call(ctx, c, c.admin.ListVersions, r)
}

// RegisterDevice makes a device's credential; the token is in the answer once.
func (c *Client) RegisterDevice(ctx context.Context, r *configv1.RegisterDeviceRequest) (*configv1.RegisterDeviceResponse, error) {
	return call(ctx, c, c.admin.RegisterDevice, r)
}

// RevokeDevice ends a device's credential.
func (c *Client) RevokeDevice(ctx context.Context, r *configv1.RevokeDeviceRequest) (*configv1.RevokeDeviceResponse, error) {
	return call(ctx, c, c.admin.RevokeDevice, r)
}

// GetScopeStatus returns a scope's head and what each device reports as applied.
func (c *Client) GetScopeStatus(ctx context.Context, r *configv1.GetScopeStatusRequest) (*configv1.GetScopeStatusResponse, error) {
	return call(ctx, c, c.admin.GetScopeStatus, r)
}
