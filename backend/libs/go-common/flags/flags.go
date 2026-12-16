// Package flags is the only code that talks to the feature-flag server (Unleash, docs/backend-plan.html
// §9.6): services never import its SDK. A flag is a kill switch, so the caller always states the
// value to use when the flag is unknown (Enabled's def) and a dead Unleash can never fail or slow
// a request: the SDK polls in the background and Enabled reads its in-memory copy.
//
// Limits worth knowing:
//   - Name kill switches so that OFF or absent means normal operation (search_disabled, not
//     search_enabled): the SDK answers false for a flag that exists with its environment off,
//     whatever def says, and a newly created Unleash flag starts that way.
//   - Network errors (refused, timeout) do not slow the polling. A 429 or 5xx backs off step by
//     step; a 401, 403 or 404 (e.g. a wrong token) jumps to the maximum, about 165 s with the
//     15 s refresh, and stays there with only a WARN: flags then keep their last value or def.
//   - The SDK's backup of the last flags is a file in os.TempDir(); a container recreated while
//     Unleash is down starts without it and every flag answers its def.
package flags

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/Unleash/unleash-go-sdk/v6"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
)

const (
	refresh     = 15 * time.Second
	httpTimeout = 5 * time.Second // the SDK's default client has none: one hung poll would stop all later ones
	warnEvery   = 10 * time.Second
)

// Client reads flags from one Unleash server.
type Client struct{ u *unleash.Client }

// Open starts polling url (the server's /api, e.g. http://unleash:4242/api) with the client
// token in the credential file. It does not connect or wait: Unleash is allowed to be down.
func Open(url string, token config.SecretFile, app string, logger *slog.Logger) (*Client, error) {
	return open(url, token, app, logger, refresh, httpTimeout)
}

func open(url string, token config.SecretFile, app string, logger *slog.Logger, every, timeout time.Duration) (*Client, error) {
	tok, err := token.Read()
	if err != nil {
		return nil, fmt.Errorf("flags: %w", err)
	}
	u, err := unleash.NewClient(
		unleash.WithUrl(url),
		unleash.WithAppName(app),
		unleash.WithCustomHeaders(http.Header{"Authorization": {tok.Reveal()}}),
		unleash.WithHttpClient(&http.Client{Timeout: timeout}),
		unleash.WithRefreshInterval(every),
		unleash.WithDisableMetrics(true),
		unleash.WithListener(&listener{logger: logger}),
	)
	if err != nil {
		return nil, fmt.Errorf("flags: %w", err)
	}
	return &Client{u: u}, nil
}

// Enabled reports whether flag name is on. def is the answer while the flag is not known
// (Unleash never reached, or the flag not created yet).
func (c *Client) Enabled(_ context.Context, name string, def bool) bool {
	return c.u.IsEnabled(name, unleash.FeatureOptions{Fallback: &def})
}

// Close stops the background polling.
func (c *Client) Close() error { return c.u.Close() }

// listener logs the SDK's errors, at most one line per warnEvery: an outage repeats the same
// failure every poll and must not flood the log.
type listener struct {
	logger *slog.Logger
	last   atomic.Int64 // unix ns
}

func (l *listener) OnError(err error)   { l.warn(err) }
func (l *listener) OnWarning(err error) { l.warn(err) }

func (l *listener) warn(err error) {
	telemetry.Count(context.Background(), "flags_error_total") // every failed poll, for the FlagsUnreachable alert
	now := time.Now().UnixNano()
	if last := l.last.Load(); now-last >= int64(warnEvery) && l.last.CompareAndSwap(last, now) {
		l.logger.Warn("flags: feature flag server problem, flags keep their last known value or default", "error", err)
	}
}
