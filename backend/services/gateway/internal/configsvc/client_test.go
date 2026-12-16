package configsvc_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	configv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1/configv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/catalog"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/configsvc"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/user"
)

type stub struct {
	configv1connect.UnimplementedConfigAdminServiceHandler
	token   string
	entered chan struct{} // when set, PutConfig closes it on arrival and waits for release
	release chan struct{}
}

func (s *stub) PutConfig(_ context.Context, r *connect.Request[configv1.PutConfigRequest]) (*connect.Response[configv1.PutConfigResponse], error) {
	s.token = r.Header().Get(authn.StaffTokenHeader)
	if s.entered != nil {
		close(s.entered)
		<-s.release
	}
	e := connect.NewError(connect.CodeFailedPrecondition, nil)
	e.Meta().Set("Error-Reason", "VERSION_CONFLICT")
	return nil, e
}

func start(t *testing.T, s *stub) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(configv1connect.NewConfigAdminServiceHandler(s))
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL
}

// The operator's call carries the operator's token, and config's refusal reaches the staff routes with its code and
// reason: they answer 409 VERSION_CONFLICT, not a 503.
func TestAnOperatorsCallForwardsTheTokenAndKeepsConfigsRefusal(t *testing.T) {
	s := &stub{}
	c := configsvc.New(catalog.HTTPClient(), start(t, s), time.Second, 4, connect.WithInterceptors(configsvc.ForwardStaffToken()))
	_, err := c.PutConfig(user.WithStaffToken(context.Background(), "tok"), &configv1.PutConfigRequest{})
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != connect.CodeFailedPrecondition || ce.Meta().Get("Error-Reason") != "VERSION_CONFLICT" {
		t.Fatalf("%v, want config's own FAILED_PRECONDITION with its reason", err)
	}
	if s.token != "tok" {
		t.Errorf("config got the token %q", s.token)
	}
}

// Past the bulkhead a call fails at once and never reaches config.
func TestACallBeyondTheBulkheadIsShed(t *testing.T) {
	s := &stub{entered: make(chan struct{}), release: make(chan struct{})}
	c := configsvc.New(catalog.HTTPClient(), start(t, s), 5*time.Second, 1)
	done := make(chan struct{})
	go func() { defer close(done); _, _ = c.PutConfig(context.Background(), &configv1.PutConfigRequest{}) }()
	<-s.entered // the one slot is taken
	if _, err := c.GetScopeStatus(context.Background(), &configv1.GetScopeStatusRequest{}); !errors.Is(err, model.ErrShed) {
		t.Errorf("the second call: %v, want model.ErrShed", err)
	}
	close(s.release)
	<-done
}
