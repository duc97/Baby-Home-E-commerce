package ratelimit

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
)

// EdgeSecretHeader proves a request came through Envoy or the storefront's SSR, the only
// callers that set CF-Connecting-IP to the shopper's address. The gateway cannot tell them by
// container IP: it changes every time a container is recreated.
const EdgeSecretHeader = "X-Edge-Secret"

// ClientAddr is the shopper's address: CF-Connecting-IP when the request carries one of the
// secrets, else the peer's. Anything that acts on "the client" (the rate limit, the OTP
// request) must use it: trusting the header without the secret lets anyone pick their IP.
func ClientAddr(r *http.Request, secrets [][]byte) (netip.Addr, error) {
	addr, err := netip.ParseAddr(r.Header.Get("CF-Connecting-IP"))
	if err != nil || !fromEdge(r.Header.Get(EdgeSecretHeader), secrets) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil {
			return netip.Addr{}, err
		}
		addr = peer.Addr()
	}
	return addr.Unmap(), nil
}

type addrKey struct{}

// Remember puts ClientAddr in the request's context for the resolvers (the address VNPay is told).
func Remember(secrets [][]byte) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if addr, err := ClientAddr(r, secrets); err == nil {
				r = r.WithContext(context.WithValue(r.Context(), addrKey{}, addr.String()))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// AddrFrom is the address Remember kept; empty without one.
func AddrFrom(ctx context.Context) string {
	a, _ := ctx.Value(addrKey{}).(string)
	return a
}

// clientIP is ClientAddr as a bucket key. An IPv6 address counts by its /64, the block one
// subscriber gets, or a client would get a new bucket per address.
func clientIP(r *http.Request, secrets [][]byte) string {
	addr, err := ClientAddr(r, secrets)
	if err != nil {
		return r.RemoteAddr
	}
	if addr.Is6() {
		p, _ := addr.Prefix(64)
		return p.String()
	}
	return addr.String()
}

// fromEdge compares in constant time. Two secrets are accepted while one replaces the other.
func fromEdge(got string, secrets [][]byte) bool {
	ok := 0
	for _, s := range secrets {
		ok |= subtle.ConstantTimeCompare([]byte(got), s)
	}
	return ok == 1
}

// minSecret keeps the secret out of reach of guessing: 32 bytes, e.g. `openssl rand -hex 32`.
const minSecret = 32

// Secrets reads the edge secrets, one per line: the current one, and during a rotation the
// next one too.
func Secrets(text string) ([][]byte, error) {
	var secrets [][]byte
	for _, s := range strings.Fields(text) {
		if len(s) < minSecret {
			return nil, fmt.Errorf("edge secret: %d bytes, want at least %d", len(s), minSecret)
		}
		secrets = append(secrets, []byte(s))
	}
	if len(secrets) == 0 || len(secrets) > 2 {
		return nil, fmt.Errorf("edge secret: %d secrets, want 1 or 2", len(secrets))
	}
	return secrets, nil
}
