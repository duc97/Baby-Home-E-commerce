package captcha_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/captcha"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

func secret(t *testing.T, v string) config.Secret {
	t.Helper()
	var s config.Secret
	if err := s.UnmarshalText([]byte(v)); err != nil {
		t.Fatal(err)
	}
	return s
}

func verifier(t *testing.T, sec, reply string, status int) (*captcha.Turnstile, *http.Request) {
	t.Helper()
	var got http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		got = *r
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	v := captcha.NewTurnstile(secret(t, sec), []string{"shop.example"})
	v.URL = srv.URL
	return v, &got
}

func TestTurnstileAcceptsOnlyOurHostnameAndAction(t *testing.T) {
	for name, tc := range map[string]struct {
		reply  string
		status int
		want   error // nil, model.ErrCaptcha, or anything else = could not ask
	}{
		"valid":          {`{"success":true,"hostname":"shop.example","action":"otp"}`, 200, nil},
		"refused":        {`{"success":false,"error-codes":["invalid-input-response"]}`, 200, model.ErrCaptcha},
		"other action":   {`{"success":true,"hostname":"shop.example","action":"login"}`, 200, model.ErrCaptcha},
		"other hostname": {`{"success":true,"hostname":"evil.example","action":"otp"}`, 200, model.ErrCaptcha},
		"no action":      {`{"success":true,"hostname":"shop.example"}`, 200, model.ErrCaptcha},
	} {
		t.Run(name, func(t *testing.T) {
			v, req := verifier(t, "a-secret-of-some-length", tc.reply, tc.status)
			err := v.Verify(context.Background(), "tok", "203.0.113.7")
			if !errors.Is(err, tc.want) && (tc.want != nil || err != nil) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if req.PostForm.Get("response") != "tok" || req.PostForm.Get("remoteip") != "203.0.113.7" || req.PostForm.Get("secret") != "a-secret-of-some-length" {
				t.Errorf("siteverify form = %v", req.PostForm)
			}
		})
	}
}

func TestTurnstileErrorsAreNotRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		reply  string
		status int
	}{"server error": {"oops", 500}, "not json": {"<html>", 200}} {
		t.Run(name, func(t *testing.T) {
			v, _ := verifier(t, "a-secret-of-some-length", tc.reply, tc.status)
			if err := v.Verify(context.Background(), "tok", "203.0.113.7"); err == nil || errors.Is(err, model.ErrCaptcha) {
				t.Errorf("got %v, want an error that is not a refusal (the service answers unavailable)", err)
			}
		})
	}
	v := captcha.NewTurnstile(secret(t, "a-secret-of-some-length"), nil)
	v.URL = "http://127.0.0.1:1"
	if err := v.Verify(context.Background(), "tok", "203.0.113.7"); err == nil || errors.Is(err, model.ErrCaptcha) {
		t.Errorf("unreachable Cloudflare: %v", err)
	}
}

func TestTurnstileTestSecretNeedsNoHostname(t *testing.T) {
	v, _ := verifier(t, captcha.TestSecret, `{"success":true,"hostname":"example.com","action":"test"}`, 200)
	if err := v.Verify(context.Background(), "tok", "203.0.113.7"); err != nil {
		t.Errorf("got %v", err)
	}
}
