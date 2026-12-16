package staffapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/rest"
)

// Catalog admin routes (B4.7a), on the staff-api listener: products, translations, variant axes and SKUs.
// The bodies are the proto messages of catalog.v1.CatalogAdminService in their JSON form (lowerCamelCase;
// 64-bit numbers, the prices, are strings both ways), the answer is the product as the admin sees it.
// A request is let through only by RequireStaff (a valid admin token in the cookie), then by user (the
// session is live, the roles still held: AuthorizeStaff), and catalog checks the token's ADMIN role again.
const (
	catalogRoute   = "/admin/api/v1/catalog/"
	maxProductBody = 512 << 10 // a product with its descriptions, axes and attributes; every other body is maxAdminBody
)

// StaffCatalog is the catalog admin service as these routes need it (catalog.Client made for staff calls).
type StaffCatalog interface {
	GetAdminProduct(ctx context.Context, r *catalogv1.GetAdminProductRequest) (*catalogv1.AdminProduct, error)
	ListAdminProducts(ctx context.Context, r *catalogv1.ListAdminProductsRequest) (*catalogv1.ListAdminProductsResponse, error)
	ListAdminSkus(ctx context.Context, r *catalogv1.ListAdminSkusRequest) (*catalogv1.ListAdminSkusResponse, error)
	ListAdminTaxonomy(ctx context.Context, r *catalogv1.ListAdminTaxonomyRequest) (*catalogv1.ListAdminTaxonomyResponse, error)
	CreateProduct(ctx context.Context, r *catalogv1.CreateProductRequest) (*catalogv1.AdminProduct, error)
	UpdateProduct(ctx context.Context, r *catalogv1.UpdateProductRequest) (*catalogv1.AdminProduct, error)
	SetProductStatus(ctx context.Context, r *catalogv1.SetProductStatusRequest) (*catalogv1.AdminProduct, error)
	AddOptionValue(ctx context.Context, r *catalogv1.AddOptionValueRequest) (*catalogv1.AdminProduct, error)
	AddSku(ctx context.Context, r *catalogv1.AddSkuRequest) (*catalogv1.AdminProduct, error)
	UpdateSku(ctx context.Context, r *catalogv1.UpdateSkuRequest) (*catalogv1.AdminProduct, error)
	SetSkuPrice(ctx context.Context, r *catalogv1.SetSkuPriceRequest) (*catalogv1.AdminProduct, error)
	ListPriceApprovals(ctx context.Context, r *catalogv1.ListPriceApprovalsRequest) (*catalogv1.ListPriceApprovalsResponse, error)
	ApprovePriceChange(ctx context.Context, r *catalogv1.ApprovePriceChangeRequest) (*catalogv1.ApprovePriceChangeResponse, error)
	RejectPriceChange(ctx context.Context, r *catalogv1.RejectPriceChangeRequest) (*catalogv1.RejectPriceChangeResponse, error)
	CreatePriceSchedule(ctx context.Context, r *catalogv1.CreatePriceScheduleRequest) (*catalogv1.AdminProduct, error)
	EndPriceSchedule(ctx context.Context, r *catalogv1.EndPriceScheduleRequest) (*catalogv1.AdminProduct, error)
	CreateBundle(ctx context.Context, r *catalogv1.CreateBundleRequest) (*catalogv1.AdminProduct, error)
	GetProductStock(ctx context.Context, r *catalogv1.GetProductStockRequest) (*catalogv1.GetProductStockResponse, error)
	ReceiveStock(ctx context.Context, r *catalogv1.ReceiveStockRequest) (*catalogv1.ReceiveStockResponse, error)
	AdjustStock(ctx context.Context, r *catalogv1.AdjustStockRequest) (*catalogv1.AdjustStockResponse, error)
	ListPendingReviews(ctx context.Context, r *catalogv1.ListPendingReviewsRequest) (*catalogv1.ListPendingReviewsResponse, error)
	SetReviewStatus(ctx context.Context, r *catalogv1.SetReviewStatusRequest) (*catalogv1.SetReviewStatusResponse, error)
}

// catalogReasons are the reasons catalog gives for a refusal, with the status and the fixed message they
// are answered with. A reason not listed here is never echoed.
var catalogReasons = map[string]struct {
	status  int
	message string
}{
	"SLUG_TAKEN":              {http.StatusConflict, "Another item has this slug."},
	"ORDER_NOT_CANCELLABLE":   {http.StatusConflict, "Only a confirmed order can be cancelled."}, // order's, answered the same way
	"ORDER_HAS_SHIPMENT":      {http.StatusConflict, "Cancel the shipment first."},
	"ORDER_NOT_SHIPPABLE":     {http.StatusConflict, "Only a confirmed order can be shipped."},
	"SHIPMENT_EXISTS":         {http.StatusConflict, "This order already has a live shipment."},
	"TRACKING_TAKEN":          {http.StatusConflict, "Another live shipment has this tracking code."},
	"STATEMENT_CONFLICT":      {http.StatusConflict, "A statement with this reference was recorded with other content."},
	"NO_LIVE_SHIPMENT":        {http.StatusConflict, "No live shipment has this tracking code."},
	"SHIPMENT_IN_PROGRESS":    {http.StatusConflict, "A shipment the carrier has picked up cannot be cancelled."},
	"SKU_CODE_TAKEN":          {http.StatusConflict, "Another SKU has this code."},
	"BARCODE_TAKEN":           {http.StatusConflict, "Another SKU has this barcode."},
	"DUPLICATE_COMBINATION":   {http.StatusConflict, "A SKU with these values exists."},
	"VERSION_CONFLICT":        {http.StatusConflict, "It was changed by someone else. Reload it."},
	"DEVICE_EXISTS":           {http.StatusConflict, "That device id is taken: a lost token needs a new device id."},
	"SCHEMA_TOO_NEW":          {http.StatusConflict, "A device of this scope does not understand that schema version yet."},
	"LAST_ACTIVE_SKU":         {http.StatusConflict, "An active product keeps at least one active SKU."},
	"ACTIVATION_REQUIREMENTS": {http.StatusConflict, "A product needs an English translation and an active SKU to go live."},
	"SCHEDULE_OVERLAP":        {http.StatusConflict, "Another price schedule of this SKU overlaps that period."},
	"STOCK_REF_REUSED":        {http.StatusConflict, "That receipt or count id was used for different lines."},
	"LOT_EXPIRY_MISMATCH":     {http.StatusConflict, "A lot with this number was received with another expiry date."},
	"STOCK_CHANGED":           {http.StatusConflict, "The stock changed while it was counted. Count again."},
	"BELOW_RESERVED":          {http.StatusConflict, "The count would go below what orders have reserved."},
	"SCHEDULE_ABOVE_PRICE":    {http.StatusConflict, "A price schedule of this SKU would be at or above the new price. End it first."},
	"LARGE_PRICE_CHANGE":      {http.StatusConflict, "The new price is more than 50% above the old one. Confirm to apply it."},
	"OWN_REQUEST":             {http.StatusConflict, "Another admin must decide on your request."},
	"PROMOTION_RESTRICTED":    {http.StatusConflict, "This product cannot be put on a promotion."},
	"ACTIVE_SCHEDULES":        {http.StatusConflict, "End the product's price schedules first."},
	"BUNDLE_RESTRICTED":       {http.StatusConflict, "A combo of an unrestricted product cannot contain a promotion-restricted product."},
	"IN_ACTIVE_BUNDLE":        {http.StatusConflict, "An active combo uses this SKU. Deactivate the combo first."},
	"INVALID_TRANSITION":      {http.StatusBadRequest, "It cannot move to that status."},
	"SLUG_REQUIRED":           {http.StatusBadRequest, "The name has no letters to make a slug from."},
	// The promotion API of order (PROMOTION_RESTRICTED above is shared: the same words fit a gift rule).
	"CODE_TAKEN":           {http.StatusConflict, "Another voucher has this code, now or before."},
	"VOUCHER_ID_REUSED":    {http.StatusConflict, "That voucher id was used for a different voucher."},
	"GIFT_RULE_ID_REUSED":  {http.StatusConflict, "That gift rule id was used for a different rule."},
	"USAGE_LIMIT_DECREASE": {http.StatusConflict, "The limit on uses can only go up, and only when there is one."},
	"VOUCHER_PUBLIC":       {http.StatusConflict, "Only a private voucher is given to customers."},
	"VOUCHER_ENDED":        {http.StatusConflict, "The voucher has ended."},
	"SELF_ASSIGNMENT":      {http.StatusConflict, "A voucher cannot be given to yourself."},
	"KIND_NOT_SUPPORTED":   {http.StatusConflict, "That kind of voucher cannot be made yet."},
	"TOO_MANY_GIFT_RULES":  {http.StatusConflict, "Too many different gifts are in force or scheduled. End a rule first."},
	"SKU_NOT_FOUND":        {http.StatusConflict, "No such SKU."},
	"FLASH_SALE_ID_REUSED": {http.StatusConflict, "That flash sale id was used for a different sale."},
	"SALE_PRICE_NOT_LOWER": {http.StatusConflict, "A sale price must be lower than the regular price."},
}

// routes returns the two ways to guard a route: read (a session that is still live) and write (also strict
// same-origin, PATCH too; a refused request never spends a user call).
func (h *StaffAdminHandler) routes(require func(http.Handler) http.Handler) (read, write func(http.HandlerFunc) http.Handler) {
	read = func(fn http.HandlerFunc) http.Handler {
		return require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !h.spent(w, r, false) {
				h.authorized(fn).ServeHTTP(w, r)
			}
		}))
	}
	write = func(fn http.HandlerFunc) http.Handler {
		return require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rest.FetchSite(w, r, true) && rest.IsJSON(w, r) && !h.limited(w, r, "write", StaffReadLimiter.AllowStaffWrite) {
				h.authorized(fn).ServeHTTP(w, r)
			}
		}))
	}
	return read, write
}

func (h *StaffAdminHandler) registerCatalog(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	read, write := h.routes(require)
	step := h.step(write)
	mux.Handle("GET "+catalogRoute+"products", read(func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		answer[*catalogv1.ListAdminProductsResponse](h, w, r)(h.catalog.ListAdminProducts(r.Context(), &catalogv1.ListAdminProductsRequest{Statuses: v["status"], Q: v.Get("q"), PageToken: v.Get("pageToken"),
			BrandId: v.Get("brandId"), CategoryId: v.Get("categoryId"), OnlyOutOfStock: v.Get("outOfStock") == "true"}))
	}))
	mux.Handle("GET "+catalogRoute+"taxonomy", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*catalogv1.ListAdminTaxonomyResponse](h, w, r)(h.catalog.ListAdminTaxonomy(r.Context(), &catalogv1.ListAdminTaxonomyRequest{}))
	}))
	mux.Handle("GET "+catalogRoute+"skus", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*catalogv1.ListAdminSkusResponse](h, w, r)(h.catalog.ListAdminSkus(r.Context(), &catalogv1.ListAdminSkusRequest{Q: r.URL.Query().Get("q")}))
	}))
	mux.Handle("GET "+catalogRoute+"products/{id}", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*catalogv1.AdminProduct](h, w, r)(h.catalog.GetAdminProduct(r.Context(), &catalogv1.GetAdminProductRequest{Id: r.PathValue("id")}))
	}))
	mux.Handle("GET "+catalogRoute+"products/{id}/inventory", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*catalogv1.GetProductStockResponse](h, w, r)(h.catalog.GetProductStock(r.Context(), &catalogv1.GetProductStockRequest{ProductId: r.PathValue("id")}))
	}))
	mux.Handle("GET "+catalogRoute+"price-approvals", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*catalogv1.ListPriceApprovalsResponse](h, w, r)(h.catalog.ListPriceApprovals(r.Context(), &catalogv1.ListPriceApprovalsRequest{}))
	}))
	mux.Handle("GET "+catalogRoute+"reviews/pending", read(func(w http.ResponseWriter, r *http.Request) {
		answer[*catalogv1.ListPendingReviewsResponse](h, w, r)(h.catalog.ListPendingReviews(r.Context(), &catalogv1.ListPendingReviewsRequest{PageToken: r.URL.Query().Get("pageToken")}))
	}))
	mux.Handle("POST "+catalogRoute+"reviews/{id}/status", write(change(h, maxAdminBody, func() *catalogv1.SetReviewStatusRequest { return &catalogv1.SetReviewStatusRequest{} },
		func(m *catalogv1.SetReviewStatusRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.catalog.SetReviewStatus)))
	mux.Handle("POST "+catalogRoute+"inventory/receipts", write(change(h, maxAdminBody, func() *catalogv1.ReceiveStockRequest { return &catalogv1.ReceiveStockRequest{} }, nil, h.catalog.ReceiveStock)))
	mux.Handle("POST "+catalogRoute+"inventory/adjustments", step(change(h, maxAdminBody, func() *catalogv1.AdjustStockRequest { return &catalogv1.AdjustStockRequest{} }, nil, h.catalog.AdjustStock)))
	mux.Handle("POST "+catalogRoute+"products", write(change(h, maxProductBody, func() *catalogv1.CreateProductRequest { return &catalogv1.CreateProductRequest{} }, nil, h.catalog.CreateProduct)))
	mux.Handle("PATCH "+catalogRoute+"products/{id}", write(change(h, maxProductBody, func() *catalogv1.UpdateProductRequest { return &catalogv1.UpdateProductRequest{} },
		func(m *catalogv1.UpdateProductRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.catalog.UpdateProduct)))
	mux.Handle("POST "+catalogRoute+"products/{id}/status", write(change(h, maxAdminBody, func() *catalogv1.SetProductStatusRequest { return &catalogv1.SetProductStatusRequest{} },
		func(m *catalogv1.SetProductStatusRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.catalog.SetProductStatus)))
	mux.Handle("POST "+catalogRoute+"products/{id}/options/{optionId}/values", write(change(h, maxAdminBody, func() *catalogv1.AddOptionValueRequest { return &catalogv1.AddOptionValueRequest{} },
		func(m *catalogv1.AddOptionValueRequest, r *http.Request) {
			m.ProductId, m.OptionId = r.PathValue("id"), r.PathValue("optionId")
		}, h.catalog.AddOptionValue)))
	mux.Handle("POST "+catalogRoute+"products/{id}/skus", write(change(h, maxAdminBody, func() *catalogv1.AddSkuRequest { return &catalogv1.AddSkuRequest{} },
		func(m *catalogv1.AddSkuRequest, r *http.Request) { m.ProductId = r.PathValue("id") }, h.catalog.AddSku)))
	mux.Handle("PATCH "+catalogRoute+"products/{id}/skus/{skuId}", write(change(h, maxAdminBody, func() *catalogv1.UpdateSkuRequest { return &catalogv1.UpdateSkuRequest{} },
		func(m *catalogv1.UpdateSkuRequest, r *http.Request) {
			m.ProductId, m.SkuId = r.PathValue("id"), r.PathValue("skuId")
		}, h.catalog.UpdateSku)))
	mux.Handle("POST "+catalogRoute+"products/{id}/skus/{skuId}/price", step(change(h, maxAdminBody, func() *catalogv1.SetSkuPriceRequest { return &catalogv1.SetSkuPriceRequest{} },
		func(m *catalogv1.SetSkuPriceRequest, r *http.Request) {
			m.ProductId, m.SkuId = r.PathValue("id"), r.PathValue("skuId")
		}, h.catalog.SetSkuPrice)))
	mux.Handle("POST "+catalogRoute+"price-approvals/{id}/approve", step(h.requesterHoldsAdmin(h.priceRequester, change(h, maxEmptyBody, func() *catalogv1.ApprovePriceChangeRequest { return &catalogv1.ApprovePriceChangeRequest{} },
		func(m *catalogv1.ApprovePriceChangeRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.catalog.ApprovePriceChange))))
	mux.Handle("POST "+catalogRoute+"price-approvals/{id}/reject", step(change(h, maxEmptyBody, func() *catalogv1.RejectPriceChangeRequest { return &catalogv1.RejectPriceChangeRequest{} },
		func(m *catalogv1.RejectPriceChangeRequest, r *http.Request) { m.Id = r.PathValue("id") }, h.catalog.RejectPriceChange)))
	mux.Handle("POST "+catalogRoute+"products/{id}/skus/{skuId}/schedules", step(change(h, maxAdminBody, func() *catalogv1.CreatePriceScheduleRequest { return &catalogv1.CreatePriceScheduleRequest{} },
		func(m *catalogv1.CreatePriceScheduleRequest, r *http.Request) {
			m.ProductId, m.SkuId = r.PathValue("id"), r.PathValue("skuId")
		}, h.catalog.CreatePriceSchedule)))
	mux.Handle("POST "+catalogRoute+"products/{id}/skus/{skuId}/schedules/{scheduleId}/end", step(change(h, maxAdminBody, func() *catalogv1.EndPriceScheduleRequest { return &catalogv1.EndPriceScheduleRequest{} },
		func(m *catalogv1.EndPriceScheduleRequest, r *http.Request) {
			m.ProductId, m.SkuId, m.ScheduleId = r.PathValue("id"), r.PathValue("skuId"), r.PathValue("scheduleId")
		}, h.catalog.EndPriceSchedule)))
	mux.Handle("POST "+catalogRoute+"products/{id}/bundles", step(change(h, maxAdminBody, func() *catalogv1.CreateBundleRequest { return &catalogv1.CreateBundleRequest{} },
		func(m *catalogv1.CreateBundleRequest, r *http.Request) { m.ProductId = r.PathValue("id") }, h.catalog.CreateBundle)))
}

// priceRequester is who filed the open price request id, "" when there is none.
func (h *StaffAdminHandler) priceRequester(ctx context.Context, id string) (string, error) {
	l, err := h.catalog.ListPriceApprovals(ctx, &catalogv1.ListPriceApprovalsRequest{})
	for _, a := range l.GetApprovals() {
		if a.GetId() == id {
			return a.GetRequestedBy(), err
		}
	}
	return "", err
}

// authorized asks user whether the admin may still act (a revoked role or a logout counts at once, not
// when the 5-minute token expires) before anything is read or forwarded.
func (h *StaffAdminHandler) authorized(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := h.authz.AuthorizeStaff(r.Context()); err != nil {
			h.fail(w, r, err)
			return
		}
		next(w, r)
	})
}

// change reads the JSON body into a new message, names the product (and SKU, axis) from the path, which wins over
// the body, calls catalog and answers with the product.
func change[M, R proto.Message](h *StaffAdminHandler, limit int64, newMsg func() M, path func(M, *http.Request), call func(context.Context, M) (R, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m := newMsg()
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
		if err == nil {
			err = protojson.Unmarshal(body, m) // an unknown field is an error, as in decode
		}
		if !rest.BodyOK(w, err) {
			return
		}
		if path != nil {
			path(m, r)
		}
		answer[R](h, w, r)(call(r.Context(), m))
	}
}

// answer writes a product or a stock view, or the failure that came instead.
func answer[R proto.Message](h *StaffAdminHandler, w http.ResponseWriter, r *http.Request) func(R, error) {
	return func(p R, err error) {
		if err != nil {
			h.fail(w, r, err)
			return
		}
		b, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(p)
		if err != nil {
			h.unavailable(w, r, err)
			return
		}
		rest.OK(w, json.RawMessage(b))
	}
}
