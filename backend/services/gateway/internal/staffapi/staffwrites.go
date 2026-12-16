package staffapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/rest"
)

// FrozenFlag is the Unleash flag that pauses every staff write (docs/admin-security-plan.html P6): on when an admin account
// is suspected taken over. Off or absent is normal operation; reads and sign-in/out keep working for the investigation.
const FrozenFlag = "admin_writes_frozen"

// Flags is the feature-flag client (flags.Client).
type Flags interface {
	Enabled(ctx context.Context, name string, def bool) bool
}

// StaffWrites wraps the staff-api mux: while the freeze flag is on a POST, PUT or PATCH is 503 ADMIN_FROZEN, and every write is
// counted in staff_write_total{route,status} (the route pattern, never the path). The calls in exemptFromFreeze are not writes here. It also reports the flag as the gauge admin_writes_frozen, for the alert.
func StaffWrites(f Flags, next http.Handler) http.Handler {
	_, _ = otel.Meter("gateway").Int64ObservableGauge("admin_writes_frozen", metric.WithInt64Callback(func(ctx context.Context, o metric.Int64Observer) error {
		if f.Enabled(ctx, FrozenFlag, false) {
			o.Observe(1)
		} else {
			o.Observe(0)
		}
		return nil
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodPatch) || exemptFromFreeze(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		if f.Enabled(r.Context(), FrozenFlag, false) {
			rest.Fail(rec, http.StatusServiceUnavailable, "ADMIN_FROZEN", "Admin changes are paused.")
		} else {
			next.ServeHTTP(rec, r)
		}
		telemetry.Count(r.Context(), "staff_write_total", "route", r.Pattern, "status", strconv.Itoa(rec.status))
	})
}

// exemptFromFreeze: sign-in/out and step-up, and the calls that only shrink access (end every session, drop a passkey,
// reject a waiting request), which an incident needs most.
func exemptFromFreeze(path string) bool {
	return strings.HasPrefix(path, "/admin/api/v1/auth/") || path == "/admin/api/v1/sessions/end" ||
		(strings.HasPrefix(path, "/admin/api/v1/passkeys/") && strings.HasSuffix(path, "/revoke")) || strings.HasSuffix(path, "/reject")
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}
