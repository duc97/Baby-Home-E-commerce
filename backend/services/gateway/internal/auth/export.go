package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/rest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

// Exporter is the user service as the export needs it (user.Client).
type Exporter interface {
	ExportMyData(ctx context.Context) (*userv1.ExportMyDataResponse, error)
}

// ExportLimiter spends a token of the user's export bucket; it returns how long to wait, 0 to go
// ahead (ratelimit.Limiter, which fails open).
type ExportLimiter interface {
	AllowExport(ctx context.Context, userID string) time.Duration
}

// Export serves GET /api/v1/me/export: everything user holds about the signed-in shopper, as a
// JSON file to save. It must run inside session.Middleware (cookie or Bearer). Whether the session
// is still live is user's to say, with the token it forwards; the rate limit only fences a script.
type Export struct {
	users Exporter
	limit ExportLimiter
	log   *slog.Logger
}

// NewExport returns the handler.
func NewExport(users Exporter, limit ExportLimiter, logger *slog.Logger) *Export {
	return &Export{users: users, limit: limit, log: logging.Component(logger, "export")}
}

// ServeHTTP answers with the file or with the project's error envelope.
func (x *Export) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet { // ServeMux also routes HEAD to a GET pattern, and the whole export would run
		w.Header().Set("Allow", http.MethodGet)
		rest.Fail(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Use GET.")
		return
	}
	if !sameOrigin(w, r) { // a cross-site page can make a browser GET this, never read it; it would only spend the user's limit
		return
	}
	id := session.From(r.Context())
	switch {
	case id.Unavailable:
		rest.Fail(w, http.StatusServiceUnavailable, "UNAVAILABLE", "Try again in a moment.")
		return
	case id.UserID == "":
		rest.Fail(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Sign in again.")
		return
	}
	if wait := x.limit.AllowExport(r.Context(), id.UserID); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		rest.Fail(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many exports. Try again later.")
		return
	}
	m, err := x.users.ExportMyData(r.Context())
	switch {
	case errors.Is(err, user.ErrWrongCode): // UNAUTHENTICATED: the session was ended or the account is closed
		rest.Fail(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Sign in again.")
		return
	case errors.Is(err, context.Canceled):
		rest.Fail(w, 499, "CLIENT_CLOSED", "The request was cancelled.")
		return
	case err != nil:
		if err != user.ErrUnavailable { // shed by the breaker or the bulkhead: nothing new to say
			x.log.WarnContext(r.Context(), "export failed", "error", err)
		}
		rest.Fail(w, http.StatusServiceUnavailable, "UNAVAILABLE", "Try again in a moment.")
		return
	}
	raw, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(m)
	var body bytes.Buffer // protojson randomises its spacing on purpose; indenting it again makes the file stable and readable
	if err == nil {
		err = json.Indent(&body, raw, "", "  ")
	}
	if err != nil {
		x.log.ErrorContext(r.Context(), "export not serialised", "error", err)
		rest.Fail(w, http.StatusInternalServerError, "INTERNAL", "Something went wrong.")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="nha-be-data-export.json"`)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(body.Bytes())
}
