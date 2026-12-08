// Package handler serves payment.v1.PaymentService over connect-go, and the dev sandbox's result
// endpoint: parse, call the service, map the result or the error. No business logic.
package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	paymentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1/paymentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/service"
)

// Allow says which callers may call what (go-common/authn): only order calls payment. Default deny.
var Allow = authn.Allow{
	paymentv1connect.PaymentServiceCreatePaymentProcedure:      {"order"},
	paymentv1connect.PaymentServiceGetOrderPaymentProcedure:    {"order"},
	paymentv1connect.PaymentServiceRefundProcedure:             {"order"},
	paymentv1connect.PaymentServiceHandleCallbackProcedure:     {"gateway"},
	paymentv1connect.PaymentServiceRecordCODStatementProcedure: {"order"},
}

// UseCases is what the handler needs from the service layer — declared here, by its consumer.
type UseCases interface {
	Create(ctx context.Context, orderID, method string, amount int64, expires time.Time, buyer model.Buyer) (model.Payment, error)
	ForOrder(ctx context.Context, orderID string) (model.Payment, error)
	Refund(ctx context.Context, id, reason string) error
	Settle(ctx context.Context, id string, paid bool) (bool, error)
	Callback(ctx context.Context, provider, rawQuery string) (code, message string, err error)
	RecordCOD(ctx context.Context, s model.CODStatement) (model.CODResult, error)
}

// Server implements payment.v1.PaymentService.
type Server struct {
	uc  UseCases
	log *slog.Logger
}

var _ paymentv1connect.PaymentServiceHandler = (*Server)(nil)

// NewServer returns the handler.
func NewServer(uc UseCases, logger *slog.Logger) *Server { return &Server{uc: uc, log: logger} }

// CreatePayment implements PaymentService.CreatePayment.
func (s *Server) CreatePayment(ctx context.Context, req *connect.Request[paymentv1.CreatePaymentRequest]) (*connect.Response[paymentv1.CreatePaymentResponse], error) {
	m := req.Msg
	p, err := s.uc.Create(ctx, m.GetOrderId(), m.GetMethod(), m.GetAmountVnd(), m.GetExpiresAt().AsTime(), model.Buyer{IP: m.GetClientIp(), Locale: m.GetLocale()})
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&paymentv1.CreatePaymentResponse{Payment: msg(p)}), nil
}

// GetOrderPayment implements PaymentService.GetOrderPayment.
func (s *Server) GetOrderPayment(ctx context.Context, req *connect.Request[paymentv1.GetOrderPaymentRequest]) (*connect.Response[paymentv1.GetOrderPaymentResponse], error) {
	p, err := s.uc.ForOrder(ctx, req.Msg.GetOrderId())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&paymentv1.GetOrderPaymentResponse{Payment: msg(p)}), nil
}

// Refund implements PaymentService.Refund.
func (s *Server) Refund(ctx context.Context, req *connect.Request[paymentv1.RefundRequest]) (*connect.Response[paymentv1.RefundResponse], error) {
	if err := s.uc.Refund(ctx, req.Msg.GetPaymentId(), req.Msg.GetReason()); err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&paymentv1.RefundResponse{}), nil
}

// HandleCallback implements PaymentService.HandleCallback.
func (s *Server) HandleCallback(ctx context.Context, req *connect.Request[paymentv1.HandleCallbackRequest]) (*connect.Response[paymentv1.HandleCallbackResponse], error) {
	code, message, err := s.uc.Callback(ctx, req.Msg.GetProvider(), req.Msg.GetRawQuery())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&paymentv1.HandleCallbackResponse{RspCode: code, Message: message}), nil
}

// RecordCODStatement implements PaymentService.RecordCODStatement.
func (s *Server) RecordCODStatement(ctx context.Context, req *connect.Request[paymentv1.RecordCODStatementRequest]) (*connect.Response[paymentv1.RecordCODStatementResponse], error) {
	m := req.Msg
	st := model.CODStatement{Staff: m.GetStaffId(), Carrier: m.GetCarrier(), Ref: m.GetStatementRef(), Start: m.GetPeriodStart(), End: m.GetPeriodEnd(), Total: m.GetTotalAmount()}
	for _, l := range m.GetLines() {
		st.Lines = append(st.Lines, model.CODLine{OrderID: l.GetOrderId(), Amount: l.GetAmount()})
	}
	res, err := s.uc.RecordCOD(ctx, st)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	out := &paymentv1.RecordCODStatementResponse{StatementId: res.ID, AlreadyImported: res.Already}
	for _, o := range res.Orders {
		out.Results = append(out.Results, &paymentv1.CODResult{OrderId: o.OrderID, Outcome: o.Outcome, Expected: o.Expected, Settled: o.Settled})
	}
	return connect.NewResponse(out), nil
}

func msg(p model.Payment) *paymentv1.Payment {
	return &paymentv1.Payment{Id: p.ID, Status: p.Status, AmountVnd: p.Amount, RedirectUrl: p.RedirectURL}
}

// Sandbox serves POST <service.SandboxPath>{id}/success|fail: the sandbox shopper's result. It is for
// dev only (main refuses to register it anywhere else) and sits on the internal port.
func Sandbox(uc UseCases, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+service.SandboxPath+"{id}/{result}", func(w http.ResponseWriter, r *http.Request) {
		result := r.PathValue("result")
		if result != "success" && result != "fail" {
			http.NotFound(w, r)
			return
		}
		changed, err := uc.Settle(r.Context(), r.PathValue("id"), result == "success")
		switch {
		case errors.Is(err, model.ErrInvalidArgument):
			http.Error(w, "bad payment id", http.StatusBadRequest)
		case err != nil:
			logger.ErrorContext(r.Context(), "sandbox result failed", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		case !changed:
			http.Error(w, "the payment is not open", http.StatusConflict)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	return mux
}

// toConnect maps a service error to a connect error; anything unnamed is logged and answered as INTERNAL.
func (s *Server) toConnect(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, model.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, model.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, errors.New("not found"))
	case errors.Is(err, model.ErrConflict), errors.Is(err, model.ErrStatementConflict):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, errors.New("request canceled"))
	case errors.Is(err, context.DeadlineExceeded), postgres.Unreachable(err):
		s.log.WarnContext(ctx, "payment rpc: unavailable", "error", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("unavailable"))
	default:
		s.log.ErrorContext(ctx, "payment rpc failed", "error", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}
