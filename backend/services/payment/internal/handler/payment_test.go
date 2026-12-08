package handler_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	paymentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/model"
)

type fakeUseCases struct {
	id      string
	paid    bool
	changed bool
	err     error
}

func (f *fakeUseCases) Create(context.Context, string, string, int64, time.Time, model.Buyer) (model.Payment, error) {
	return model.Payment{}, nil
}
func (f *fakeUseCases) ForOrder(context.Context, string) (model.Payment, error) {
	return model.Payment{}, nil
}
func (f *fakeUseCases) Callback(context.Context, string, string) (string, string, error) {
	return "00", "ok", nil
}
func (f *fakeUseCases) RecordCOD(context.Context, model.CODStatement) (model.CODResult, error) {
	return model.CODResult{}, nil
}
func (f *fakeUseCases) Refund(context.Context, string, string) error { return nil }
func (f *fakeUseCases) Settle(_ context.Context, id string, paid bool) (bool, error) {
	f.id, f.paid = id, paid
	return f.changed, f.err
}

func TestOnlyOrderMayCallPayment(t *testing.T) {
	procs := authn.Procedures(paymentv1.File_payment_v1_payment_proto.Services().ByName("PaymentService"))
	if len(procs) != 5 || len(handler.Allow) != 5 {
		t.Fatalf("%d procedures, %d entries: an RPC was added without an entry", len(procs), len(handler.Allow))
	}
	for _, p := range procs {
		want := "order"
		if strings.HasSuffix(p, "/HandleCallback") { // the gateway forwards the gateway's callbacks, and nothing else
			want = "gateway"
		}
		if got := handler.Allow[p]; len(got) != 1 || got[0] != want {
			t.Errorf("%s: %v, want %s only", p, got, want)
		}
	}
}

func TestTheSandboxResultIsAPostOfSuccessOrFail(t *testing.T) {
	for name, tc := range map[string]struct {
		method, path string
		changed      bool
		err          error
		want         int
		paid         bool
	}{
		"success":         {http.MethodPost, "/sandbox/pay/p1/success", true, nil, http.StatusNoContent, true},
		"fail":            {http.MethodPost, "/sandbox/pay/p1/fail", true, nil, http.StatusNoContent, false},
		"already settled": {http.MethodPost, "/sandbox/pay/p1/success", false, nil, http.StatusConflict, true},
		"bad id":          {http.MethodPost, "/sandbox/pay/p1/success", false, model.ErrInvalidArgument, http.StatusBadRequest, true},
		"another result":  {http.MethodPost, "/sandbox/pay/p1/maybe", false, nil, http.StatusNotFound, false},
		"a GET":           {http.MethodGet, "/sandbox/pay/p1/success", false, nil, http.StatusMethodNotAllowed, false},
	} {
		f := &fakeUseCases{changed: tc.changed, err: tc.err}
		rec := httptest.NewRecorder()
		handler.Sandbox(f, slog.New(slog.NewTextHandler(io.Discard, nil))).ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.want || (tc.want == http.StatusNoContent && (f.id != "p1" || f.paid != tc.paid)) {
			t.Errorf("%s: status %d (want %d), id %q paid %v", name, rec.Code, tc.want, f.id, f.paid)
		}
	}
}
