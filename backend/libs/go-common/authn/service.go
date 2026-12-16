package authn

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Service tokens prove which service is calling (docs/backend-plan.html §6.1): iss is the caller,
// aud the callee, valid 60 s and re-signed every 30 s, sent in ServiceTokenHeader. The callee
// trusts only the public keys of the callers it was configured with, and an in-code allow-list
// says which caller may call which procedure; a procedure without an entry is refused.
//
// shortcut: a stolen token can be replayed for up to 60 s by anyone on the internal network
// (it carries no request binding); mTLS between services is the upgrade, planned for k8s.
const (
	ServiceTokenHeader = "X-Service-Token"
	serviceTTL         = 60 * time.Second
	serviceResign      = 30 * time.Second
	serviceLeeway      = 10 * time.Second

	// RefusedHeader is set (to "refused") in the metadata of every error a callee sends because of the
	// service token, so a caller can tell a deployment fault from a business answer with the same code.
	RefusedHeader = "X-Service-Auth"
)

// Refused reports whether err is a callee's refusal of the service token.
func Refused(err error) bool {
	var ce *connect.Error
	return errors.As(err, &ce) && ce.Meta().Get(RefusedHeader) == "refused"
}

func refusal(code connect.Code, msg string) error {
	e := connect.NewError(code, errors.New(msg))
	e.Meta().Set(RefusedHeader, "refused")
	return e
}

// ServiceSigner signs a calling service's tokens with its own key.
type ServiceSigner struct {
	name string
	key  ed25519.PrivateKey
	kid  string
}

// NewServiceSigner reads the caller's key: seeds as for ParseSeeds, of which the first is used.
func NewServiceSigner(name, seeds string) (*ServiceSigner, error) {
	keys, err := ParseSeeds(seeds)
	if err != nil {
		return nil, err
	}
	return &ServiceSigner{name: name, key: keys[0], kid: keyID(keys[0].Public().(ed25519.PublicKey))}, nil
}

func (s *ServiceSigner) sign(callee string, now time.Time) (string, error) {
	t := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.RegisteredClaims{
		Issuer: s.name, Audience: jwt.ClaimStrings{callee},
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(serviceTTL)),
	})
	t.Header["kid"] = s.kid
	return t.SignedString(s.key)
}

// To returns the client interceptor for calls to callee; use one per client, as the token is cached.
func (s *ServiceSigner) To(callee string) connect.Interceptor {
	return &callerInterceptor{signer: s, callee: callee, now: time.Now}
}

type callerInterceptor struct {
	signer *ServiceSigner
	callee string
	now    func() time.Time

	mu       sync.Mutex
	token    string
	signedAt time.Time
}

func (c *callerInterceptor) header() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if now := c.now(); c.token == "" || now.Sub(c.signedAt) >= serviceResign {
		tok, err := c.signer.sign(c.callee, now)
		if err != nil {
			return "", err
		}
		c.token, c.signedAt = tok, now
	}
	return c.token, nil
}

func (c *callerInterceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		tok, err := c.header()
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.New("sign service token"))
		}
		req.Header().Set(ServiceTokenHeader, tok)
		return next(ctx, req)
	}
}

func (c *callerInterceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return func(ctx context.Context, spec connect.Spec) connect.StreamingClientConn {
		conn := next(ctx, spec)
		if tok, err := c.header(); err == nil {
			conn.RequestHeader().Set(ServiceTokenHeader, tok)
		}
		return conn
	}
}

func (c *callerInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return next
}

// Allow maps a procedure ("/catalog.v1.CatalogService/Reserve") to the callers that may call it.
type Allow map[string][]string

// Procedures lists every procedure of a service descriptor in Allow's key form, so a test can
// insist that a new RPC gets an entry.
func Procedures(sd protoreflect.ServiceDescriptor) []string {
	var out []string
	for i := range sd.Methods().Len() {
		out = append(out, "/"+string(sd.FullName())+"/"+string(sd.Methods().Get(i).Name()))
	}
	return out
}

type calleeInterceptor struct {
	self    string
	callers map[string]map[string]ed25519.PublicKey // caller name -> kid -> key
	allow   Allow
	log     *slog.Logger
}

// NewServiceVerifier returns the server interceptor of the service called self. callers holds
// one "name:hex-public-key" per line: the callers it trusts (a name may repeat, for a key being
// rotated). It fails on a malformed line or an empty list.
func NewServiceVerifier(self, callers string, allow Allow, logger *slog.Logger) (connect.Interceptor, error) {
	c := &calleeInterceptor{self: self, callers: map[string]map[string]ed25519.PublicKey{}, allow: allow, log: logger}
	for i, line := range strings.Split(callers, "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		name, hexKey, ok := strings.Cut(line, ":")
		pub, err := hex.DecodeString(hexKey)
		if !ok || name == "" || err != nil || len(pub) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("trusted callers line %d: want name:<%d hex-encoded bytes>", i+1, ed25519.PublicKeySize)
		}
		if c.callers[name] == nil {
			c.callers[name] = map[string]ed25519.PublicKey{}
		}
		c.callers[name][keyID(pub)] = pub
	}
	if len(c.callers) == 0 {
		return nil, errors.New("no trusted caller: every call would be refused")
	}
	return c, nil
}

// check authenticates the token (Unauthenticated), then the caller's right to the procedure
// (PermissionDenied). The order lets a caller without a token learn nothing about the allow-list.
func (c *calleeInterceptor) check(ctx context.Context, h http.Header, procedure string) error {
	raw := h.Get(ServiceTokenHeader)
	if raw == "" {
		return refusal(connect.CodeUnauthenticated, "service token required")
	}
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(raw, &claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if k, ok := c.callers[claims.Issuer][kid]; ok { // claims is decoded before the key is asked for
			return k, nil
		}
		return nil, errors.New("unknown caller or kid")
	}, jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithAudience(c.self), jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithLeeway(serviceLeeway))
	// A caller signs 60 s tokens: a longer-lived one comes from a buggy or compromised signer.
	if err == nil && (claims.IssuedAt == nil || claims.ExpiresAt.Sub(claims.IssuedAt.Time) > serviceTTL+serviceLeeway) {
		err = errors.New("service token lifetime out of bounds")
	}
	if err != nil {
		c.log.WarnContext(ctx, "service token refused", "procedure", procedure, "error", err)
		return refusal(connect.CodeUnauthenticated, "invalid service token")
	}
	if !slices.Contains(c.allow[procedure], claims.Issuer) {
		c.log.WarnContext(ctx, "service call not allowed", "procedure", procedure, "caller", claims.Issuer)
		return refusal(connect.CodePermissionDenied, "caller not allowed")
	}
	return nil
}

func (c *calleeInterceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		if err := c.check(ctx, req.Header(), req.Spec().Procedure); err != nil {
			return nil, err
		}
		return next(ctx, req)
	}
}

func (c *calleeInterceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

// WrapStreamingHandler guards streaming procedures too: none exist, but one added later must
// not be the way around the check.
func (c *calleeInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		if err := c.check(ctx, conn.RequestHeader(), conn.Spec().Procedure); err != nil {
			return err
		}
		return next(ctx, conn)
	}
}
