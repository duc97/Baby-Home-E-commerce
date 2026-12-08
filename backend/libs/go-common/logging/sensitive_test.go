package logging

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOddlyCasedSensitiveKeysAreRedacted(t *testing.T) {
	for _, k := range []string{"phone", "Phone", "pHone", "oTp", "captchatoken", "captchaToken", "captcha_token", "captcha-token", "enrollCode", "enroll_code", "ENROLL-CODE", "ceremony", "Credential", "refreshToken", "FULL_NAME", "fullname"} {
		if !isSensitive(k) {
			t.Errorf("%q is not redacted", k)
		}
	}
	for _, k := range []string{"productId", "request_id", "otp_request_id", "status", "code", "user_id", "path"} {
		if isSensitive(k) {
			t.Errorf("%q is redacted", k)
		}
	}
}

// B4.5: every personal column of children and addresses, in the spellings the JSON (camelCase),
// the proto JSON and the SQL (snake_case) use, and the odd ones encoding/json would still accept.
func TestChildAndAddressFieldsAreRedactedInEveryCasing(t *testing.T) {
	for _, base := range [][]string{
		{"nickname"}, {"birth", "month"}, {"gender"}, {"label"}, {"recipient", "name"},
		{"street", "line"}, {"ward", "code"}, {"province", "code"}, {"phone"}, {"phone", "e164"},
	} {
		camel := base[0]
		for _, w := range base[1:] {
			camel += strings.ToUpper(w[:1]) + w[1:]
		}
		for _, k := range []string{strings.Join(base, "_"), strings.Join(base, "-"), camel, strings.ToUpper(strings.Join(base, "_")), strings.ToUpper(camel), "my_" + strings.Join(base, "_")} {
			if !isSensitive(k) {
				t.Errorf("%q is not redacted", k)
			}
		}
	}
	for _, k := range []string{"code", "message", "id", "child_id", "address_id", "is_default", "topic", "enabled", "country"} {
		if isSensitive(k) {
			t.Errorf("%q is redacted", k)
		}
	}
}

func TestNestedChildAndAddressBodiesAreRedacted(t *testing.T) {
	body := []byte(`{"data":{"viewer":{"children":[{"id":"c1","nickname":"Bé Sóc","birthMonth":"2026-03","gender":"FEMALE"}],` +
		`"addresses":[{"id":"a1","label":"Nhà","recipientName":"X","phone":"+84912345678","provinceCode":"01","wardCode":"0101","streetLine":"1 A"}]}},"errors":[{"message":"m","extensions":{"code":"C"}}]}`)
	v, ok := parseBody("application/json", body)
	if !ok {
		t.Fatal("not parsed")
	}
	out, _ := json.Marshal(v)
	for _, leak := range []string{"Bé Sóc", "2026-03", "FEMALE", "Nhà", "84912345678", "0101", "1 A"} {
		if strings.Contains(string(out), leak) {
			t.Errorf("%q leaked: %s", leak, out)
		}
	}
	for _, keep := range []string{`"id":"c1"`, `"message":"m"`, `"code":"C"`} {
		if !strings.Contains(string(out), keep) {
			t.Errorf("%s was blanked: %s", keep, out)
		}
	}
}
