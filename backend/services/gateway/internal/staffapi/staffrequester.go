package staffapi

import (
	"context"
	"net/http"
	"slices"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/rest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

// requesterHoldsAdmin refuses to approve a request whose requester has lost ADMIN since filing it (docs/admin-security-plan.html
// P3b): catalog and order cannot see roles, and the user.role_revoked event voids such a request only a minute later. requester
// returns who filed request id ("" when there is no such request: the approval itself then answers NOT_FOUND). A LOCKED
// account still lists its roles, so that case is not covered here.
func (h *StaffAdminHandler) requesterHoldsAdmin(requester func(ctx context.Context, id string) (string, error), next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		by, err := requester(r.Context(), r.PathValue("id"))
		if err == nil && by != "" {
			var staff []user.StaffMember
			if staff, err = h.admin.ListStaff(r.Context()); err == nil && !slices.ContainsFunc(staff, func(s user.StaffMember) bool {
				return s.UserID == by && slices.ContainsFunc(s.Roles, func(x user.StaffRole) bool { return x.Role == "ADMIN" })
			}) {
				rest.Fail(w, http.StatusNotFound, "NOT_FOUND", "Not found.")
				return
			}
		}
		if err != nil {
			h.fail(w, r, err)
			return
		}
		next(w, r)
	}
}
