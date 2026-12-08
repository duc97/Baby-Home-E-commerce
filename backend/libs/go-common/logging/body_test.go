package logging_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

func writeTempFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// roundTrip serves req through Middleware → ServeMux → handler and returns the access line
// plus the request body exactly as the handler received it.
func roundTrip(t *testing.T, req *http.Request, handler http.HandlerFunc) (access map[string]any, handlerGot string) {
	t.Helper()
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "prod"})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /products/{id}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		handlerGot = string(b)
		handler(w, r)
	})
	mux.HandleFunc("GET /products/{id}", handler)
	logging.Middleware(logger)(mux).ServeHTTP(httptest.NewRecorder(), req)

	all := lines(t, buf)
	return all[len(all)-1], handlerGot
}

func jsonReply(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}
}

func TestAccessLineDescribesTheRequest(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/products/p1?q=sua&phone=0901234567", nil)
	req.Header.Set("User-Agent", "nhabe-test/1.0")

	access, _ := roundTrip(t, req, jsonReply(`{"id":"p1"}`))

	want := map[string]any{
		"component": "http", "route": "GET /products/{id}", "path": "/products/p1",
		"user_agent": "nhabe-test/1.0", "bytes_out": float64(len(`{"id":"p1"}`)),
	}
	for k, v := range want {
		if access[k] != v {
			t.Errorf("%s = %v, want %v", k, access[k], v)
		}
	}
	keys, _ := access["query_keys"].([]any)
	if len(keys) != 2 || keys[0] != "phone" || keys[1] != "q" {
		t.Errorf("query_keys = %v, want [phone q] (names only, sorted)", access["query_keys"])
	}
	if strings.Contains(strings.Join(toStrings(access), " "), "0901234567") {
		t.Error("a query value leaked")
	}
}

func TestJSONBodiesAreLoggedWithSensitiveKeysRedactedAtAnyDepth(t *testing.T) {
	in := `{"phone":"0901234567","items":[{"sku":"s1","shipping_address":"12 Le Loi"}],"note":"giao cho chi Lan","qty":2}`
	req := httptest.NewRequest(http.MethodPost, "/products/p1", strings.NewReader(in))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	access, handlerGot := roundTrip(t, req, jsonReply(`{"order_id":"o-1","access_token":"tok","refresh_token":"rt"}`))

	if handlerGot != in {
		t.Fatalf("handler received %q, want the untouched body", handlerGot)
	}
	reqBody, _ := access["request_body"].(map[string]any)
	// note is free text (delivery notes carry names and phones); qty is the visible control
	if reqBody["phone"] != "[REDACTED]" || reqBody["note"] != "[REDACTED]" || reqBody["qty"] != float64(2) {
		t.Errorf("request_body = %v", reqBody)
	}
	item := reqBody["items"].([]any)[0].(map[string]any)
	if item["shipping_address"] != "[REDACTED]" || item["sku"] != "s1" {
		t.Errorf("nested item = %v", item)
	}
	respBody, _ := access["response_body"].(map[string]any)
	if respBody["order_id"] != "o-1" || respBody["access_token"] != "[REDACTED]" || respBody["refresh_token"] != "[REDACTED]" {
		t.Errorf("response_body = %v", respBody)
	}
	if access["bytes_in"] != float64(len(in)) {
		t.Errorf("bytes_in = %v, want %d", access["bytes_in"], len(in))
	}
}

func TestAnAttachmentBodyIsNeverLogged(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/me/export", nil)
	download := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="export.json"`)
		_, _ = w.Write([]byte(`{"city":"Hà Nội","qty":7}`))
	}
	logger, buf := newLogger(t, logging.Config{Service: "gateway", Env: "dev"})
	logging.Middleware(logger)(http.HandlerFunc(download)).ServeHTTP(httptest.NewRecorder(), req)
	if out := buf.String(); strings.Contains(out, "Hà Nội") || strings.Contains(out, "response_body") {
		t.Errorf("the body of a download was logged:\n%s", out)
	}
	if access := lines(t, buf)[0]; access["bytes_out"] != float64(len(`{"city":"Hà Nội","qty":7}`)) {
		t.Errorf("bytes_out = %v: the size is still logged", access["bytes_out"])
	}

	// The same body without the header is logged as before: the skip is for downloads only.
	access, _ := roundTrip(t, httptest.NewRequest(http.MethodGet, "/products/p1", nil), jsonReply(`{"qty":7}`))
	if body, _ := access["response_body"].(map[string]any); body["qty"] != float64(7) {
		t.Errorf("response_body = %v: a normal JSON response is no longer logged", access["response_body"])
	}
}

func TestFormBodiesAreRedactedToo(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/products/p1", strings.NewReader("phone=0901234567&otp=123456&qty=2"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	access, _ := roundTrip(t, req, jsonReply(`{}`))

	body, _ := access["request_body"].(map[string]any)
	if body["phone"] != "[REDACTED]" || body["otp"] != "[REDACTED]" || body["qty"] != "2" {
		t.Errorf("request_body = %v", body)
	}
}

func TestOversizedBodyIsPassedThroughButNotLogged(t *testing.T) {
	big := `{"note":"` + strings.Repeat("x", 20_000) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/products/p1", strings.NewReader(big))
	req.Header.Set("Content-Type", "application/json")

	access, handlerGot := roundTrip(t, req, jsonReply(`{}`))

	if handlerGot != big {
		t.Fatalf("handler got %d bytes, want all %d", len(handlerGot), len(big))
	}
	if _, ok := access["request_body"]; ok {
		t.Error("an oversized body must not be logged (a cut JSON cannot be redacted)")
	}
	if access["request_body_truncated"] != true || access["bytes_in"] != float64(len(big)) {
		t.Errorf("access = %v, want request_body_truncated and the full size", access)
	}
}

func TestNonJSONBodiesAreSizeOnly(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/products/p1", strings.NewReader("\x89PNG fake image"))
	req.Header.Set("Content-Type", "image/png")

	access, _ := roundTrip(t, req, jsonReply(`{}`))

	if _, ok := access["request_body"]; ok {
		t.Errorf("binary body was logged: %v", access["request_body"])
	}
	if access["bytes_in"] != float64(len("\x89PNG fake image")) {
		t.Errorf("bytes_in = %v", access["bytes_in"])
	}
}

func TestPanicIsLoggedWithStackAndAnswered500(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "prod"})
	handler := logging.Middleware(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("nil map write")
	}))
	resp := httptest.NewRecorder()

	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/boom", nil))

	if resp.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", resp.Code)
	}
	all := lines(t, buf) // also proves the stack trace stayed inside one JSON line
	if len(all) != 2 {
		t.Fatalf("got %d lines, want panic + access:\n%s", len(all), buf)
	}
	p := all[0]
	if p["level"] != "ERROR" || p["msg"] != "panic" || p["panic"] != "nil map write" {
		t.Errorf("panic line = %v", p)
	}
	if stack, _ := p["stack"].(string); !strings.Contains(stack, "body_test.go") {
		t.Errorf("stack does not point at the panicking code: %q", stack)
	}
	if all[1]["status"] != float64(500) {
		t.Errorf("access line status = %v, want 500", all[1]["status"])
	}
}

func TestAbortHandlerPanicIsRethrown(t *testing.T) {
	logger, _ := newLogger(t, logging.Config{Service: "catalog", Env: "prod"})
	handler := logging.Middleware(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	defer func() {
		if recover() != http.ErrAbortHandler {
			t.Error("http.ErrAbortHandler must propagate so net/http aborts the connection")
		}
	}()
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}

func toStrings(m map[string]any) []string {
	var out []string
	for _, v := range m {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// Connect-JSON bodies are camelCase: refreshToken must be caught like refresh_token.
func TestCamelCaseBodyFieldsAreRedacted(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/products/p1",
		strings.NewReader(`{"refreshToken":"tok-123","shippingAddress":{"line1":"12 Lê Lợi"},"productId":"p1"}`))
	req.Header.Set("Content-Type", "application/json")

	access, _ := roundTrip(t, req, jsonReply(`{"phoneNumber":"0901234567"}`))

	out := fmt.Sprint(access)
	for _, leaked := range []string{"tok-123", "Lê Lợi", "0901234567"} {
		if strings.Contains(out, leaked) {
			t.Errorf("%q leaked: %s", leaked, out)
		}
	}
	if !strings.Contains(out, "p1") {
		t.Errorf("non-sensitive productId was dropped: %s", out)
	}
}
