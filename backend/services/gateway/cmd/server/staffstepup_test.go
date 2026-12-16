package main

import (
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
)

// The dangerous writes (docs/admin-security-plan.html P2) are those mounted with step; every other write is not.
var stepRoutes = []struct{ method, route, body string }{
	{"POST", staffRoute + "/roles/grant", `{"phone":"` + staffPhone + `","role":"SUPPORT"}`},
	{"POST", staffRoute + "/roles/revoke", `{"userId":"` + adminUserID + `","role":"SUPPORT"}`},
	{"POST", staffRoute + "/enroll-code", `{"userId":"` + adminUserID + `"}`},
	{"POST", staffRoute + "/approvals/p1/approve", `{}`},
	{"POST", staffRoute + "/approvals/p1/reject", `{}`},
	{"POST", "/admin/api/v1/passkeys/k1/revoke", `{}`},
	{"POST", "/admin/api/v1/catalog/price-approvals/a1/approve", `{}`},
	{"POST", "/admin/api/v1/catalog/price-approvals/a1/reject", `{}`},
	{"POST", "/admin/api/v1/catalog/products/p1/skus/s1/price", `{}`},
	{"POST", "/admin/api/v1/catalog/products/p1/skus/s1/schedules", `{}`},
	{"POST", "/admin/api/v1/catalog/products/p1/skus/s1/schedules/c1/end", `{}`},
	{"POST", "/admin/api/v1/catalog/products/p1/bundles", `{}`},
	{"POST", "/admin/api/v1/catalog/inventory/adjustments", `{}`},
	{"POST", "/admin/api/v1/promotions/voucher-approvals/a1/approve", `{}`},
	{"POST", "/admin/api/v1/promotions/voucher-approvals/a1/reject", `{}`},
	{"POST", "/admin/api/v1/promotions/vouchers", `{}`},
	{"POST", "/admin/api/v1/promotions/vouchers/v1/usage-limit", `{}`},
	{"POST", "/admin/api/v1/promotions/vouchers/v1/assignments", `{"phones":["0912345678"]}`},
	{"POST", "/admin/api/v1/promotions/vouchers/v1/assignments/remove", `{"phones":["0912345678"]}`},
	{"POST", "/admin/api/v1/promotions/flash-sales", `{}`},
	{"POST", "/admin/api/v1/promotions/gift-rules", `{}`},
	{"POST", "/admin/api/v1/orders/o1/cancel", `{}`},
	{"POST", "/admin/api/v1/cod-statements", `{}`},
}

func TestDangerousWritesNeedAStepUpBoundToTheRequest(t *testing.T) {
	g := startMgmt(t, io.Discard, false)
	tok := g.token(t)
	for _, r := range stepRoutes {
		resp, body := g.do(t, r.method, r.route, r.body, tok, "X-Step-Up", "")
		if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "STEP_UP_REQUIRED") {
			t.Errorf("%s without a step-up: %d %s", r.route, resp.StatusCode, body)
		}
	}
	if _, ok := g.u.got["consume"]; ok {
		t.Errorf("user was asked to spend an absent step-up: %q", g.u.got["consume"])
	}

	// The binding is the method, the path and the hash of the raw bytes, as sent.
	sum := sha256.Sum256([]byte(stepRoutes[0].body))
	want := "step-1 POST " + stepRoutes[0].route + " " + base64.RawURLEncoding.EncodeToString(sum[:])
	if resp, body := g.do(t, "POST", stepRoutes[0].route, stepRoutes[0].body, tok); resp.StatusCode != http.StatusOK {
		t.Fatalf("with a step-up: %d %s", resp.StatusCode, body)
	}
	if got := g.u.got["consume"]; got != want {
		t.Errorf("user was asked to spend %q, want %q", got, want)
	}

	// user's refusal (wrong binding, spent, expired, someone else's) is the same 403 and the call never happens.
	g.u.mu.Lock()
	g.u.stepErr = reasoned("STEP_UP_REQUIRED")
	g.u.mu.Unlock()
	before := g.u.got["grant"]
	g.u.got["grant"] = ""
	if resp, body := g.do(t, "POST", stepRoutes[0].route, stepRoutes[0].body, tok); resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "STEP_UP_REQUIRED") || g.u.got["grant"] != "" {
		t.Errorf("a refused step-up: %d %s (grant ran: %q, before %q)", resp.StatusCode, body, g.u.got["grant"], before)
	}
}

func TestStepUpRoutesPassTheCeremonyThrough(t *testing.T) {
	g := startMgmt(t, io.Discard, false)
	tok := g.token(t)
	resp, body := g.do(t, "POST", "/admin/api/v1/auth/step-up/begin", `{"method":"POST","path":"/admin/api/v1/orders/o1/cancel","bodyHash":"h"}`, tok)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"id":"step-1"`) || !strings.Contains(body, `"options":{"publicKey":{}}`) || g.u.got["step-begin"] != "POST /admin/api/v1/orders/o1/cancel h" {
		t.Errorf("begin: %d %s, user got %q", resp.StatusCode, body, g.u.got["step-begin"])
	}
	if resp, body := g.do(t, "POST", "/admin/api/v1/auth/step-up/finish", `{"id":"step-1","credential":{"id":"c"}}`, tok); resp.StatusCode != http.StatusOK || g.u.got["step-finish"] != `step-1 {"id":"c"}` {
		t.Errorf("finish: %d %s, user got %q", resp.StatusCode, body, g.u.got["step-finish"])
	}
	if resp, _ := g.do(t, "POST", "/admin/api/v1/auth/step-up/begin", `{}`, ""); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without the cookie: %d", resp.StatusCode)
	}
}

func TestOtherWritesNeedNoStepUp(t *testing.T) {
	g := startMgmt(t, io.Discard, false)
	resp, body := g.do(t, "POST", "/admin/api/v1/catalog/reviews/r1/status", `{"status":"APPROVED"}`, g.token(t), "X-Step-Up", "")
	if resp.StatusCode == http.StatusForbidden && strings.Contains(body, "STEP_UP_REQUIRED") {
		t.Errorf("a review decision asked for a step-up: %s", body)
	}
}
