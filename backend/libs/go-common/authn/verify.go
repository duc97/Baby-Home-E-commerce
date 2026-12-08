package authn

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/sync/singleflight"
)

// Result is what Verify found.
type Result int

// The outcomes of Verify.
const (
	NoToken     Result = iota // nothing was sent: an anonymous shopper
	Valid                     // signed by one of user's keys, not expired
	Expired                   // properly signed and otherwise right, but past its exp (plus leeway)
	Invalid                   // anything else: bad signature, algorithm, issuer, audience, shape
	Unavailable               // no usable key set has been fetched yet: nothing can be said about the token
)

const userLeeway = 30 * time.Second // clock skew between user and the gateways

// MaxUserTokenAge is how long after its issue a user access token can still be accepted. Once that
// much time has passed since an account's deletion, no token of it works any more.
const MaxUserTokenAge = AccessTTL + userLeeway

// VerifierConfig has defaults for everything but URL.
type VerifierConfig struct {
	URL        string        // user's JWKS endpoint
	Audience   string        // the audience a token must carry: PublicAudience by default, AdminAudience for staff tokens
	Client     *http.Client  // 5 s timeout by default
	Refresh    time.Duration // how often the key set is fetched again: 10 min
	MinRefetch time.Duration // least time between any two fetches, however many unknown kids arrive: 30 s
	RetryMin   time.Duration // first wait after a failed fetch, doubling up to 30 s: 1 s
	Logger     *slog.Logger
}

// Verifier checks shoppers' access tokens against the keys at user's JWKS URL. Verifying never
// calls the network except to refetch for an unknown kid (rate limited): the keys are in memory,
// loaded in the background. Until the first fetch succeeds every token is Unavailable (the gateway
// then treats the shopper as anonymous).
type Verifier struct {
	cfg  VerifierConfig
	mu   sync.RWMutex
	keys map[string]ed25519.PublicKey // kid -> key; replaced whole by each fetch
	last time.Time                    // start of the latest fetch attempt, failed or not
	sf   singleflight.Group
}

// NewVerifier starts fetching in the background and returns at once; it stops with ctx.
func NewVerifier(ctx context.Context, cfg VerifierConfig) *Verifier {
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 5 * time.Second}
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if cfg.Audience == "" {
		cfg.Audience = PublicAudience
	}
	cfg.Refresh = orDefault(cfg.Refresh, 10*time.Minute)
	cfg.MinRefetch = orDefault(cfg.MinRefetch, 30*time.Second)
	cfg.RetryMin = orDefault(cfg.RetryMin, time.Second)
	v := &Verifier{cfg: cfg}
	go v.run(ctx)
	return v
}

func orDefault(d, def time.Duration) time.Duration {
	if d == 0 {
		return def
	}
	return d
}

func (v *Verifier) run(ctx context.Context) {
	retry, wait := v.cfg.RetryMin, time.Duration(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if err := v.fetch(ctx); err != nil {
			v.cfg.Logger.WarnContext(ctx, "jwks fetch failed", "error", err, "retry_in", retry.String())
			wait, retry = retry, min(retry*2, 30*time.Second)
			continue
		}
		wait, retry = v.cfg.Refresh, v.cfg.RetryMin
	}
}

// fetch replaces the key set with the usable keys of the document (kty OKP, crv Ed25519, a kid
// and a 32-byte x; the rest are ignored). A document with none keeps the old set.
func (v *Verifier) fetch(ctx context.Context) error {
	v.mu.Lock()
	v.last = time.Now()
	v.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.cfg.URL, nil)
	if err != nil {
		return err
	}
	resp, err := v.cfg.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("jwks: %s", resp.Status)
	}
	var doc struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&doc); err != nil {
		return fmt.Errorf("jwks: %w", err)
	}
	keys := map[string]ed25519.PublicKey{}
	for _, k := range doc.Keys {
		x, err := b64.DecodeString(k.X)
		if k.Kty == "OKP" && k.Crv == "Ed25519" && k.Kid != "" && err == nil && len(x) == ed25519.PublicKeySize {
			keys[k.Kid] = x
		}
	}
	if len(keys) == 0 {
		return errors.New("jwks: no usable Ed25519 key")
	}
	v.mu.Lock()
	v.keys = keys
	v.mu.Unlock()
	return nil
}

// key returns the key for kid, and whether any key is loaded at all.
func (v *Verifier) key(kid string) (k ed25519.PublicKey, found, loaded bool) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	k, found = v.keys[kid]
	return k, found, len(v.keys) > 0
}

// refetch fetches the key set unless a fetch started less than MinRefetch ago. Concurrent callers
// share one fetch, so a flood of tokens with an unknown kid costs user at most one request per
// MinRefetch.
func (v *Verifier) refetch(ctx context.Context) {
	_, _, _ = v.sf.Do("jwks", func() (any, error) {
		v.mu.RLock()
		recent := time.Since(v.last) < v.cfg.MinRefetch
		v.mu.RUnlock()
		if !recent {
			if err := v.fetch(context.WithoutCancel(ctx)); err != nil {
				v.cfg.Logger.WarnContext(ctx, "jwks refetch failed", "error", err)
			}
		}
		return nil, nil
	})
}

// Verify checks a token against cfg.Audience and returns the user id and session id (sid, empty for a token issued
// before sid existed) it carries when Valid. The algorithm is pinned to
// EdDSA before any key is looked up, so neither "none" nor an HMAC token keyed with the public
// key gets that far.
func (v *Verifier) Verify(ctx context.Context, raw string) (userID, sid string, r Result) {
	c, r := v.VerifyStaff(ctx, raw)
	return c.UserID, c.SID, r
}

// Claims is what a verified access token says. Roles are in staff tokens only.
type Claims struct {
	UserID, SID string
	Roles       []string
}

// VerifyStaff is Verify returning every claim, for the callee that decides by the roles in the token.
func (v *Verifier) VerifyStaff(ctx context.Context, raw string) (Claims, Result) {
	if raw == "" {
		return Claims{}, NoToken
	}
	if _, _, loaded := v.key(""); !loaded {
		return Claims{}, Unavailable
	}
	return parseAccess(raw, v.cfg.Audience, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		k, found, _ := v.key(kid)
		if !found && kid != "" { // a key user has just started signing with, or junk
			v.refetch(ctx)
			k, found, _ = v.key(kid)
		}
		if !found {
			return nil, errors.New("unknown kid")
		}
		return k, nil
	})
}

// parseAccess applies the rules every access token check shares (the gateway's Verifier and the
// issuer's own Verify): EdDSA only, user as issuer, the audience aud, an exp.
func parseAccess(raw, aud string, keyFn jwt.Keyfunc) (Claims, Result) {
	var claims sessionClaims
	_, err := jwt.ParseWithClaims(raw, &claims, keyFn, jwt.WithValidMethods([]string{"EdDSA"}),
		jwt.WithIssuer(UserIssuer), jwt.WithAudience(aud), jwt.WithExpirationRequired(), jwt.WithLeeway(userLeeway))
	switch {
	case err == nil && claims.Subject != "":
		return Claims{claims.Subject, claims.SID, claims.Roles}, Valid
	case errors.Is(err, jwt.ErrTokenExpired) && !errors.Is(err, jwt.ErrTokenInvalidIssuer) && !errors.Is(err, jwt.ErrTokenInvalidAudience):
		return Claims{}, Expired // the signature was checked first: only a token user signed gets here
	}
	return Claims{}, Invalid
}
