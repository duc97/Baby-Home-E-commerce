package logging

import "net/http"

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Transport returns a RoundTripper that sends the request id of the request's context as
// X-Request-Id, so one id follows a request across services. base nil means
// http.DefaultTransport. The caller's request is not modified.
func Transport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		if id := RequestID(r.Context()); id != "" {
			r = r.Clone(r.Context())
			r.Header.Set(RequestIDHeader, id)
		}
		return base.RoundTrip(r)
	})
}
