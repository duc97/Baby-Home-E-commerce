package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestStaffContactIsRevealedOneRecordAtATimeBySameOriginPost(t *testing.T) {
	g := startMgmt(t, io.Discard, false)
	tok := g.token(t)
	resp, body := g.do(t, "POST", staffRoute+"/"+adminUserID+"/contact", `{}`, tok)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"phone":"+84901234567"`) || !strings.Contains(body, `"fullName":"Mai Lan"`) || g.u.got["reveal"] != adminUserID {
		t.Errorf("reveal: %d %s, user got %q", resp.StatusCode, body, g.u.got["reveal"])
	}
	if resp, _ := g.do(t, "POST", staffRoute+"/"+adminUserID+"/contact", `{}`, tok, "Sec-Fetch-Site", "cross-site"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site reveal: %d", resp.StatusCode)
	}
	if resp, _ := g.do(t, "POST", staffRoute+"/"+adminUserID+"/contact", `{}`, ""); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("reveal without a session: %d", resp.StatusCode)
	}
}
