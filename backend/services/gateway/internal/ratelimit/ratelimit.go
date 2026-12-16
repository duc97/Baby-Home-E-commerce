// Package ratelimit is the gateway's business-aware rate limit (docs/backend-plan.html §6.2): a
// bucket per root field and client, shared by every gateway through the cache. The coarse
// per-IP limit is Envoy's (B9.3) and is not repeated here.
package ratelimit

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/99designs/gqlgen/graphql"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/trusted"
)

// Limit lets one client make Burst requests at once, then one per Every.
type Limit struct {
	Every time.Duration
	Burst int
}

// Estimates until real traffic is measured (B11.1). Reads are loose: a mobile carrier puts many
// shoppers behind one IP (CGNAT).
var (
	limits = map[string]Limit{
		"products":      {Every: 50 * time.Millisecond, Burst: 100},
		"product":       {Every: 50 * time.Millisecond, Burst: 100},
		"categories":    {Every: 50 * time.Millisecond, Burst: 100},
		"article":       {Every: 50 * time.Millisecond, Burst: 100},
		"articles":      {Every: 50 * time.Millisecond, Burst: 100},
		"ratingSummary": {Every: 50 * time.Millisecond, Burst: 100}, // the home page asks on every render; it had fallen into "unlisted"
		// From the token alone, unless the query selects a profile field: then one call to user (a few
		// indexed reads). Not tight, since the page header asks on every navigation.
		"viewer": {Every: 50 * time.Millisecond, Burst: 100},
		// Reference lists for the address form: one cheap indexed read each, and a form asks for a few.
		"provinces": {Every: 50 * time.Millisecond, Burst: 100},
		"wards":     {Every: 50 * time.Millisecond, Burst: 100},
		// Writes are a transaction on user and a person makes a few edits a minute: one request a
		// second sustained, ten at once. Per REQUEST, not per write: a document with several mutations
		// costs one token (TestNoRegisteredDocumentHoldsMoreThanOneMutation keeps the registered ones to one). The caller is the client address, so a CGNAT may need more (B11).
		"addChild": mutation, "updateChild": mutation, "removeChild": mutation,
		"addAddress": mutation, "updateAddress": mutation, "removeAddress": mutation, "setDefaultAddress": mutation,
		"updateNotificationPreferences": mutation, "setConsent": mutation,
		// A transaction on cart plus a catalog read; a shopper taps +/- a few times a second at most.
		"addToCart": mutation, "setCartItemQty": mutation, "removeCartItem": mutation, "mergeCart": mutation, "addToWishlist": mutation, "removeFromWishlist": mutation,
		// A saga over three services and a stock hold: a person places an order now and then, and a bot that held stock
		// would be hurting every other shopper. One a second sustained is already generous.
		"createOrder": mutation, "createReview": mutation,
		// Sends an SMS the shop pays for (the per-phone, hourly and system-wide limits are user's): a few at once, then one per 20 s.
		"requestAccountDeletionOtp": {Every: 20 * time.Second, Burst: 3},
		// Each code allows five tries (user's), so this is only a second fence against a flood.
		"deleteAccount": {Every: 5 * time.Second, Burst: 5},
		// The dearest read (a trigram scan: 17-173 ms on 50k products, up to ~400 ms if the planner seq-scans)
		// and the one a bot can enumerate with: 5 per second sustained is plenty for someone typing and submitting.
		"search": {Every: 200 * time.Millisecond, Burst: 30},
	}
	mutation = Limit{Every: time.Second, Burst: 10}
	unlisted = Limit{Every: 500 * time.Millisecond, Burst: 20} // a new field is tight until it is listed
	unknown  = Limit{Every: time.Second, Burst: 10}            // an unregistered hash, or none outside dev
)

const (
	callTimeout = 50 * time.Millisecond // on top of the cache's own timeouts
	skipFor     = time.Second
	warnEvery   = 10 * time.Second
	refused     = `{"errors":[{"message":"too many requests","extensions":{"code":"RATE_LIMITED"}}]}`
)

//go:embed gcra.lua
var gcraSrc string

var gcra = cache.NewScript(gcraSrc)

// Limiter counts requests in the cache. It fails open: with the cache down every request goes
// through.
type Limiter struct {
	cache     *cache.Client
	fields    func(hash string) ([]string, bool) // trusted.Documents.Fields
	secrets   [][]byte
	logger    *slog.Logger
	skipUntil atomic.Int64    // unix ns
	lastWarn  atomic.Int64    // unix ns
	tun       func() Tunables // nil: Defaults
}

// New builds a Limiter. fields names the root fields of a registered document; secrets are
// the values of EdgeSecretHeader to trust.
func New(c *cache.Client, fields func(hash string) ([]string, bool), secrets [][]byte, logger *slog.Logger) *Limiter {
	return &Limiter{cache: c, fields: fields, secrets: secrets, logger: logger}
}

// Handler answers 429 with Retry-After once the client spends its bucket; otherwise it calls
// next with the body as it came. It reads the body to find the document's hash, so it must sit
// inside the body size limit.
func (l *Limiter) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		// gqlgen sees the same bytes, and the same error (body too large) after them.
		r.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(body), errReader{err}), r.Body}

		bucket, limit, ok := l.price(body)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		if wait := l.spend(r.Context(), "gateway:rl:"+bucket+":"+clientIP(r, l.secrets), limit); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, refused)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// spend takes one token of key; it returns how long to wait when there was none, and 0 to let the
// request go: also when the cache is down or was a moment ago (fail open).
func (l *Limiter) spend(ctx context.Context, key string, limit Limit) time.Duration {
	if time.Now().UnixNano() < l.skipUntil.Load() { // the cache just failed: do not wait on it again
		return 0
	}
	wait, err := l.allow(ctx, key, limit)
	if err != nil {
		if ctx.Err() == nil { // not the client hanging up
			l.down(ctx, err)
		}
		return 0
	}
	return wait
}

// ExportLimit is what GET /api/v1/me/export allows one user: 3 at once, then one every 20 minutes
// (about 3 an hour). It fails open like the rest, so it is a fence against a script, not the
// protection of the data: that is the live session user checks.
var ExportLimit = Limit{Every: 20 * time.Minute, Burst: 3}

// AllowExport spends a token of the user's export bucket and returns how long to wait, 0 to go ahead.
func (l *Limiter) AllowExport(ctx context.Context, userID string) time.Duration {
	return l.spend(ctx, "gateway:rl:export:"+userID, ExportLimit)
}

// AdminAuthLimit is what one address may do at staff sign-in: ten begin calls at once, then one
// every 6 s (10 a minute), shared by login/begin and register/begin.
var AdminAuthLimit = Limit{Every: 6 * time.Second, Burst: 10}

// AllowAdminAuth spends a token of the caller's staff sign-in bucket and returns how long to wait,
// 0 to go ahead. Behind Envoy the address counts only with the edge secret (B9): without it every
// request is Envoy's, one bucket for everyone.
func (l *Limiter) AllowAdminAuth(r *http.Request) time.Duration {
	return l.spend(r.Context(), "gateway:rl:admin-auth:"+clientIP(r, l.secrets), AdminAuthLimit)
}

// Staff reads and PII reveals per admin session (docs/admin-security-plan.html P2b): a script in a hijacked tab cannot page
// through everything. 300 reads in 10 minutes (one every 2 s, burst 300), 50 reveals an hour.
var (
	StaffReadLimit   = Limit{Every: 2 * time.Second, Burst: 300}
	StaffRevealLimit = Limit{Every: 72 * time.Second, Burst: 50}
	StaffWriteLimit  = Limit{Every: time.Second, Burst: 60}     // 60 writes a minute
	StaffStepUpLimit = Limit{Every: 6 * time.Second, Burst: 10} // 10 passkey signatures a minute
)

// AllowStaffRead spends a token of the session's read bucket and returns how long to wait, 0 to go ahead.
func (l *Limiter) AllowStaffRead(sid string) time.Duration {
	return l.spend(context.Background(), "gateway:rl:staff-read:"+sid, StaffReadLimit)
}

// AllowStaffReveal spends a token of the session's reveal bucket and returns how long to wait, 0 to go ahead.
func (l *Limiter) AllowStaffReveal(sid string) time.Duration {
	return l.spend(context.Background(), "gateway:rl:staff-reveal:"+sid, StaffRevealLimit)
}

// AllowStaffWrite spends a token of the session's write bucket and returns how long to wait, 0 to go ahead.
func (l *Limiter) AllowStaffWrite(sid string) time.Duration {
	return l.spend(context.Background(), "gateway:rl:staff-write:"+sid, StaffWriteLimit)
}

// AllowStaffStepUp spends a token of the session's step-up bucket and returns how long to wait, 0 to go ahead.
func (l *Limiter) AllowStaffStepUp(sid string) time.Duration {
	return l.spend(context.Background(), "gateway:rl:staff-stepup:"+sid, StaffStepUpLimit)
}

// CSPReportLimit is what one address may send as CSP violation reports: 20 at once, then one a second.
var CSPReportLimit = Limit{Every: time.Second, Burst: 20}

// AllowCSPReport spends a token of the caller's report bucket and returns how long to wait, 0 to go ahead.
func (l *Limiter) AllowCSPReport(r *http.Request) time.Duration {
	return l.spend(r.Context(), "gateway:rl:csp-report:"+clientIP(r, l.secrets), CSPReportLimit)
}

// price picks the bucket for a request: its strictest root field. A body that does not decode
// has no hash, which outside dev prices as an unknown document; gqlgen refuses it after.
func (l *Limiter) price(body []byte) (bucket string, limit Limit, ok bool) {
	var p graphql.RawParams // decoded as gqlgen's POST transport does: same type, first value only
	_ = json.NewDecoder(bytes.NewReader(body)).Decode(&p)
	hash := trusted.Hash(p.Extensions)
	fields, registered := l.fields(hash)
	t := l.tunables()
	switch {
	case !registered:
		return "unknown", t.Unknown, true
	case hash == "": // a query sent as text in dev: nothing to price
		return "", Limit{}, false
	}
	bucket, limit = "unlisted", t.Unlisted // a document of __typename alone
	for i, f := range fields {
		lim, listed := t.Fields[f]
		if !listed {
			lim = t.Unlisted
		}
		if i == 0 || lim.Every > limit.Every || lim.Every == limit.Every && lim.Burst < limit.Burst {
			bucket, limit = f, lim
		}
	}
	return bucket, limit, true
}

// allow spends one token and returns how long to wait if there was none.
func (l *Limiter) allow(ctx context.Context, key string, limit Limit) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	every := limit.Every.Milliseconds()
	wait, err := l.cache.Int(ctx, gcra, []string{key}, every, int64(limit.Burst)*every)
	return time.Duration(wait) * time.Millisecond, err
}

// down skips the cache for skipFor, so a hung cache costs one callTimeout per skipFor rather
// than per request, and warns at most once per warnEvery.
func (l *Limiter) down(ctx context.Context, err error) {
	now := time.Now().UnixNano()
	l.skipUntil.Store(now + int64(skipFor))
	if last := l.lastWarn.Load(); now-last >= int64(warnEvery) && l.lastWarn.CompareAndSwap(last, now) {
		l.logger.WarnContext(ctx, "rate limit: cache unreachable, letting requests through", "error", err)
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) {
	if e.err == nil {
		return 0, io.EOF
	}
	return 0, e.err
}
