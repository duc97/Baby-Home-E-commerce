package rest_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/rest"
)

func TestDecodeTakesOneBoundedJSONObjectAndAnswersEverythingElse(t *testing.T) {
	for _, tc := range []struct {
		name, ctype, body string
		wantStatus        int // 0: decoded
		wantCode          string
	}{
		{"ok", "application/json", `{"phone":"0912"}`, 0, ""},
		{"ok with charset", "application/json; charset=utf-8", `{"phone":"0912"}`, 0, ""},
		{"no content type", "", `{"phone":"0912"}`, 415, "UNSUPPORTED_MEDIA_TYPE"},
		{"form", "application/x-www-form-urlencoded", `phone=0912`, 415, "UNSUPPORTED_MEDIA_TYPE"},
		{"unknown field", "application/json", `{"phone":"0912","admin":true}`, 400, "INVALID_REQUEST"},
		{"second object", "application/json", `{"phone":"0912"}{"phone":"1"}`, 400, "INVALID_REQUEST"},
		{"trailing garbage", "application/json", `{"phone":"0912"} x`, 400, "INVALID_REQUEST"},
		{"empty", "application/json", ``, 400, "INVALID_REQUEST"},
		{"too large", "application/json", `{"phone":"` + strings.Repeat("9", 64) + `"}`, 413, "PAYLOAD_TOO_LARGE"},
	} {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", tc.ctype)
		rec := httptest.NewRecorder()
		var v struct{ Phone string }
		ok := rest.Decode(rec, req, 32, &v)
		if tc.wantStatus == 0 {
			if !ok || v.Phone != "0912" || rec.Body.Len() != 0 {
				t.Errorf("%s: ok=%v phone=%q answered %q", tc.name, ok, v.Phone, rec.Body)
			}
			continue
		}
		if ok || rec.Code != tc.wantStatus || !strings.Contains(rec.Body.String(), `"code":"`+tc.wantCode+`"`) {
			t.Errorf("%s: ok=%v %d %s, want %d %s", tc.name, ok, rec.Code, rec.Body, tc.wantStatus, tc.wantCode)
		}
		if strings.Contains(rec.Body.String(), "0912") {
			t.Errorf("%s: the answer repeats what the client sent: %s", tc.name, rec.Body)
		}
	}
}

func TestFetchSiteLetsOnlySameOriginBrowsersThroughAndStrictAlsoRefusesNonBrowsers(t *testing.T) {
	for _, tc := range []struct {
		site   string
		strict bool
		want   bool
	}{
		{"same-origin", false, true}, {"same-origin", true, true},
		{"", false, true}, {"", true, false},
		{"same-site", false, false}, {"cross-site", false, false}, {"none", true, false},
	} {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		if tc.site != "" {
			req.Header.Set("Sec-Fetch-Site", tc.site)
		}
		rec := httptest.NewRecorder()
		if got := rest.FetchSite(rec, req, tc.strict); got != tc.want || (!got && rec.Code != http.StatusForbidden) {
			t.Errorf("Sec-Fetch-Site %q strict %v: %v (%d), want %v", tc.site, tc.strict, got, rec.Code, tc.want)
		}
	}
}

func TestTheEnvelopeAlwaysHasItsFourFields(t *testing.T) {
	for name, tc := range map[string]struct {
		write func(http.ResponseWriter)
		want  string
	}{
		"ok": {func(w http.ResponseWriter) { rest.OK(w, map[string]int{"n": 1}) },
			`{"success":true,"data":{"n":1},"error":null,"meta":null}`},
		"fail": {func(w http.ResponseWriter) { rest.Fail(w, http.StatusConflict, "CONFLICT", "Changed meanwhile.") },
			`{"success":false,"data":null,"error":{"code":"CONFLICT","message":"Changed meanwhile."},"meta":null}`},
	} {
		rec := httptest.NewRecorder()
		tc.write(rec)
		if got := strings.TrimSpace(rec.Body.String()); got != tc.want || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s: %s (%s), want %s", name, got, rec.Header().Get("Content-Type"), tc.want)
		}
	}
}
