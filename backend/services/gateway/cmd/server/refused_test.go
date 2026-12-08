package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
)

// distrusting is the service-token check of a callee that was given another key for "gateway".
func distrusting(t *testing.T, self string, procs []string) connect.Interceptor {
	t.Helper()
	pub, err := authn.PublicKeyHex(strings.Repeat("09", 32))
	if err != nil {
		t.Fatal(err)
	}
	allow := authn.Allow{}
	for _, p := range procs {
		allow[p] = []string{"gateway"}
	}
	ic, err := authn.NewServiceVerifier(self, "gateway:"+pub, allow, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return ic
}

func serveH(t *testing.T, path string, h http.Handler) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL
}

// A refused service token is a deployment fault: 503 for the shopper (not "wrong code"/"locked"), never a 4xx.
func TestARefusedServiceTokenIsUnavailableNotAShopperError(t *testing.T) {
	procs := []string{userv1connect.UserServiceRequestOtpProcedure, userv1connect.UserServiceVerifyOtpProcedure}
	path, h := userv1connect.NewUserServiceHandler(&userStub{}, connect.WithInterceptors(distrusting(t, "user", procs)))
	userURL := serveH(t, path, h)
	base := startGatewayWith(t, func(c *Config) { c.UserURL = userURL }, "dev", serveStub(t, &stub{}).URL, time.Second)
	for _, p := range []string{verifyPath, reqPath} {
		body := verifyJSON
		if p == reqPath {
			body = reqJSON
		}
		resp, e, raw := send(t, base, p, "application/json", body)
		if resp.StatusCode != 503 || e.Error == nil || e.Error.Code != "UNAVAILABLE" || len(resp.Cookies()) != 0 {
			t.Errorf("%s: %d %s, want 503 UNAVAILABLE", p, resp.StatusCode, raw)
		}
	}

	cat := catalogv1connect.UnimplementedCatalogServiceHandler{}
	cpath, ch := catalogv1connect.NewCatalogServiceHandler(cat, connect.WithInterceptors(distrusting(t, "catalog", []string{catalogv1connect.CatalogServiceGetProductBySlugProcedure})))
	gw := startGateway(t, "dev", serveH(t, cpath, ch), time.Second)
	_, r := post(t, gw, productQuery, "")
	if firstCode(r) != "SERVICE_UNAVAILABLE" {
		t.Errorf("catalog refused the token: %+v", r)
	}
}

func TestAnEmptyAccessTokenIsNeverACookie(t *testing.T) {
	u := &userStub{noToken: true}
	base := startWithUser(t, u)
	resp, e, raw := send(t, base, verifyPath, "application/json", verifyJSON)
	if resp.StatusCode != 503 || e.Error == nil || len(resp.Cookies()) != 0 {
		t.Errorf("%d %s, cookies %v", resp.StatusCode, raw, resp.Cookies())
	}
}

// startWithUserRefusing is a gateway whose user callee distrusts the gateway's service token.
func startWithUserRefusing(t *testing.T) string {
	t.Helper()
	procs := []string{userv1connect.UserServiceRefreshSessionProcedure}
	path, h := userv1connect.NewUserServiceHandler(&userStub{}, connect.WithInterceptors(distrusting(t, "user", procs)))
	userURL := serveH(t, path, h)
	return startGatewayWith(t, func(c *Config) { c.UserURL = userURL }, "dev", serveStub(t, &stub{}).URL, time.Second)
}
