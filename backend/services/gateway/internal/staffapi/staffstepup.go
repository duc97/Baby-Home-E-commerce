package staffapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/rest"
)

// Step-up (docs/admin-security-plan.html P2): the dangerous writes (the routes mounted with step) carry the id of a passkey
// signature made for exactly that request, in X-Step-Up. begin and finish are the signature; stepUp spends it.
const stepUpHeader = "X-Step-Up"

func (h *StaffAdminHandler) registerStepUp(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	mux.Handle("POST /admin/api/v1/auth/step-up/begin", require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Method   string `json:"method"`
			Path     string `json:"path"`
			BodyHash string `json:"bodyHash"`
		}
		if !rest.FetchSite(w, r, true) || h.limited(w, r, "stepup", StaffReadLimiter.AllowStaffStepUp) || !rest.Decode(w, r, maxAdminBody, &b) {
			return
		}
		id, opts, err := h.admin.BeginStepUp(r.Context(), b.Method, b.Path, b.BodyHash)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		rest.OK(w, struct {
			ID      string          `json:"id"`
			Options json.RawMessage `json:"options"`
		}{id, opts})
	})))
	mux.Handle("POST /admin/api/v1/auth/step-up/finish", require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID         string          `json:"id"`
			Credential json.RawMessage `json:"credential"`
		}
		if !rest.FetchSite(w, r, true) || !rest.Decode(w, r, maxAdminBody, &b) {
			return
		}
		if err := h.admin.FinishStepUp(r.Context(), b.ID, b.Credential); err != nil {
			h.fail(w, r, err)
			return
		}
		rest.OK(w, map[string]any{})
	})))
}

// step is write for a dangerous route: the request must also carry a step-up bound to it.
func (h *StaffAdminHandler) step(write func(http.HandlerFunc) http.Handler) func(http.HandlerFunc) http.Handler {
	return func(fn http.HandlerFunc) http.Handler { return write(h.stepUp(fn)) }
}

// stepUp spends the request's step-up with the method, the path and the hash of the raw body bytes, then hands
// the same bytes to fn. A missing or wrong one is 403 STEP_UP_REQUIRED; the step-up is spent either way.
func (h *StaffAdminHandler) stepUp(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(stepUpHeader)
		if id == "" {
			rest.Fail(w, http.StatusForbidden, "STEP_UP_REQUIRED", "Confirm this with your passkey.")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCODBody))
		if !rest.BodyOK(w, err) {
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		sum := sha256.Sum256(body)
		if err := h.authz.ConsumeStepUp(r.Context(), id, r.Method, r.URL.Path, base64.RawURLEncoding.EncodeToString(sum[:])); err != nil {
			h.fail(w, r, err)
			return
		}
		fn(w, r)
	}
}
