package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/rest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

// The staff sign-in (B4.6b2), served only on the staff-api listener: passkey registration and
// login, refresh and logout of the admin app. The WebAuthn JSON goes through as it is, never parsed
// here; tokens travel in cookies only. Browsers reach it same-origin through the admin app's proxy,
// so no CORS header is ever sent.
const (
	adminSessionCookie = "__Host-admin-session"
	AdminAccessCookie  = "__Host-admin-access" // read by staffapi.RequireStaff
	maxAdminBody       = 64 << 10
)

// Staff is the user service as the staff routes need it (user.Client).
type Staff interface {
	BeginAdminRegistration(ctx context.Context, enrollCode string) (ceremonyID string, options []byte, err error)
	FinishAdminRegistration(ctx context.Context, ceremonyID, otp string, credential []byte) error
	BeginAdminLogin(ctx context.Context) (ceremonyID string, options []byte, err error)
	FinishAdminLogin(ctx context.Context, ceremonyID string, credential []byte) (user.AdminSession, error)
	RefreshAdminSession(ctx context.Context, sessionToken string) (user.AdminSession, error)
	RevokeAdminSession(ctx context.Context, sessionToken string) error
}

// AdminAuthLimiter spends a token of the caller's per-IP bucket shared by the two begin calls; it
// returns how long to wait, 0 to go ahead (ratelimit.Limiter, which fails open).
type AdminAuthLimiter interface {
	AllowAdminAuth(r *http.Request) time.Duration
}

// StaffHandler serves the staff routes.
type StaffHandler struct {
	staff Staff
	limit AdminAuthLimiter
	log   *slog.Logger
}

// NewStaff returns the handler.
func NewStaff(staff Staff, limit AdminAuthLimiter, logger *slog.Logger) *StaffHandler {
	return &StaffHandler{staff: staff, limit: limit, log: logging.Component(logger, "staffauth")}
}

// Register adds the routes to mux, each behind the strict same-origin check.
func (h *StaffHandler) Register(mux *http.ServeMux) {
	for path, fn := range map[string]http.HandlerFunc{
		"register/begin":  h.registerBegin,
		"register/finish": h.registerFinish,
		"login/begin":     h.loginBegin,
		"login/finish":    h.loginFinish,
		"refresh":         h.refresh,
		"logout":          h.logout,
	} {
		mux.HandleFunc("POST /admin/api/v1/auth/"+path, func(w http.ResponseWriter, r *http.Request) {
			if rest.FetchSite(w, r, true) {
				fn(w, r)
			}
		})
	}
}

// ceremony is the answer of both begin calls.
type ceremony struct {
	Ceremony string          `json:"ceremony"`
	Options  json.RawMessage `json:"options"`
}

func (h *StaffHandler) registerBegin(w http.ResponseWriter, r *http.Request) {
	var b struct {
		EnrollCode string `json:"enrollCode"` // the access log redacts a key named enroll_code
	}
	if h.limited(w, r) || !rest.Decode(w, r, maxAdminBody, &b) {
		return
	}
	id, opts, err := h.staff.BeginAdminRegistration(r.Context(), b.EnrollCode)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	rest.OK(w, ceremony{id, opts})
}

func (h *StaffHandler) registerFinish(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Ceremony   string          `json:"ceremony"`
		OTP        string          `json:"otp"`
		Credential json.RawMessage `json:"credential"`
	}
	if !rest.Decode(w, r, maxAdminBody, &b) {
		return
	}
	if err := h.staff.FinishAdminRegistration(r.Context(), b.Ceremony, b.OTP, b.Credential); err != nil {
		h.fail(w, r, err)
		return
	}
	rest.OK(w, map[string]any{})
}

func (h *StaffHandler) loginBegin(w http.ResponseWriter, r *http.Request) {
	if h.limited(w, r) || !rest.Decode(w, r, maxEmptyBody, &struct{}{}) {
		return
	}
	id, opts, err := h.staff.BeginAdminLogin(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	rest.OK(w, ceremony{id, opts})
}

func (h *StaffHandler) loginFinish(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Ceremony   string          `json:"ceremony"`
		Credential json.RawMessage `json:"credential"`
	}
	if !rest.Decode(w, r, maxAdminBody, &b) {
		return
	}
	s, err := h.staff.FinishAdminLogin(r.Context(), b.Ceremony, b.Credential)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	setAdminCookie(w, adminSessionCookie, s.SessionToken, s.SessionExpires)
	setAdminCookie(w, AdminAccessCookie, s.AccessToken, s.AccessExpires)
	rest.OK(w, map[string]any{"roles": s.Roles, "accessExpiresAt": s.AccessExpires, "sessionExpiresAt": s.SessionExpires})
}

// refresh sets the access cookie only: the session token does not change, and the session cookie
// keeps the lifetime it was given at login.
func (h *StaffHandler) refresh(w http.ResponseWriter, r *http.Request) {
	if !rest.Decode(w, r, maxEmptyBody, &struct{}{}) {
		return
	}
	c, err := r.Cookie(adminSessionCookie)
	if err != nil || c.Value == "" {
		adminRefused(w)
		return
	}
	s, err := h.staff.RefreshAdminSession(r.Context(), c.Value)
	if err != nil {
		if refused(err) { // user's definitive no; while it is down the cookies stay
			clearAdminCookies(w)
		}
		h.fail(w, r, err)
		return
	}
	setAdminCookie(w, AdminAccessCookie, s.AccessToken, s.AccessExpires)
	rest.OK(w, map[string]any{"roles": s.Roles, "accessExpiresAt": s.AccessExpires})
}

// logout revokes the session and clears the cookies; when user cannot be reached the revoke did
// not happen, so the cookies stay for the client to try again.
func (h *StaffHandler) logout(w http.ResponseWriter, r *http.Request) {
	if !rest.Decode(w, r, maxEmptyBody, &struct{}{}) {
		return
	}
	if c, err := r.Cookie(adminSessionCookie); err == nil && c.Value != "" {
		if err := h.staff.RevokeAdminSession(r.Context(), c.Value); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	clearAdminCookies(w)
	rest.OK(w, map[string]any{})
}

// limited answers 429 itself when the caller's address spent its begin bucket.
func (h *StaffHandler) limited(w http.ResponseWriter, r *http.Request) bool {
	return limited(w, r, h.limit)
}

func limited(w http.ResponseWriter, r *http.Request, limit AdminAuthLimiter) bool {
	wait := limit.AllowAdminAuth(r)
	if wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		rest.Fail(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts. Try again later.")
	}
	return wait > 0
}

// refused is user saying no, whatever was wrong (wrong or unknown credential, expired ceremony, closed account).
func refused(err error) bool {
	return errors.Is(err, user.ErrWrongCode) || errors.Is(err, user.ErrLocked) || errors.Is(err, user.ErrExpired)
}

func adminRefused(w http.ResponseWriter) {
	rest.Fail(w, http.StatusUnauthorized, "SIGN_IN_FAILED", "Sign-in failed.")
}

// fail gives every refusal the same 401, so nothing tells a probe which part was wrong; only a
// limit (429) and a malformed request (400) are told apart.
func (h *StaffHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var limited user.RateLimited
	switch {
	case errors.As(err, &limited):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(limited.After.Seconds()))))
		rest.Fail(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts. Try again later.")
	case errors.Is(err, user.ErrInvalid):
		rest.Fail(w, http.StatusBadRequest, "INVALID_REQUEST", "The request is not valid.")
	case refused(err):
		adminRefused(w)
	default:
		if err != user.ErrUnavailable { // shed by the breaker or the bulkhead: nothing new to say
			h.log.WarnContext(r.Context(), "user call failed", "code", connect.CodeOf(err).String()) // never the error text: it comes from a call that carried a credential
		}
		rest.Fail(w, http.StatusServiceUnavailable, "UNAVAILABLE", "Try again in a moment.")
	}
}

// setAdminCookie: __Host- forces Secure and Path=/; Strict because the admin app is one origin.
func setAdminCookie(w http.ResponseWriter, name, value string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: max(1, int(time.Until(expires).Seconds())),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
}

func clearAdminCookies(w http.ResponseWriter) {
	for _, name := range []string{adminSessionCookie, AdminAccessCookie} {
		http.SetCookie(w, &http.Cookie{Name: name, Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	}
}
