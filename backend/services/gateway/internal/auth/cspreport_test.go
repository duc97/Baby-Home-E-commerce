package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type reportLimit time.Duration

func (l reportLimit) AllowCSPReport(*http.Request) time.Duration { return time.Duration(l) }

func TestViolatedDirectives(t *testing.T) {
	cases := map[string]string{
		`{"csp-report":{"effective-directive":"script-src"}}`:                "script-src",
		`[{"type":"csp-violation","body":{"effectiveDirective":"img-src"}}]`: "img-src",
		`{"csp-report":{"effective-directive":"x\"} evil"}}`:                 "other",
		`not json`: "other",
	}
	for body, want := range cases {
		if got := violatedDirectives([]byte(body)); len(got) != 1 || got[0] != want {
			t.Errorf("%s: got %v, want [%s]", body, got, want)
		}
	}
}

func TestCSPReportAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		method, body string
		limit        time.Duration
		want         int
	}{
		"report":     {"POST", `{"csp-report":{}}`, 0, 204},
		"limited":    {"POST", `{}`, time.Second, 204},
		"oversize":   {"POST", strings.Repeat("a", maxCSPReport+1), 0, 204},
		"wrong verb": {"GET", "", 0, 405},
	} {
		w := httptest.NewRecorder()
		NewCSPReport(reportLimit(tc.limit)).ServeHTTP(w, httptest.NewRequest(tc.method, "/api/v1/csp-report", strings.NewReader(tc.body)))
		if w.Code != tc.want {
			t.Errorf("%s: %d, want %d", name, w.Code, tc.want)
		}
	}
}
