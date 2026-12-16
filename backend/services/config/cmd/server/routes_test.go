package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1/configv1connect"
)

// An edge route to the device listener must never reach an admin procedure, and the internal one must not serve devices.
func TestEachListenerServesOnlyItsOwnService(t *testing.T) {
	deny := connect.UnaryInterceptorFunc(func(connect.UnaryFunc) connect.UnaryFunc {
		return func(context.Context, connect.AnyRequest) (connect.AnyResponse, error) {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("no"))
		}
	})
	internal, device := routes(nil, nil, deny)
	for _, tc := range []struct {
		name string
		mux  *http.ServeMux
		path string
		want int
	}{
		{"device listener, device procedure", device, configv1connect.ConfigDeviceServiceGetHeadProcedure, http.StatusUnauthorized},
		{"device listener, admin procedure", device, configv1connect.ConfigAdminServicePutConfigProcedure, http.StatusNotFound},
		{"internal listener, admin procedure", internal, configv1connect.ConfigAdminServicePutConfigProcedure, http.StatusUnauthorized},
		{"internal listener, device procedure", internal, configv1connect.ConfigDeviceServiceGetHeadProcedure, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, tc.path, strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			tc.mux.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("%s: status %d, want %d", tc.path, rec.Code, tc.want)
			}
		})
	}
}
