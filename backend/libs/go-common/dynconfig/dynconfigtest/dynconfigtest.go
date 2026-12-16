// Package dynconfigtest is a fake config service with one scope, for a service's test of its tunables through a real
// dynconfig.Source: Put what an operator would write, and the Source follows it over HTTP (Connect), as in production.
package dynconfigtest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	configv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1/configv1connect"
)

// The Source's Options.Service and the credential the fake expects (the device and the scope are svc-test).
const (
	Service = "test"
	token   = "tok"
)

// Scope is the fake's scope svc-test: NOT_FOUND until the first Put.
type Scope struct {
	configv1connect.UnimplementedConfigDeviceServiceHandler
	URL       string
	TokenFile config.SecretFile
	version   atomic.Int64
	payload   atomic.Value
	hits      atomic.Int64
}

// New starts the fake and a token file for it; both go away with t.
func New(t testing.TB) *Scope {
	t.Helper()
	s := &Scope{}
	s.payload.Store(`{}`)
	mux := http.NewServeMux()
	mux.Handle(configv1connect.NewConfigDeviceServiceHandler(s))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	path := filepath.Join(t.TempDir(), "config_token")
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.TokenFile.UnmarshalText([]byte(path)); err != nil {
		t.Fatal(err)
	}
	s.URL = srv.URL
	return s
}

// Put writes the next version of the scope, as the config service would store it.
func (s *Scope) Put(payload string) {
	s.payload.Store(payload)
	s.version.Add(1)
}

// Hits is how many authenticated reads the service has made.
func (s *Scope) Hits() int64 { return s.hits.Load() }

// Source is a dynconfig.Source of this scope, started and polling every 20 ms until t ends.
func Source[T any](t testing.TB, s *Scope, defaults T, validate func(T) error) *dynconfig.Source[T] {
	t.Helper()
	src, err := dynconfig.New(dynconfig.Options[T]{
		Service: Service, URL: s.URL, TokenFile: s.TokenFile, Dir: t.TempDir(), Defaults: defaults, Validate: validate,
		Interval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := src.Start(ctx); err != nil {
		t.Fatal(err)
	}
	return src
}

// Eventually waits up to 10 s for ok, failing t with what if it never holds.
func Eventually(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out: %s", what)
}

func (s *Scope) check(h http.Header) error {
	if h.Get("X-Device-Id") != "svc-"+Service || h.Get("Authorization") != "Bearer "+token {
		return connect.NewError(connect.CodeUnauthenticated, nil)
	}
	s.hits.Add(1)
	if s.version.Load() == 0 {
		return connect.NewError(connect.CodeNotFound, nil)
	}
	return nil
}

// GetHead implements configv1connect.ConfigDeviceServiceHandler.
func (s *Scope) GetHead(_ context.Context, r *connect.Request[configv1.GetHeadRequest]) (*connect.Response[configv1.GetHeadResponse], error) {
	if err := s.check(r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&configv1.GetHeadResponse{Version: s.version.Load(), SchemaVersion: 1}), nil
}

// GetConfig implements configv1connect.ConfigDeviceServiceHandler.
func (s *Scope) GetConfig(_ context.Context, r *connect.Request[configv1.GetConfigRequest]) (*connect.Response[configv1.GetConfigResponse], error) {
	if err := s.check(r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&configv1.GetConfigResponse{Config: &configv1.Config{ScopeId: "svc-" + Service, Version: s.version.Load(), SchemaVersion: 1, Payload: []byte(s.payload.Load().(string))}}), nil
}

// ReportApplied implements configv1connect.ConfigDeviceServiceHandler.
func (s *Scope) ReportApplied(context.Context, *connect.Request[configv1.ReportAppliedRequest]) (*connect.Response[configv1.ReportAppliedResponse], error) {
	return connect.NewResponse(&configv1.ReportAppliedResponse{}), nil
}
