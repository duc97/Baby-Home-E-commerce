// Package captcha verifies Cloudflare Turnstile tokens.
package captcha

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// SiteverifyURL is Cloudflare's endpoint.
const SiteverifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// TestSecret is Cloudflare's documented always-passes secret. It is public, so not a secret, and
// it makes every token valid: only dev may run with it.
const TestSecret = "1x0000000000000000000000000000000AA"

// Turnstile calls siteverify.
type Turnstile struct {
	Secret    config.Secret
	URL       string   // SiteverifyURL; a test server's in tests
	Hostnames []string // hostnames the widget may run on
	HTTP      *http.Client
}

// NewTurnstile returns a verifier with a 3 s timeout.
func NewTurnstile(secret config.Secret, hostnames []string) *Turnstile {
	return &Turnstile{Secret: secret, URL: SiteverifyURL, Hostnames: hostnames, HTTP: &http.Client{Timeout: 3 * time.Second}}
}

type response struct {
	Success  bool   `json:"success"`
	Hostname string `json:"hostname"`
	Action   string `json:"action"`
}

// Verify is nil only when Cloudflare says the token is valid for this site and for the "otp"
// action. A refused token is model.ErrCaptcha; any other error means Cloudflare could not be asked.
func (t *Turnstile) Verify(ctx context.Context, token, ip string) error {
	form := url.Values{"secret": {t.Secret.Reveal()}, "response": {token}, "remoteip": {ip}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.URL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := t.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("turnstile: %w", err) // the secret travels in the body, not in the URL this error prints
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("turnstile: status %d", resp.StatusCode)
	}
	var r response
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&r); err != nil {
		return fmt.Errorf("turnstile: bad response: %w", err)
	}
	if !r.Success {
		return model.ErrCaptcha
	}
	// Cloudflare's test secret answers with a fixed hostname and action of its own.
	if t.Secret.Reveal() != TestSecret && (r.Action != model.CaptchaAction || !slices.Contains(t.Hostnames, r.Hostname)) {
		return model.ErrCaptcha
	}
	return nil
}
