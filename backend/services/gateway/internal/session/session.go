// Package session tells who is calling the gateway's /api/graphql: it reads the shopper's access
// token, has go-common/authn check it, and puts the answer in the request context for the
// resolvers (docs/backend-steps.html B4.2).
//
// The token comes from the Authorization header (mobile apps) or the __Host-access cookie (web).
// When both are present the header wins, and the request then counts as not cookie-authenticated:
// a cross-site form can make a browser send the cookie but never set a header, so the cookie is
// the only way a forged request can carry an identity, and the CSRF guard keys on that.
package session

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/csrf"
)

// CookieName is the access cookie. The __Host- prefix makes browsers refuse it unless it is
// Secure, has Path=/ and no Domain, and stops a subdomain from setting it.
const CookieName = "__Host-access"

// Identity is who the request is. The zero value is an anonymous shopper.
type Identity struct {
	UserID      string // empty when anonymous
	Token       string // the raw access token, set only when authn.Verify found it Valid: what the user client forwards (X-User-Token)
	Unavailable bool   // no key set loaded yet, so the token could not be checked: anonymous, and viewer says UNAVAILABLE
	Expired     bool   // sent a token that was right but past its exp: anonymous, but the client should refresh
	ViaCookie   bool   // the token came from the cookie, not the Authorization header
	CSRFValid   bool   // cookie-authenticated and csrf.Keys.Check passed for the token's session (B4.4)
}

type ctxKey struct{}

// With returns ctx carrying id.
func With(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// From returns the identity in ctx; anonymous if none.
func From(ctx context.Context) Identity {
	id, _ := ctx.Value(ctxKey{}).(Identity)
	return id
}

// Verifier is authn.Verifier as this package needs it.
type Verifier interface {
	Verify(ctx context.Context, token string) (userID, sid string, r authn.Result)
}

const refused = `{"errors":[{"message":"unauthenticated","extensions":{"code":"UNAUTHENTICATED"}}]}`

// Middleware sets the Identity. No token is anonymous. A token that is not valid (bad signature,
// algorithm, issuer, audience, shape): from the Authorization header it refuses the whole request
// with 401 and no detail, since an API client must see it; from the cookie it is anonymous and the
// cookie is cleared, since a browser cannot fix or drop an HttpOnly cookie and one bad cookie must
// not lock a shopper out of the public site for 15 minutes. An expired token is anonymous with
// Expired set (protected fields say TOKEN_EXPIRED). While no keys are loaded (user was down when the
// gateway started) every token is anonymous with Unavailable set, and a throttled WARN is logged.
func Middleware(v Verifier, keys csrf.Keys, logger *slog.Logger) func(http.Handler) http.Handler {
	var lastWarn atomic.Int64 // unix seconds
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, viaCookie, ok := tokenOf(r)
			if !ok {
				refuse(w)
				return
			}
			userID, sid, res := v.Verify(r.Context(), token)
			id := Identity{ViaCookie: viaCookie}
			switch res {
			case authn.Valid:
				id.UserID, id.Token = userID, token
				id.CSRFValid = viaCookie && keys.Check(r, sid) // a token without sid (issued before B4.4) stays valid but cannot pass
			case authn.Expired:
				id.Expired = true
			case authn.Unavailable:
				id.Unavailable = true
				if now := time.Now().Unix(); now-lastWarn.Load() >= 10 && lastWarn.Swap(now) != now {
					logger.WarnContext(r.Context(), "access tokens cannot be checked: no JWKS loaded yet")
				}
			case authn.Invalid:
				if !viaCookie {
					refuse(w)
					return
				}
				http.SetCookie(w, &http.Cookie{Name: CookieName, Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
				id.ViaCookie = false // anonymous now
			}
			// gqlgen answers 200 to an operation the middleware refused; RefuseCSRF turns that into 403.
			rw := &statusWriter{ResponseWriter: w}
			next.ServeHTTP(rw, r.WithContext(context.WithValue(With(r.Context(), id), refusedKey{}, &rw.refused)))
		})
	}
}

// tokenOf returns the token, and false for an Authorization header that is not "Bearer <token>".
func tokenOf(r *http.Request) (token string, viaCookie, ok bool) {
	if h := r.Header.Get("Authorization"); h != "" {
		scheme, tok, found := strings.Cut(h, " ")
		return strings.TrimSpace(tok), false, found && strings.EqualFold(scheme, "Bearer") && strings.TrimSpace(tok) != ""
	}
	if c, err := r.Cookie(CookieName); err == nil {
		return c.Value, true, true
	}
	return "", false, true
}

func refuse(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(refused))
}

type refusedKey struct{}

// RefuseCSRF makes the response to this request a 403, whatever status the handler would send.
func RefuseCSRF(ctx context.Context) {
	if p, ok := ctx.Value(refusedKey{}).(*atomic.Bool); ok {
		p.Store(true)
	}
}

// statusWriter sends 403 as the status of the first write when RefuseCSRF was called.
type statusWriter struct {
	http.ResponseWriter
	refused atomic.Bool
	wrote   bool
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.wrote {
		w.wrote = true
		if w.refused.Load() {
			code = http.StatusForbidden
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
