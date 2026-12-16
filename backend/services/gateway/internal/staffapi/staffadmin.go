// Package staffapi serves the staff app's REST API on the staff-api listener (/admin/api/v1/..., backend-plan.html §3.1):
// staff management and step-up, and the admin routes of catalog, promotions, content and orders. Every route sits behind
// RequireStaff; sign-in itself (passkey ceremonies, the admin cookies) is internal/auth.
package staffapi

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/auth"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/rest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

// Staff management (B4.6c), on the staff-api listener behind RequireStaff. The gateway checks only
// that the access cookie is a valid admin token and forwards it; user decides what the account may
// do (it must be an ADMIN in Postgres now, with a live session), so there is no role check here.

// StaffAdmin is the user service as the staff management routes need it (user.Client).
type StaffAdmin interface {
	ListStaff(ctx context.Context) ([]user.StaffMember, error)
	RevealStaffContact(ctx context.Context, userID string) (phone, fullName string, err error)
	GrantRole(ctx context.Context, phone, role string) (userID, pendingID string, err error)
	RevokeRole(ctx context.Context, userID, role string) (pendingID string, err error)
	IssueEnrollCode(ctx context.Context, userID string) (pendingID string, err error)
	ListApprovals(ctx context.Context) ([]user.Approval, error)
	ApproveAction(ctx context.Context, id string) (code string, expires time.Time, err error)
	RejectAction(ctx context.Context, id string) error
	ListMyPasskeys(ctx context.Context) ([]user.Passkey, error)
	RevokeMyPasskey(ctx context.Context, id string) error
	LogoutAllSessions(ctx context.Context) error
	BeginStepUp(ctx context.Context, method, path, bodyHash string) (id string, options []byte, err error)
	FinishStepUp(ctx context.Context, id string, credential []byte) error
}

// StaffAuthorizer asks user whether an admin may still act (user.Client.AuthorizeStaff). It is a client of its
// own, so a flood of anonymous passkey sign-ins cannot take the slots of every admin catalog call.
type StaffAuthorizer interface {
	AuthorizeStaff(ctx context.Context) error
	ConsumeStepUp(ctx context.Context, id, method, path, bodyHash string) error
}

// StaffVerifier checks an admin access token (authn.Verifier made with the admin audience).
type StaffVerifier interface {
	Verify(ctx context.Context, raw string) (userID, sid string, r authn.Result)
}

// RequireStaff lets a request through only with a valid admin access token in the admin access
// cookie (never a header), and puts the token where the user client forwards it. Expired or invalid
// is 401 and leaves the cookies alone: the app refreshes, and signs in again if that is refused.
// 503 while the admin keys are not loaded yet: nothing can be said about the token.
func RequireStaff(v StaffVerifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(auth.AdminAccessCookie)
			if err != nil {
				rest.Fail(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Sign in.")
				return
			}
			_, sid, res := v.Verify(r.Context(), c.Value)
			switch res {
			case authn.Valid:
				ctx := context.WithValue(user.WithStaffToken(r.Context(), c.Value), staffSIDKey{}, sid)
				next.ServeHTTP(w, r.WithContext(ctx))
			case authn.Unavailable:
				rest.Fail(w, http.StatusServiceUnavailable, "UNAVAILABLE", "Try again in a moment.")
			default:
				rest.Fail(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Sign in.")
			}
		})
	}
}

type staffSIDKey struct{}

// StaffReadLimiter spends a token of an admin session's read or reveal bucket; it returns how long to wait, 0 to go ahead
// (ratelimit.Limiter, which fails open).
type StaffReadLimiter interface {
	AllowStaffRead(sid string) time.Duration
	AllowStaffReveal(sid string) time.Duration
	AllowStaffWrite(sid string) time.Duration
	AllowStaffStepUp(sid string) time.Duration
}

// WithReadLimits caps what one admin session may read and reveal.
func (h *StaffAdminHandler) WithReadLimits(l StaffReadLimiter) *StaffAdminHandler {
	h.reads = l
	return h
}

// spent answers 429 itself when the session's bucket (read or reveal) is empty.
func (h *StaffAdminHandler) spent(w http.ResponseWriter, r *http.Request, reveal bool) bool {
	if reveal {
		return h.limited(w, r, "reveal", StaffReadLimiter.AllowStaffReveal)
	}
	return h.limited(w, r, "read", StaffReadLimiter.AllowStaffRead)
}

// limited spends the session's token with allow (nil limits: no limit) and answers 429 with the kind counted when empty.
func (h *StaffAdminHandler) limited(w http.ResponseWriter, r *http.Request, kind string, allow func(StaffReadLimiter, string) time.Duration) bool {
	if h.reads == nil {
		return false
	}
	sid, _ := r.Context().Value(staffSIDKey{}).(string)
	wait := allow(h.reads, sid)
	if wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		telemetry.Count(r.Context(), "staff_read_limited_total", "kind", kind)
		rest.Fail(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many requests. Try again later.")
	}
	return wait > 0
}

// StaffAdminHandler serves the staff management routes and the catalog admin routes.
type StaffAdminHandler struct {
	admin   StaffAdmin
	authz   StaffAuthorizer
	catalog StaffCatalog
	reads   StaffReadLimiter // set by WithReadLimits
	log     *slog.Logger

	promo     StaffPromotion   // set by WithPromotions
	customers CustomerResolver // with it
	orders    StaffOrders      // set by WithOrders
	content   StaffContent     // set by WithContent
	config    StaffConfig      // set by WithConfig
}

// NewStaffAdmin returns the handler.
func NewStaffAdmin(admin StaffAdmin, authz StaffAuthorizer, catalog StaffCatalog, logger *slog.Logger) *StaffAdminHandler {
	return &StaffAdminHandler{admin: admin, authz: authz, catalog: catalog, log: logging.Component(logger, "staffadmin")}
}

// Register adds the routes to mux behind require; the POSTs also need the strict same-origin check.
func (h *StaffAdminHandler) Register(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	mux.Handle("GET /admin/api/v1/staff", require(http.HandlerFunc(h.list)))
	for path, fn := range map[string]http.HandlerFunc{"roles/grant": h.grant, "roles/revoke": h.revoke, "enroll-code": h.enrollCode} {
		step := h.stepUp(fn)
		mux.Handle("POST /admin/api/v1/staff/"+path, require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rest.FetchSite(w, r, true) {
				step(w, r)
			}
		})))
	}
	mux.Handle("GET /admin/api/v1/staff/approvals", require(http.HandlerFunc(h.approvals)))
	for action, fn := range map[string]http.HandlerFunc{"approve": h.approve, "reject": h.reject} {
		step := h.stepUp(fn)
		mux.Handle("POST /admin/api/v1/staff/approvals/{id}/"+action, require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rest.FetchSite(w, r, true) {
				step(w, r)
			}
		})))
	}
	mux.Handle("GET /admin/api/v1/passkeys", require(http.HandlerFunc(h.passkeys)))
	revoke := h.stepUp(h.revokePasskey)
	mux.Handle("POST /admin/api/v1/passkeys/{id}/revoke", require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rest.FetchSite(w, r, true) {
			revoke(w, r)
		}
	})))
	mux.Handle("POST /admin/api/v1/sessions/end", require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rest.FetchSite(w, r, true) || !rest.Decode(w, r, maxEmptyBody, &struct{}{}) {
			return
		}
		if err := h.admin.LogoutAllSessions(r.Context()); err != nil {
			h.fail(w, r, err)
			return
		}
		rest.OK(w, map[string]any{})
	})))
	h.registerStepUp(mux, require)
	mux.Handle("POST /admin/api/v1/staff/{id}/contact", require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rest.FetchSite(w, r, true) || h.spent(w, r, true) || !rest.Decode(w, r, maxEmptyBody, &struct{}{}) {
			return
		}
		phone, name, err := h.admin.RevealStaffContact(r.Context(), r.PathValue("id"))
		if err != nil {
			h.fail(w, r, err)
			return
		}
		telemetry.Count(r.Context(), "pii_reveal_total", "entity", "user")
		rest.OK(w, map[string]string{"phone": phone, "fullName": name})
	})))
	h.registerCatalog(mux, require)
	if h.promo != nil {
		h.registerPromotions(mux, require)
	}
	if h.orders != nil {
		h.registerOrders(mux, require)
	}
	if h.content != nil {
		h.registerContent(mux, require)
	}
	if h.config != nil {
		h.registerConfig(mux, require)
	}
}

func (h *StaffAdminHandler) list(w http.ResponseWriter, r *http.Request) {
	ms, err := h.admin.ListStaff(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	rest.OK(w, ms)
}

func (h *StaffAdminHandler) grant(w http.ResponseWriter, r *http.Request) {
	var b struct{ Phone, Role string }
	if !rest.Decode(w, r, maxAdminBody, &b) {
		return
	}
	id, pending, err := h.admin.GrantRole(r.Context(), b.Phone, b.Role)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	rest.OK(w, map[string]string{"userId": id, "pendingId": pending})
}

func (h *StaffAdminHandler) revoke(w http.ResponseWriter, r *http.Request) {
	var b struct {
		UserID string `json:"userId"`
		Role   string `json:"role"`
	}
	if !rest.Decode(w, r, maxAdminBody, &b) {
		return
	}
	pending, err := h.admin.RevokeRole(r.Context(), b.UserID, b.Role)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	rest.OK(w, map[string]string{"pendingId": pending})
}

func (h *StaffAdminHandler) enrollCode(w http.ResponseWriter, r *http.Request) {
	var b struct {
		UserID string `json:"userId"`
	}
	if !rest.Decode(w, r, maxAdminBody, &b) {
		return
	}
	pending, err := h.admin.IssueEnrollCode(r.Context(), b.UserID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	rest.OK(w, map[string]string{"pendingId": pending})
}

func (h *StaffAdminHandler) approvals(w http.ResponseWriter, r *http.Request) {
	as, err := h.admin.ListApprovals(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	rest.OK(w, as)
}

func (h *StaffAdminHandler) approve(w http.ResponseWriter, r *http.Request) {
	if !rest.Decode(w, r, maxEmptyBody, &struct{}{}) {
		return
	}
	code, exp, err := h.admin.ApproveAction(r.Context(), r.PathValue("id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	res := map[string]any{}
	if code != "" {
		res["enrollCode"], res["expiresAt"] = code, exp
	}
	rest.OK(w, res)
}

func (h *StaffAdminHandler) reject(w http.ResponseWriter, r *http.Request) {
	if !rest.Decode(w, r, maxEmptyBody, &struct{}{}) {
		return
	}
	if err := h.admin.RejectAction(r.Context(), r.PathValue("id")); err != nil {
		h.fail(w, r, err)
		return
	}
	rest.OK(w, map[string]any{})
}

func (h *StaffAdminHandler) passkeys(w http.ResponseWriter, r *http.Request) {
	ps, err := h.admin.ListMyPasskeys(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	rest.OK(w, ps)
}

func (h *StaffAdminHandler) revokePasskey(w http.ResponseWriter, r *http.Request) {
	if !rest.Decode(w, r, maxEmptyBody, &struct{}{}) {
		return
	}
	if err := h.admin.RevokeMyPasskey(r.Context(), r.PathValue("id")); err != nil {
		h.fail(w, r, err)
		return
	}
	rest.OK(w, map[string]any{})
}

// fail maps the raw connect code of user or catalog. Its own table, not the shopper's: UNAUTHENTICATED here
// means the token or its session is no good (the app refreshes), not a wrong code. Catalog's refusals
// carry a reason (catalogReasons) that goes to the client as the error code. Anything unlisted, and a
// refused service token, is 503; the error text is never logged (it can carry what was sent).
func (h *StaffAdminHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ce *connect.Error
	if authn.Refused(err) || !errors.As(err, &ce) {
		h.unavailable(w, r, err)
		return
	}
	reason := ce.Meta().Get("Error-Reason")
	if r, known := catalogReasons[reason]; known && (ce.Code() == connect.CodeInvalidArgument || ce.Code() == connect.CodeAlreadyExists || ce.Code() == connect.CodeFailedPrecondition) {
		rest.Fail(w, r.status, reason, r.message)
		return
	}
	switch {
	case ce.Code() == connect.CodeInvalidArgument:
		rest.Fail(w, http.StatusBadRequest, "INVALID_REQUEST", "The request is not valid.")
	case ce.Code() == connect.CodeUnauthenticated:
		rest.Fail(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Sign in.")
	case ce.Code() == connect.CodePermissionDenied:
		rest.Fail(w, http.StatusForbidden, "FORBIDDEN", "Not allowed.")
	case ce.Code() == connect.CodeNotFound:
		rest.Fail(w, http.StatusNotFound, "NOT_FOUND", "Not found.")
	case ce.Code() == connect.CodeAlreadyExists:
		rest.Fail(w, http.StatusConflict, "ALREADY_EXISTS", "Already granted.")
	case ce.Code() == connect.CodeFailedPrecondition && reason == "ADMIN_LIMIT":
		rest.Fail(w, http.StatusConflict, "ADMIN_LIMIT", "There are already 5 admins.")
	case ce.Code() == connect.CodeFailedPrecondition && reason == "LAST_ADMIN":
		rest.Fail(w, http.StatusConflict, "LAST_ADMIN", "This is the last admin.")
	case ce.Code() == connect.CodeFailedPrecondition && reason == "LAST_PASSKEY":
		rest.Fail(w, http.StatusConflict, "LAST_PASSKEY", "This is your only passkey.")
	case ce.Code() == connect.CodeFailedPrecondition && reason == "STEP_UP_REQUIRED":
		rest.Fail(w, http.StatusForbidden, "STEP_UP_REQUIRED", "Confirm this with your passkey.")
	default:
		h.unavailable(w, r, err)
	}
}

func (h *StaffAdminHandler) unavailable(w http.ResponseWriter, r *http.Request, err error) {
	if !errors.Is(err, user.ErrUnavailable) && !errors.Is(err, model.ErrShed) { // shed by the breaker or the bulkhead: nothing new to say
		h.log.WarnContext(r.Context(), "upstream call failed", "code", connect.CodeOf(err).String())
	}
	rest.Fail(w, http.StatusServiceUnavailable, "UNAVAILABLE", "Try again in a moment.")
}
