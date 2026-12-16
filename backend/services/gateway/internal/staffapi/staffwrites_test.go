package staffapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

type frozen bool

func (f frozen) Enabled(context.Context, string, bool) bool { return bool(f) }

func TestFrozenStaffAPIRefusesWritesButNotReadsOrSignIn(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	for name, tc := range map[string]struct {
		frozen       bool
		method, path string
		want         int
	}{
		"write, not frozen":      {false, "POST", "/admin/api/v1/orders/1/cancel", http.StatusTeapot},
		"write, frozen":          {true, "POST", "/admin/api/v1/orders/1/cancel", http.StatusServiceUnavailable},
		"put, frozen":            {true, "PUT", "/admin/api/v1/config/scopes/a/config", http.StatusServiceUnavailable},
		"device token, frozen":   {true, "POST", "/admin/api/v1/config/scopes/a/devices", http.StatusServiceUnavailable},
		"device revoke, frozen":  {true, "POST", "/admin/api/v1/config/devices/d/revoke", http.StatusServiceUnavailable},
		"patch, frozen":          {true, "PATCH", "/admin/api/v1/catalog/products/1", http.StatusServiceUnavailable},
		"read, frozen":           {true, "GET", "/admin/api/v1/orders", http.StatusTeapot},
		"sign-in, frozen":        {true, "POST", "/admin/api/v1/auth/login/begin", http.StatusTeapot},
		"end sessions, frozen":   {true, "POST", "/admin/api/v1/sessions/end", http.StatusTeapot},
		"passkey revoke, frozen": {true, "POST", "/admin/api/v1/passkeys/1/revoke", http.StatusTeapot},
		"reject, frozen":         {true, "POST", "/admin/api/v1/staff/approvals/1/reject", http.StatusTeapot},
		"role revoke, frozen":    {true, "POST", "/admin/api/v1/staff/1/revoke", http.StatusServiceUnavailable},
		"sign-out, frozen":       {true, "POST", "/admin/api/v1/auth/logout", http.StatusTeapot},
	} {
		w := httptest.NewRecorder()
		StaffWrites(frozen(tc.frozen), ok).ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.want {
			t.Errorf("%s: %d, want %d", name, w.Code, tc.want)
		}
	}
}
