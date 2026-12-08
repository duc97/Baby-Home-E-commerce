package order_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1/orderv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/order"
)

type stub struct {
	orderv1connect.UnimplementedOrderServiceHandler
	token string
	req   *orderv1.CheckPurchaseRequest
	err   error
}

func (s *stub) CheckPurchase(_ context.Context, req *connect.Request[orderv1.CheckPurchaseRequest]) (*connect.Response[orderv1.CheckPurchaseResponse], error) {
	s.token, s.req = req.Header().Get(authn.UserTokenHeader), req.Msg
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(&orderv1.CheckPurchaseResponse{}), nil
}

// refused is what order answers when it does not trust catalog's service token.
func refused() *connect.Error {
	e := connect.NewError(connect.CodeUnauthenticated, nil)
	e.Meta().Set(authn.RefusedHeader, "refused")
	return e
}

func client(t *testing.T, s *stub, timeout time.Duration) *order.Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(orderv1connect.NewOrderServiceHandler(s))
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return order.New(srv.Client(), srv.URL, timeout)
}

func TestThePurchaseIsCheckedWithTheShoppersToken(t *testing.T) {
	s := &stub{}
	if err := client(t, s, time.Second).CheckPurchase(context.Background(), "the-token", "o1", "p1"); err != nil || s.token != "the-token" || s.req.GetOrderId() != "o1" || s.req.GetProductId() != "p1" {
		t.Errorf("%v, token %q, %v", err, s.token, s.req)
	}
}

func TestOrdersAnswersBecomeTheModelsErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		err  *connect.Error
		want error
	}{
		"not bought":            {connect.NewError(connect.CodeNotFound, nil), model.ErrNotFound},
		"token refused":         {connect.NewError(connect.CodeUnauthenticated, nil), model.ErrUnauthenticated},
		"service token refused": {refused(), model.ErrRetryable},
		"a bad id":              {connect.NewError(connect.CodeInvalidArgument, nil), model.ErrInvalidArgument},
		"down":                  {connect.NewError(connect.CodeUnavailable, nil), model.ErrRetryable},
		"internal":              {connect.NewError(connect.CodeInternal, nil), model.ErrRetryable},
	} {
		if err := client(t, &stub{err: tc.err}, time.Second).CheckPurchase(context.Background(), "t", "o", "p"); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}
