package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/rest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

// StaffChecker is the user service as the hint needs it (user.Client).
type StaffChecker interface {
	IsStaff(ctx context.Context) (bool, error)
}

// StaffHint serves GET /api/v1/me/staff: {"data":{"staff":true}} when the signed-in shopper holds a staff role, so
// the storefront shows its "Admin" link only to them. It is a hint, not an authorization: /admin has its own
// passkey sign-in, and the staff API re-checks the role in the database on every call. It must run inside
// session.Middleware.
type StaffHint struct {
	users StaffChecker
	log   *slog.Logger
}

// NewStaffHint returns the handler.
func NewStaffHint(users StaffChecker, logger *slog.Logger) *StaffHint {
	return &StaffHint{users: users, log: logging.Component(logger, "staffhint")}
}

// ServeHTTP answers with the hint or with the project's error envelope.
func (h *StaffHint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		rest.Fail(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Use GET.")
		return
	}
	id := session.From(r.Context())
	switch {
	case id.Unavailable:
		rest.Fail(w, http.StatusServiceUnavailable, "UNAVAILABLE", "Try again in a moment.")
		return
	case id.UserID == "":
		rest.Fail(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Sign in again.")
		return
	}
	staff, err := h.users.IsStaff(r.Context())
	switch {
	case errors.Is(err, user.ErrWrongCode): // UNAUTHENTICATED: the session was ended or the account is closed
		rest.Fail(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Sign in again.")
		return
	case err != nil:
		if err != user.ErrUnavailable {
			h.log.WarnContext(r.Context(), "staff hint failed", "error", err)
		}
		rest.Fail(w, http.StatusServiceUnavailable, "UNAVAILABLE", "Try again in a moment.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	rest.OK(w, map[string]bool{"staff": staff})
}
