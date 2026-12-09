package staffapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

type staffList struct {
	StaffAdmin
	staff []user.StaffMember
}

func (s staffList) ListStaff(context.Context) ([]user.StaffMember, error) { return s.staff, nil }

func TestApprovalIsRefusedWhenTheRequesterLostAdmin(t *testing.T) {
	staff := []user.StaffMember{
		{UserID: "admin", Roles: []user.StaffRole{{Role: "ADMIN"}}},
		{UserID: "editor", Roles: []user.StaffRole{{Role: "CONTENT_EDITOR"}}},
	}
	for name, tc := range map[string]struct {
		by   string
		want int
	}{
		"requester still ADMIN":                    {"admin", http.StatusTeapot},
		"requester only an editor":                 {"editor", http.StatusNotFound},
		"requester holds no role":                  {"gone", http.StatusNotFound},
		"no such request (let the service say so)": {"", http.StatusTeapot},
	} {
		h := &StaffAdminHandler{admin: staffList{staff: staff}}
		next := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }
		w := httptest.NewRecorder()
		h.requesterHoldsAdmin(func(context.Context, string) (string, error) { return tc.by, nil }, next)(w, httptest.NewRequest(http.MethodPost, "/", nil))
		if w.Code != tc.want {
			t.Errorf("%s: %d, want %d", name, w.Code, tc.want)
		}
	}
}
