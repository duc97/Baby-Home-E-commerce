package main

import (
	"strings"
	"testing"
)

func TestStaffHintTellsOnlyWhetherTheCallerHoldsARole(t *testing.T) {
	g := startProfileGW(t, "dev")
	access := g.token(t, "u-1", "sid-1")
	const path = "/api/v1/me/staff"

	if resp, body := g.get(t, path, nil); resp.StatusCode != 401 {
		t.Errorf("no session: %d %s", resp.StatusCode, body)
	}
	if resp, body := g.get(t, path, bearer(access)); resp.StatusCode != 200 || !strings.Contains(body, `"staff":false`) {
		t.Errorf("a shopper: %d %s", resp.StatusCode, body)
	}
	g.user.staff = true
	resp, body := g.get(t, path, bearer(access))
	if resp.StatusCode != 200 || !strings.Contains(body, `"staff":true`) || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("a staff member: %d %s %q", resp.StatusCode, body, resp.Header.Get("Cache-Control"))
	}
}
