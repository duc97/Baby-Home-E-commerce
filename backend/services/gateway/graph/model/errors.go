// Package model holds the GraphQL types gqlgen generates (models_gen.go) and the errors the
// resolvers share with the service clients.
package model

import (
	"errors"
	"fmt"
)

// What a resolver can get back from a service besides data: internal/catalog maps the gRPC
// codes onto these, graph.PresentError maps them onto GraphQL error codes. Anything else is
// an unexpected failure.
var (
	ErrNotFound        = errors.New("not found")
	ErrInvalidArgument = errors.New("invalid argument")
	ErrUnavailable     = errors.New("service unavailable")
	// ErrTokenExpired: the request carried an access token that is right but past its exp.
	ErrTokenExpired = errors.New("access token expired")
	// ErrUnauthenticated: a field that needs a signed-in shopper was asked by an anonymous one.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrLimitReached: the shopper already has as many children or addresses as are allowed.
	ErrLimitReached = errors.New("limit reached")
	// ErrPolicyOutdated: the policy version sent is not the current one. ErrConsentRequired: a child
	// profile needs the CHILD_DATA consent, which the shopper has not granted.
	ErrPolicyOutdated  = errors.New("policy version outdated")
	ErrConsentRequired = errors.New("consent required")
	// ErrRoleHeld: the account holds a role and cannot be deleted until it is revoked. ErrInvalidOTP and
	// ErrOTPExpired: the deletion code is wrong, or unknown or used up. ErrRateLimited: too many codes.
	ErrRoleHeld    = errors.New("account holds a role")
	ErrInvalidOTP  = errors.New("wrong code")
	ErrOTPExpired  = errors.New("code expired")
	ErrRateLimited = errors.New("rate limited")
	// ErrAuthUnavailable: the access token could not be checked because no keys are loaded yet.
	ErrAuthUnavailable = errors.New("access tokens cannot be checked")
	// ErrShed is ErrUnavailable for a call refused without trying: the circuit breaker is open or
	// the bulkhead is full. Expected under load, so not worth a log line per request.
	ErrShed = fmt.Errorf("%w: shed", ErrUnavailable)
)
