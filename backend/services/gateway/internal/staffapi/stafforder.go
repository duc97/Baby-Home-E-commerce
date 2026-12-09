package staffapi

import (
	"context"
	"net/http"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	orderv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/order/v1"
)

// maxCODBody holds a statement of 1000 lines (about 75 bytes each as JSON) with room to spare.
const maxCODBody = 128 << 10

// StaffOrders is the staff order API as these routes need it (order.Client made for staff calls): the bodies are the
// proto messages of order.v1.OrderAdminService in JSON form, and the order id of the path overrides the body's.
type StaffOrders interface {
	CancelOrder(ctx context.Context, r *orderv1.CancelOrderRequest) (*orderv1.CancelOrderResponse, error)
	CreateShipment(ctx context.Context, r *orderv1.CreateShipmentRequest) (*orderv1.CreateShipmentResponse, error)
	RecordShipmentEvent(ctx context.Context, r *orderv1.RecordShipmentEventRequest) (*orderv1.RecordShipmentEventResponse, error)
	ListOrders(ctx context.Context, r *orderv1.ListOrdersRequest) (*orderv1.ListOrdersResponse, error)
	GetOrder(ctx context.Context, r *orderv1.GetOrderRequest) (*orderv1.GetOrderResponse, error)
	GetOrderContact(ctx context.Context, r *orderv1.GetOrderContactRequest) (*orderv1.GetOrderContactResponse, error)
	ImportCODStatement(ctx context.Context, r *orderv1.ImportCODStatementRequest) (*orderv1.ImportCODStatementResponse, error)
}

// WithOrders adds the order routes to the handler.
func (h *StaffAdminHandler) WithOrders(o StaffOrders) *StaffAdminHandler {
	h.orders = o
	return h
}

func (h *StaffAdminHandler) registerOrders(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	read, write := h.routes(require)
	step := h.step(write)
	mux.Handle("GET /admin/api/v1/orders", read(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		answer[*orderv1.ListOrdersResponse](h, w, r)(h.orders.ListOrders(r.Context(), &orderv1.ListOrdersRequest{Status: q.Get("status"), PageToken: q.Get("pageToken")}))
	}))
	mux.Handle("GET /admin/api/v1/orders/{id}", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*orderv1.GetOrderResponse](h, w, r)(h.orders.GetOrder(r.Context(), &orderv1.GetOrderRequest{Id: r.PathValue("id")}))
	}))
	mux.Handle("POST /admin/api/v1/orders/{id}/contact", write(func(w http.ResponseWriter, r *http.Request) {
		if !h.spent(w, r, true) {
			telemetry.Count(r.Context(), "pii_reveal_total", "entity", "order")
			answer[*orderv1.GetOrderContactResponse](h, w, r)(h.orders.GetOrderContact(r.Context(), &orderv1.GetOrderContactRequest{Id: r.PathValue("id")}))
		}
	}))
	mux.Handle("POST /admin/api/v1/orders/{id}/cancel", step(change(h, maxAdminBody, func() *orderv1.CancelOrderRequest { return &orderv1.CancelOrderRequest{} },
		func(m *orderv1.CancelOrderRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.orders.CancelOrder)))
	mux.Handle("POST /admin/api/v1/orders/{id}/shipments", write(change(h, maxAdminBody, func() *orderv1.CreateShipmentRequest { return &orderv1.CreateShipmentRequest{} },
		func(m *orderv1.CreateShipmentRequest, r *http.Request) { m.OrderId = r.PathValue("id") }, h.orders.CreateShipment)))
	mux.Handle("POST /admin/api/v1/cod-statements", step(change(h, maxCODBody, func() *orderv1.ImportCODStatementRequest { return &orderv1.ImportCODStatementRequest{} },
		nil, h.orders.ImportCODStatement)))
	mux.Handle("POST /admin/api/v1/shipment-events", write(change(h, maxAdminBody, func() *orderv1.RecordShipmentEventRequest { return &orderv1.RecordShipmentEventRequest{} },
		nil, h.orders.RecordShipmentEvent)))
}
