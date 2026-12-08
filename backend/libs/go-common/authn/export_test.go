package authn

import (
	"crypto/ed25519"
	"time"

	"connectrpc.com/connect"
)

// SignForTest signs a service token at a given time.
func SignForTest(s *ServiceSigner, callee string, now time.Time) (string, error) {
	return s.sign(callee, now)
}

// CallerForTest is To with a clock.
func CallerForTest(s *ServiceSigner, callee string, now func() time.Time) connect.Interceptor {
	return &callerInterceptor{signer: s, callee: callee, now: now}
}

// KeyIDForTest exposes the thumbprint.
func KeyIDForTest(pub ed25519.PublicKey) string { return keyID(pub) }
