package payment_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	paymentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1/paymentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/payment"
)

type stub struct {
	paymentv1connect.UnimplementedPaymentServiceHandler
	err error
	got *paymentv1.RecordCODStatementRequest
}

func (s *stub) RecordCODStatement(_ context.Context, r *connect.Request[paymentv1.RecordCODStatementRequest]) (*connect.Response[paymentv1.RecordCODStatementResponse], error) {
	s.got = r.Msg
	return connect.NewResponse(&paymentv1.RecordCODStatementResponse{StatementId: "s1", Results: []*paymentv1.CODResult{{OrderId: "o1", Outcome: "SHORT", Expected: 5, Settled: 3}}}), s.err
}

func TestRecordCODMapsAConflictToItsReasonAndAnythingElseToUnavailable(t *testing.T) {
	s := &stub{}
	mux := http.NewServeMux()
	mux.Handle(paymentv1connect.NewPaymentServiceHandler(s))
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	client := &http.Client{Transport: &http.Transport{Protocols: protocols}}
	c := payment.New(client, srv.URL, 2*time.Second)
	st := model.CODStatement{Carrier: "GHN", Ref: "R", Start: "2026-10-01", End: "2026-10-02", Total: 3}

	rec, err := c.RecordCOD(context.Background(), "staff", st, []model.CODLine{{OrderID: "o1", Amount: 3}})
	if err != nil || rec.ID != "s1" || len(rec.Orders) != 1 || rec.Orders[0].Outcome != "SHORT" || rec.Orders[0].Settled != 3 || s.got.GetStaffId() != "staff" || len(s.got.GetLines()) != 1 {
		t.Fatalf("%+v, %v, %v", rec, err, s.got)
	}
	s.err = connect.NewError(connect.CodeFailedPrecondition, nil)
	if _, err := c.RecordCOD(context.Background(), "staff", st, nil); !errors.Is(err, model.ErrStatementConflict) || errors.Is(err, model.ErrUnavailable) {
		t.Errorf("a conflict: %v", err)
	}
	s.err = connect.NewError(connect.CodeInternal, nil)
	if _, err := c.RecordCOD(context.Background(), "staff", st, nil); !errors.Is(err, model.ErrUnavailable) {
		t.Errorf("another failure: %v", err)
	}
}
