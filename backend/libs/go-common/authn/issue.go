package authn

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// What a shopper's access token says; the verifier requires exactly these.
const (
	UserIssuer     = "user"
	PublicAudience = "public"
	AccessTTL      = 15 * time.Minute
	// Staff tokens (B4.6b): another audience and key set, so neither kind verifies as the other, and a
	// short life because a revoked role is only noticed at the next refresh.
	AdminAudience = "admin"
	AdminTTL      = 5 * time.Minute
)

// sessionClaims is the registered claims plus sid. A token issued before sid existed has none and
// is still valid; it just cannot pass CSRF.
type sessionClaims struct {
	jwt.RegisteredClaims
	SID   string   `json:"sid,omitempty"`
	Roles []string `json:"roles,omitempty"` // staff tokens only
}

// SessionID returns the sid of a token without checking its signature. Only for a token the caller
// has just received from the user service over the authenticated channel; anything from a client
// goes through Verifier.Verify.
func SessionID(token string) string {
	var c sessionClaims
	_, _, _ = jwt.NewParser().ParseUnverified(token, &c)
	return c.SID
}

// UserTokenHeader carries the shopper's verified access token from the gateway to user, which
// checks it again with its own keys (Issuer.Verify): a callee never takes the caller's word for who the shopper is.
const UserTokenHeader = "X-User-Token" // #nosec G101 -- the name of a header, not a credential

// StaffTokenHeader carries the admin's verified access token (audience admin) from the gateway to
// user for the staff management calls. user checks it with the admin issuer, into a context key of its
// own: it is never the shopper's identity, and the shopper's token is never accepted in its place.
const StaffTokenHeader = "X-Staff-Token" // #nosec G101 -- the name of a header, not a credential

// Issuer signs access tokens with the first key and publishes every key, so a key being rotated
// in can be fetched by the gateways before it signs anything.
type Issuer struct {
	aud  string
	ttl  time.Duration
	keys []ed25519.PrivateKey
	kids []string
	jwks []byte
}

// NewIssuer reads the keys from seeds (ParseSeeds) and issues shoppers' tokens.
func NewIssuer(seeds string) (*Issuer, error) { return newIssuer(seeds, PublicAudience, AccessTTL) }

// NewAdminIssuer is NewIssuer for staff: the admin audience and AdminTTL. Give it its own key set.
func NewAdminIssuer(seeds string) (*Issuer, error) { return newIssuer(seeds, AdminAudience, AdminTTL) }

func newIssuer(seeds, aud string, ttl time.Duration) (*Issuer, error) {
	keys, err := ParseSeeds(seeds)
	if err != nil {
		return nil, err
	}
	i := &Issuer{aud: aud, ttl: ttl, keys: keys}
	set := make([]jwk, len(keys))
	for n, k := range keys {
		pub := k.Public().(ed25519.PublicKey)
		kid := keyID(pub)
		i.kids = append(i.kids, kid)
		set[n] = jwk{Kty: "OKP", Crv: "Ed25519", X: b64.EncodeToString(pub), Kid: kid, Use: "sig", Alg: "EdDSA"}
	}
	i.jwks, err = json.Marshal(map[string][]jwk{"keys": set})
	return i, err
}

// Issue signs an access token for userID in the session (refresh family) sid, valid for the issuer's
// TTL from now. The gateway binds the CSRF token to sid (B4.4).
func (i *Issuer) Issue(userID, sid string) (string, error) { return i.IssueAt(userID, sid, time.Now()) }

// IssueRoles is Issue with the staff roles the token carries.
func (i *Issuer) IssueRoles(userID, sid string, roles []string) (token string, expires time.Time, err error) {
	now := time.Now()
	token, err = i.issue(userID, sid, roles, now)
	return token, now.Add(i.ttl), err
}

// IssueAt is Issue with the issue time given, for tests.
func (i *Issuer) IssueAt(userID, sid string, now time.Time) (string, error) {
	return i.issue(userID, sid, nil, now)
}

func (i *Issuer) issue(userID, sid string, roles []string, now time.Time) (string, error) {
	t := jwt.NewWithClaims(jwt.SigningMethodEdDSA, sessionClaims{RegisteredClaims: jwt.RegisteredClaims{
		Issuer: UserIssuer, Subject: userID, Audience: jwt.ClaimStrings{i.aud},
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(i.ttl)),
	}, SID: sid, Roles: roles})
	t.Header["kid"] = i.kids[0]
	return t.SignedString(i.keys[0])
}

// Verify checks a token against this issuer's own public keys with the rules the gateway applies
// (parseAccess). It never touches the network: the issuer does not fetch its own JWKS.
func (i *Issuer) Verify(raw string) (userID, sid string, r Result) {
	c, r := i.VerifyStaff(raw)
	return c.UserID, c.SID, r
}

// VerifyStaff is Verify returning every claim.
func (i *Issuer) VerifyStaff(raw string) (Claims, Result) {
	if raw == "" {
		return Claims{}, NoToken
	}
	return parseAccess(raw, i.aud, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		for n, k := range i.kids {
			if k == kid {
				return i.keys[n].Public(), nil
			}
		}
		return nil, errors.New("unknown kid")
	})
}

// JWKSHandler serves the public keys. Five minutes of caching bounds how long a key that was
// just published stays unseen by a cache in between; the gateway's own refresh is slower (see
// the rotation procedure in docs/backend-steps.html B4.2).
func (i *Issuer) JWKSHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write(i.jwks)
	})
}
