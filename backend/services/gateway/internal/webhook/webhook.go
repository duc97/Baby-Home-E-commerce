// Package webhook serves the payment gateways' callbacks. They are REST, in the gateway's own format (backend-plan.html §3.1);
// the gateway only carries them to payment, which holds the secret and decides. The route is outside the rate limiter: a
// gateway sends many callbacks from a few addresses, and a refused one is a payment nobody hears of.
package webhook

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"connectrpc.com/connect"

	paymentv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/payment/v1/paymentv1connect"
)

// maxQuery bounds what is read of a callback: VNPay's has about 20 short parameters.
const maxQuery = 4096

// Register serves GET /api/v1/webhooks/vnpay on mux.
func Register(mux *http.ServeMux, rpc paymentv1connect.PaymentServiceClient, timeout time.Duration, logger *slog.Logger) {
	mux.HandleFunc("GET /api/v1/webhooks/vnpay", func(w http.ResponseWriter, r *http.Request) {
		reply := func(code, message string) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"RspCode": code, "Message": message})
		}
		if len(r.URL.RawQuery) > maxQuery {
			reply("99", "Unknown error")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		res, err := rpc.HandleCallback(ctx, connect.NewRequest(&paymentv1.HandleCallbackRequest{Provider: "vnpay", RawQuery: r.URL.RawQuery}))
		if err != nil { // not recorded: "99" makes VNPay send it again
			logger.ErrorContext(r.Context(), "vnpay callback not handled", "error", err)
			reply("99", "Unknown error")
			return
		}
		reply(res.Msg.GetRspCode(), res.Msg.GetMessage())
	})
}
