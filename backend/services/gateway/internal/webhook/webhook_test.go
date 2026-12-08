package webhook_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	paymentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1/paymentv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/webhook"
)

type fakePayment struct {
	paymentv1connect.PaymentServiceClient
	got  *paymentv1.HandleCallbackRequest
	code string
	err  error
}

func (f *fakePayment) HandleCallback(_ context.Context, req *connect.Request[paymentv1.HandleCallbackRequest]) (*connect.Response[paymentv1.HandleCallbackResponse], error) {
	f.got = req.Msg
	return connect.NewResponse(&paymentv1.HandleCallbackResponse{RspCode: f.code, Message: "m"}), f.err
}

func TestTheCallbackIsCarriedToPaymentAndAnsweredInVNPaysFormat(t *testing.T) {
	serve := func(f *fakePayment, target string) string {
		mux := http.NewServeMux()
		webhook.Register(mux, f, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		return strings.TrimSpace(w.Body.String())
	}
	f := &fakePayment{code: "00"}
	if body := serve(f, "/api/v1/webhooks/vnpay?vnp_TxnRef=a%20b&vnp_SecureHash=x"); body != `{"Message":"m","RspCode":"00"}` || f.got.GetRawQuery() != "vnp_TxnRef=a%20b&vnp_SecureHash=x" || f.got.GetProvider() != "vnpay" {
		t.Errorf("body %s, request %+v", body, f.got)
	}
	if body := serve(&fakePayment{err: errors.New("down")}, "/api/v1/webhooks/vnpay?a=b"); !strings.Contains(body, `"RspCode":"99"`) {
		t.Errorf("a failure must make VNPay send it again: %s", body)
	}
	big := &fakePayment{code: "00"}
	if body := serve(big, "/api/v1/webhooks/vnpay?x="+strings.Repeat("a", 5000)); !strings.Contains(body, `"RspCode":"99"`) || big.got != nil {
		t.Errorf("an oversized query reached payment: %s", body)
	}
}
