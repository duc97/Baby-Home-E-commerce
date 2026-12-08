package logging_test

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func serve(t *testing.T, status int, req *http.Request) (resp *httptest.ResponseRecorder, seenID string, log map[string]any) {
	t.Helper()
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev"})
	handler := logging.Middleware(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenID = logging.RequestID(r.Context())
		logger.InfoContext(r.Context(), "handler ran")
		w.WriteHeader(status)
	}))
	resp = httptest.NewRecorder()
	handler.ServeHTTP(resp, req)

	all := lines(t, buf)
	if len(all) != 2 {
		t.Fatalf("got %d log lines, want the handler's line + one access line:\n%s", len(all), buf)
	}
	if all[0]["request_id"] != seenID {
		t.Errorf("handler's own log line has request_id %v, want %q", all[0]["request_id"], seenID)
	}
	return resp, seenID, all[1]
}

func TestMiddlewareGeneratesRequestIDAndLogsOneAccessLine(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/products/p1?phone=0901234567", nil)

	resp, id, access := serve(t, http.StatusOK, req)

	if !uuidPattern.MatchString(id) {
		t.Errorf("generated request id %q is not a UUIDv4", id)
	}
	if got := resp.Header().Get("X-Request-Id"); got != id {
		t.Errorf("response X-Request-Id = %q, want %q", got, id)
	}
	want := map[string]any{
		"msg": "http request", "level": "INFO", "request_id": id,
		"method": "GET", "path": "/products/p1", "status": float64(200),
	}
	for k, v := range want {
		if access[k] != v {
			t.Errorf("%s = %v, want %v", k, access[k], v)
		}
	}
	if _, ok := access["duration_ms"]; !ok {
		t.Error("access line has no duration_ms")
	}
	if src, _ := access["source"].(string); !strings.HasPrefix(src, "libs/go-common/logging/middleware.go:") {
		t.Errorf("access line source = %q, want the middleware's own line", src)
	}
	for k, v := range access {
		if s, ok := v.(string); ok && strings.Contains(s, "0901234567") {
			t.Errorf("query string leaked into %s: %v", k, v)
		}
	}
}

func TestMiddlewareKeepsAValidIncomingRequestID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Request-Id", "0b7c2d9e-envoy-generated")

	_, id, _ := serve(t, http.StatusOK, req)

	if id != "0b7c2d9e-envoy-generated" {
		t.Errorf("request id = %q, want the incoming one", id)
	}
}

func TestMiddlewareReplacesAnUnsafeIncomingRequestID(t *testing.T) {
	for _, bad := range []string{`x"}\n{"level":"ERROR`, strings.Repeat("a", 200), "has space"} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Request-Id", bad)

		_, id, _ := serve(t, http.StatusOK, req)

		if !uuidPattern.MatchString(id) {
			t.Errorf("incoming %q: request id = %q, want a fresh UUID", bad, id)
		}
	}
}

func TestMiddlewareLogsServerErrorsAtErrorLevel(t *testing.T) {
	_, _, access := serve(t, http.StatusInternalServerError, httptest.NewRequest(http.MethodPost, "/orders", nil))
	if access["level"] != "ERROR" || access["status"] != float64(500) {
		t.Errorf("access line = %v, want ERROR with status 500", access)
	}

	_, _, access = serve(t, http.StatusNotFound, httptest.NewRequest(http.MethodGet, "/nope", nil))
	if access["level"] != "INFO" {
		t.Errorf("4xx logged at %v, want INFO (client errors are not our failures)", access["level"])
	}
}
