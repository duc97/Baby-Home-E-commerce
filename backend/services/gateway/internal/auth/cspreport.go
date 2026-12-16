package auth

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/rest"
)

const maxCSPReport = 8 << 10

// CSPReportLimiter spends a token of the caller's report bucket; it returns how long to wait, 0 to go ahead.
type CSPReportLimiter interface {
	AllowCSPReport(r *http.Request) time.Duration
}

// CSPReport serves POST /api/v1/csp-report, where browsers send Content-Security-Policy violation reports
// (docs/admin-security-plan.html P1). The decoder shared by the API only takes application/json; reports come as
// application/csp-report or application/reports+json. The body is untrusted and never logged: it only moves
// csp_violation_total{directive}, whose directive is cut down to a known name so a script cannot mint label values.
type CSPReport struct{ limit CSPReportLimiter }

// NewCSPReport returns the handler.
func NewCSPReport(limit CSPReportLimiter) *CSPReport {
	return &CSPReport{limit: limit}
}

var cspDirectives = map[string]bool{
	"script-src": true, "style-src": true, "img-src": true, "font-src": true, "connect-src": true,
	"frame-src": true, "object-src": true, "base-uri": true, "form-action": true, "frame-ancestors": true,
	"default-src": true, "require-trusted-types-for": true,
}

// ServeHTTP always answers 204: a browser does not retry, and a reply must not tell a prober what was counted.
func (h *CSPReport) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		rest.Fail(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Use POST.")
		return
	}
	defer w.WriteHeader(http.StatusNoContent)
	if h.limit.AllowCSPReport(r) > 0 {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxCSPReport+1))
	if err != nil || len(body) > maxCSPReport {
		return
	}
	for _, d := range violatedDirectives(body) {
		telemetry.Count(r.Context(), "csp_violation_total", "directive", d)
	}
}

// violatedDirectives reads both report formats: {"csp-report":{"effective-directive":…}} and
// [{"type":"csp-violation","body":{"effectiveDirective":…}}]. Unknown or missing names count as "other".
func violatedDirectives(body []byte) []string {
	var legacy struct {
		Report struct {
			Directive string `json:"effective-directive"`
		} `json:"csp-report"`
	}
	var modern []struct {
		Body struct {
			Directive string `json:"effectiveDirective"`
		} `json:"body"`
	}
	var names []string
	if json.Unmarshal(body, &legacy) == nil && legacy.Report.Directive != "" {
		names = append(names, legacy.Report.Directive)
	} else if json.Unmarshal(body, &modern) == nil {
		for _, m := range modern {
			names = append(names, m.Body.Directive)
		}
	} else {
		names = append(names, "")
	}
	for i, n := range names {
		if !cspDirectives[n] {
			names[i] = "other"
		}
	}
	return names
}
