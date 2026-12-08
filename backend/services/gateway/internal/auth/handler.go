// Package auth serves the REST authentication endpoints (docs/backend-plan.md §3.1): OTP request
// and verify, refresh and logout (B4.3). They are POST with a small JSON body, answer in the project's envelope
// {success, data, error, meta}, and never echo what the client sent. A successful verify sets the access and refresh cookies.
//
// There is no rate limit here: the limits (per phone, per IP, system-wide budget, wrong codes)
// live in the user service, which owns the counters and fails closed; Envoy's per-IP limit comes
// with B9.3.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/csrf"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/ratelimit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

// maxRequestBody leaves room for a captcha token (up to 2 KiB at Cloudflare); maxVerifyBody is
// plenty for a request id, a phone and 6 digits.
const (
	maxRequestBody = 4 << 10
	maxVerifyBody  = 1 << 10
)

// OTP is the user service as this package needs it (user.Client).
type OTP interface {
	RequestOtp(ctx context.Context, mode, phone, password, ip, captchaToken string) (requestID string, err error)
	VerifyOtp(ctx context.Context, mode, requestID, phone, code, termsVersion, fullName, password string) (user.SignIn, error)
	ResetPassword(ctx context.Context, requestID, phone, code, newPassword string) error
}

// Sessions is the refresh token side of the user service (user.Client).
type Sessions interface {
	RefreshSession(ctx context.Context, refreshToken string) (accessToken, next string, expires time.Time, err error)
	RevokeSession(ctx context.Context, refreshToken string) error
}

// Handler serves the auth routes. secrets are the edge secrets that vouch for CF-Connecting-IP.
type Handler struct {
	otp      OTP
	sessions Sessions
	secrets  [][]byte
	csrf     csrf.Keys
	log      *slog.Logger
}

// New returns the handler.
func New(otp OTP, sessions Sessions, secrets [][]byte, keys csrf.Keys, logger *slog.Logger) *Handler {
	return &Handler{otp: otp, sessions: sessions, secrets: secrets, csrf: keys, log: logging.Component(logger, "auth")}
}

// Register adds the routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/otp/request", h.request)
	mux.HandleFunc("POST /api/v1/auth/otp/verify", h.verify)
	mux.HandleFunc("POST /api/v1/auth/refresh", h.refresh)
	mux.HandleFunc("POST /api/v1/auth/logout", h.logout)
}

type envelope struct {
	Success bool      `json:"success"`
	Data    any       `json:"data"`
	Error   *apiError `json:"error"`
	Meta    any       `json:"meta"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func write(w http.ResponseWriter, status int, body envelope) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func ok(w http.ResponseWriter, data any) {
	write(w, http.StatusOK, envelope{Success: true, Data: data})
}

func fail(w http.ResponseWriter, status int, code, message string) {
	write(w, status, envelope{Error: &apiError{Code: code, Message: message}})
}

type requestBody struct {
	Phone        string `json:"phone"`
	CaptchaToken string `json:"captchaToken"`
	// Mode is "login", "signup" or "reset": required, so a client that does not know the difference fails loudly.
	Mode string `json:"mode"`
	// Password is the login's, checked by user before any code is sent. Its key is redacted in logs.
	Password string `json:"password"`
}

type verifyBody struct {
	RequestID string `json:"requestId"`
	Phone     string `json:"phone"`
	OTP       string `json:"otp"` // not "code": the access log redacts a key named otp
	// TermsVersion is the terms text the shopper was shown and accepted by signing in: required at
	// every verify, a new account's first consent and the re-acceptance of an old one.
	TermsVersion string `json:"termsVersion"`
	Mode         string `json:"mode"` // as in requestBody
	// FullName and Password are a sign-up's; for "reset" Password is the new one.
	FullName string `json:"fullName"`
	Password string `json:"password"`
}

func (h *Handler) request(w http.ResponseWriter, r *http.Request) {
	var b requestBody
	if !decode(w, r, maxRequestBody, &b) {
		return
	}
	addr, err := ratelimit.ClientAddr(r, h.secrets)
	if err != nil {
		h.log.ErrorContext(r.Context(), "no client address", "error", err)
		fail(w, http.StatusInternalServerError, "INTERNAL", "Something went wrong.")
		return
	}
	if !user.ValidMode(b.Mode) {
		fail(w, http.StatusBadRequest, "INVALID_REQUEST", "The request is not valid.")
		return
	}
	id, err := h.otp.RequestOtp(r.Context(), b.Mode, b.Phone, b.Password, addr.String(), b.CaptchaToken)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	ok(w, map[string]string{"requestId": id})
}

func (h *Handler) verify(w http.ResponseWriter, r *http.Request) {
	var b verifyBody
	if !sameOrigin(w, r) || !decode(w, r, maxVerifyBody, &b) {
		return
	}
	if !user.ValidMode(b.Mode) || (b.Mode != "reset" && strings.TrimSpace(b.TermsVersion) == "") { // user says whether the version is the current one; a missing one is the client's bug
		fail(w, http.StatusBadRequest, "INVALID_REQUEST", "The request is not valid.")
		return
	}
	if b.Mode == "reset" { // a new password signs nobody in: the shopper logs in with it (and a code) next
		if err := h.otp.ResetPassword(r.Context(), b.RequestID, b.Phone, b.OTP, b.Password); err != nil {
			h.fail(w, r, err)
			return
		}
		ok(w, map[string]bool{"reset": true})
		return
	}
	in, err := h.otp.VerifyOtp(r.Context(), b.Mode, b.RequestID, b.Phone, b.OTP, b.TermsVersion, b.FullName, b.Password)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	// Tokens travel in cookies only, never in the body: page scripts (and so an XSS) cannot read them.
	// Mobile clients (Bearer, refresh by body) are not served yet.
	h.setSession(w, r, in.AccessToken, in.RefreshToken, in.RefreshExpires)
	ok(w, map[string]any{"userId": in.UserID, "isNew": in.IsNew})
}

// RefreshCookieName is the refresh cookie. __Secure- (not __Host-, which would force Path=/) lets
// it keep Path=/api/v1/auth, so the browser sends it to the auth endpoints and nowhere else.
const (
	RefreshCookieName = "__Secure-refresh"
	refreshCookiePath = "/api/v1/auth"
	maxEmptyBody      = 64
)

// setSession sets the access, refresh and CSRF cookies. The CSRF token is bound to the sid in the
// access token user has just signed (read without verifying: it came from user over the service
// channel); the cookie is readable by scripts on purpose, they send its value back in X-CSRF-Token.
func (h *Handler) setSession(w http.ResponseWriter, r *http.Request, access, refresh string, refreshExpires time.Time) {
	life := max(1, int(time.Until(refreshExpires).Seconds()))
	http.SetCookie(w, &http.Cookie{
		Name: session.CookieName, Value: access, Path: "/", MaxAge: int(authn.AccessTTL.Seconds()),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name: RefreshCookieName, Value: refresh, Path: refreshCookiePath, MaxAge: life,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
	sid := authn.SessionID(access)
	token, err := h.csrf.Issue(sid)
	if sid == "" || err != nil { // no cookie: mutations answer CSRF until the next refresh, nothing else breaks
		h.log.ErrorContext(r.Context(), "no csrf token issued", "error", err, "has_sid", sid != "")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: csrf.CookieName, Value: token, Path: "/", MaxAge: life, Secure: true, SameSite: http.SameSiteLaxMode}) // #nosec G124 -- not HttpOnly on purpose: scripts echo it in X-CSRF-Token
}

// clearSession expires the three cookies with the attributes they were set with: a browser matches
// a cookie to delete by name, domain and path.
func clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: session.CookieName, Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	http.SetCookie(w, &http.Cookie{Name: RefreshCookieName, Path: refreshCookiePath, MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	http.SetCookie(w, &http.Cookie{Name: csrf.CookieName, Path: "/", MaxAge: -1, Secure: true, SameSite: http.SameSiteLaxMode}) // #nosec G124 -- same attributes as when it was set
}

// sameOrigin answers 403 itself when a browser says the call is not same-origin. A client that
// sends no Sec-Fetch-Site passes. Defence in depth for verify (login CSRF: a forged sign-in would
// put the attacker's session in the victim's browser); refresh and logout rely on it, since they
// take no CSRF token: the access token that would carry the sid may be the very thing that expired.
// There is no Origin check: Sec-Fetch-Site covers current browsers, and the origins to allow
// behind Envoy are fragile to configure.
func sameOrigin(w http.ResponseWriter, r *http.Request) bool {
	return fetchSite(w, r, false)
}

// fetchSite is sameOrigin; strict also refuses a request that sends no Sec-Fetch-Site (staff-api:
// only a current browser, on the admin app's own origin, may call it).
func fetchSite(w http.ResponseWriter, r *http.Request, strict bool) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "same-origin" && (strict || site != "") {
		fail(w, http.StatusForbidden, "FORBIDDEN", "Not allowed from here.")
		return false
	}
	return true
}

// sessionRequest checks what refresh and logout share: same-origin, and a JSON body of exactly `{}`.
func sessionRequest(w http.ResponseWriter, r *http.Request) bool {
	return sameOrigin(w, r) && decode(w, r, maxEmptyBody, &struct{}{})
}

// refresh rotates the session. Only user's definitive "invalid" clears the cookies: while user
// is down or slow the shopper keeps a refresh token that may well still work.
func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	if !sessionRequest(w, r) {
		return
	}
	c, err := r.Cookie(RefreshCookieName)
	if err != nil || c.Value == "" {
		fail(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Sign in again.")
		return
	}
	access, next, expires, err := h.sessions.RefreshSession(r.Context(), c.Value)
	if errors.Is(err, user.ErrInvalidSession) {
		clearSession(w)
		fail(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Sign in again.")
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.setSession(w, r, access, next, expires)
	ok(w, map[string]any{})
}

// logout revokes the session and clears the cookies. A token user does not know is still a
// success; when user cannot be reached the revoke did not happen, so it says so and keeps the
// cookies for the client to try again.
func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if !sessionRequest(w, r) {
		return
	}
	if c, err := r.Cookie(RefreshCookieName); err == nil && c.Value != "" {
		if err := h.sessions.RevokeSession(r.Context(), c.Value); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	clearSession(w)
	ok(w, map[string]any{})
}

// decode reads one JSON object of at most limit bytes into v, or answers 415, 413 or 400 itself.
func decode(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	if !isJSON(w, r) {
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil { // nothing may follow the object
		if _, e := dec.Token(); !errors.Is(e, io.EOF) {
			err = errors.New("trailing data")
			if e != nil {
				err = e
			}
		}
	}
	return bodyOK(w, err)
}

// isJSON answers 415 unless the request says it is application/json.
func isJSON(w http.ResponseWriter, r *http.Request) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Send application/json.")
		return false
	}
	return true
}

// bodyOK is true when reading the body went well; else it answers 413 or 400 itself.
func bodyOK(w http.ResponseWriter, err error) bool {
	var tooLarge *http.MaxBytesError
	switch {
	case err == nil:
		return true
	case errors.As(err, &tooLarge):
		fail(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "The request is too large.")
	default:
		fail(w, http.StatusBadRequest, "INVALID_REQUEST", "The request is not valid.")
	}
	return false
}

// fail turns user's answer into one status, one code and one fixed message. Nothing the client
// sent is repeated, and an error user did not mean to give is logged, not shown.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var limited user.RateLimited
	switch {
	case errors.As(err, &limited):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(limited.After.Seconds()))))
		fail(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts. Try again later.")
	case errors.Is(err, user.ErrInvalid):
		fail(w, http.StatusBadRequest, "INVALID_REQUEST", "The request is not valid.")
	case errors.Is(err, user.ErrPolicyOutdated):
		fail(w, http.StatusBadRequest, "POLICY_OUTDATED", "The terms have changed. Reload and accept the new ones.")
	case errors.Is(err, user.ErrInvalidCredentials):
		fail(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "The phone number or the password is not right.")
	case errors.Is(err, user.ErrWeakPassword):
		fail(w, http.StatusBadRequest, "WEAK_PASSWORD", "The password must have 10 to 128 characters.")
	case errors.Is(err, user.ErrAccountNotFound):
		fail(w, http.StatusNotFound, "ACCOUNT_NOT_FOUND", "There is no account for this phone. Sign up first.")
	case errors.Is(err, user.ErrAccountExists):
		fail(w, http.StatusConflict, "ACCOUNT_EXISTS", "This phone already has an account. Log in instead.")
	case errors.Is(err, user.ErrCaptcha):
		fail(w, http.StatusForbidden, "CAPTCHA_FAILED", "The captcha check failed.")
	case errors.Is(err, user.ErrWrongCode):
		fail(w, http.StatusBadRequest, "INVALID_OTP", "The code is wrong.")
	case errors.Is(err, user.ErrExpired):
		fail(w, http.StatusGone, "OTP_EXPIRED", "The code has expired. Ask for a new one.")
	case errors.Is(err, user.ErrLocked):
		fail(w, http.StatusForbidden, "ACCOUNT_LOCKED", "This account is locked.")
	case errors.Is(err, user.ErrTryLater):
		fail(w, http.StatusServiceUnavailable, "TRY_LATER", "We could not send the code. Try again in a moment.")
	case errors.Is(err, context.Canceled):
		fail(w, 499, "CLIENT_CLOSED", "The request was cancelled.")
	default:
		if err != user.ErrUnavailable { // shed by the breaker or the bulkhead: nothing new to say
			h.log.WarnContext(r.Context(), "user call failed", "error", err)
		}
		fail(w, http.StatusServiceUnavailable, "UNAVAILABLE", "Try again in a moment.")
	}
}
