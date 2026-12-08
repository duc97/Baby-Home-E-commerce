package content_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	contentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/content/v1/contentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/catalog"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/content"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

type adminStub struct {
	contentv1connect.UnimplementedContentAdminServiceHandler
	token string
}

func (s *adminStub) SetArticleStatus(_ context.Context, r *connect.Request[contentv1.SetArticleStatusRequest]) (*connect.Response[contentv1.SetArticleStatusResponse], error) {
	s.token = r.Header().Get(authn.StaffTokenHeader)
	e := connect.NewError(connect.CodeFailedPrecondition, nil)
	e.Meta().Set("Error-Reason", "VERSION_CONFLICT")
	return nil, e
}

// The editors' calls carry the editor's token, and a refusal reaches the staff routes as content's own error with its reason:
// the shoppers' mapError would turn it into "unavailable", and every refusal into a 503.
func TestAnEditorsCallForwardsTheTokenAndKeepsContentsRefusal(t *testing.T) {
	s := &adminStub{}
	mux := http.NewServeMux()
	mux.Handle(contentv1connect.NewContentAdminServiceHandler(s))
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	c := content.New(catalog.HTTPClient(), srv.URL, time.Second, content.Resilience{MaxInFlight: 4, Logger: slog.New(slog.DiscardHandler)}, connect.WithInterceptors(content.ForwardStaffToken()))

	_, err := c.SetArticleStatus(user.WithStaffToken(context.Background(), "tok"), &contentv1.SetArticleStatusRequest{})
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != connect.CodeFailedPrecondition || ce.Meta().Get("Error-Reason") != "VERSION_CONFLICT" {
		t.Fatalf("%v, want content's own FAILED_PRECONDITION with its reason", err)
	}
	if s.token != "tok" {
		t.Errorf("content got the token %q", s.token)
	}
}
