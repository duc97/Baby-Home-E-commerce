package logging_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

func TestTransportSendsTheRequestIDWithoutTouchingTheCallersRequest(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = r.Header.Get(logging.RequestIDHeader)
	}))
	t.Cleanup(srv.Close)
	client := &http.Client{Transport: logging.Transport(nil)}
	req, err := http.NewRequestWithContext(logging.WithRequestID(context.Background(), "req-1"), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	if got != "req-1" {
		t.Errorf("server saw X-Request-Id %q, want req-1", got)
	}
	if req.Header.Get(logging.RequestIDHeader) != "" {
		t.Error("the caller's request was modified")
	}
}

func TestTransportAddsNothingOutsideARequest(t *testing.T) {
	var present bool
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, present = r.Header[logging.RequestIDHeader]
	}))
	t.Cleanup(srv.Close)

	resp, err := (&http.Client{Transport: logging.Transport(nil)}).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	if present {
		t.Error("X-Request-Id sent without a request id in the context")
	}
}
