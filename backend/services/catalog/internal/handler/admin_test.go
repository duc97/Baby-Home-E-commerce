package handler_test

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
	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// spyAdmin records who each write acted as, and answers err.
type spyAdmin struct {
	actors []uuid.UUID
	err    error
}

func (s *spyAdmin) answer(a uuid.UUID) (model.AdminProduct, error) {
	s.actors = append(s.actors, a)
	return model.AdminProduct{ID: "p1", Version: 4, Status: model.ProductDraft, Attributes: []byte(`{"origin": "VN"}`),
		Translations: map[model.Locale]model.AdminTranslation{model.LocaleEN: {Name: "n", Slug: "n"}}}, s.err
}

func (s *spyAdmin) GetProduct(context.Context, string) (model.AdminProduct, error) {
	return s.answer(uuid.Nil)
}

func (s *spyAdmin) ListProducts(context.Context, model.AdminProductFilter, string) ([]model.ProductRow, string, error) {
	return nil, "", nil
}

func (s *spyAdmin) Taxonomy(context.Context) ([]model.AdminBrand, []model.AdminCategory, error) {
	return nil, nil, nil
}

func (s *spyAdmin) FindSkus(context.Context, string) ([]model.SkuHit, error) { return nil, nil }

func (s *spyAdmin) CreateProduct(_ context.Context, a uuid.UUID, _ model.NewProduct) (model.AdminProduct, error) {
	return s.answer(a)
}

func (s *spyAdmin) UpdateProduct(_ context.Context, a uuid.UUID, _ string, _ int32, _ model.ProductFields, _ map[model.Locale]model.TranslationInput) (model.AdminProduct, error) {
	return s.answer(a)
}

func (s *spyAdmin) SetProductStatus(_ context.Context, a uuid.UUID, _ string, _ int32, _ model.ProductStatus) (model.AdminProduct, error) {
	return s.answer(a)
}

func (s *spyAdmin) AddOptionValue(_ context.Context, a uuid.UUID, _, _ string, _ int32, _ map[model.Locale]string) (model.AdminProduct, error) {
	return s.answer(a)
}

func (s *spyAdmin) AddSku(_ context.Context, a uuid.UUID, _ string, _ int32, _ model.NewSku) (model.AdminProduct, error) {
	return s.answer(a)
}

func (s *spyAdmin) UpdateSku(_ context.Context, a uuid.UUID, _, _ string, _ int32, _ model.SkuPatch) (model.AdminProduct, error) {
	return s.answer(a)
}

func (s *spyAdmin) SetSkuPrice(_ context.Context, a uuid.UUID, _, _ string, _ int32, _ model.PriceChange) (model.AdminProduct, error) {
	return s.answer(a)
}

func (s *spyAdmin) PendingPrices(context.Context) ([]model.PendingPrice, error) { return nil, nil }

func (s *spyAdmin) ApprovePrice(_ context.Context, a uuid.UUID, _ string) (model.AdminProduct, error) {
	return s.answer(a)
}

func (s *spyAdmin) RejectPrice(_ context.Context, a uuid.UUID, _ string) error {
	_, err := s.answer(a)
	return err
}

func (s *spyAdmin) CreatePriceSchedule(_ context.Context, a uuid.UUID, _, _ string, _ int32, _ model.Campaign) (model.AdminProduct, error) {
	return s.answer(a)
}

func (s *spyAdmin) EndPriceSchedule(_ context.Context, a uuid.UUID, _, _, _ string, _ int32) (model.AdminProduct, error) {
	return s.answer(a)
}

func (s *spyAdmin) CreateBundle(_ context.Context, a uuid.UUID, _ string, _ int32, _ model.NewBundle) (model.AdminProduct, error) {
	return s.answer(a)
}

func (s *spyAdmin) GetProductStock(context.Context, string) ([]model.SkuStock, error) {
	s.actors = append(s.actors, uuid.Nil)
	return nil, s.err
}

func (s *spyAdmin) ReceiveStock(_ context.Context, a uuid.UUID, _, _ string, _ []model.ReceiptLine) ([]model.SkuStock, error) {
	s.actors = append(s.actors, a)
	return nil, s.err
}

func (s *spyAdmin) AdjustStock(_ context.Context, a uuid.UUID, _, _ string, _ []model.StockCount) ([]model.SkuStock, error) {
	s.actors = append(s.actors, a)
	return nil, s.err
}

func seedOf(b byte) string { return strings.Repeat(string(rune('0'+b)), 64) }

// staffKeys serves the admin issuer's JWKS and returns a verifier that has fetched it.
func staffKeys(t *testing.T) (*authn.Issuer, *authn.Verifier) {
	t.Helper()
	iss, err := authn.NewAdminIssuer(seedOf(7))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(iss.JWKSHandler())
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	v := authn.NewVerifier(ctx, authn.VerifierConfig{URL: srv.URL, Audience: authn.AdminAudience})
	probe, _, _ := iss.IssueRoles("p", "s", nil)
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if _, r := v.VerifyStaff(ctx, probe); r == authn.Valid {
			return iss, v
		}
	}
	t.Fatal("the admin keys were never fetched")
	return nil, nil
}

func adminClient(t *testing.T, v authn.StaffVerifier, uc *spyAdmin) catalogv1connect.CatalogAdminServiceClient {
	t.Helper()
	path, h := catalogv1connect.NewCatalogAdminServiceHandler(handler.NewAdminServer(uc, slog.New(slog.NewTextHandler(io.Discard, nil))), connect.WithInterceptors(authn.RequireRole(v, "ADMIN")))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return catalogv1connect.NewCatalogAdminServiceClient(http.DefaultClient, srv.URL)
}

func withToken(tok string) *connect.Request[catalogv1.GetAdminProductRequest] {
	r := connect.NewRequest(&catalogv1.GetAdminProductRequest{Id: "p1"})
	if tok != "" {
		r.Header().Set(authn.StaffTokenHeader, tok)
	}
	return r
}

// adminCalls calls every admin procedure with the staff token tok (none when empty).
func adminCalls(c catalogv1connect.CatalogAdminServiceClient, tok string) map[string]error {
	ctx, out := context.Background(), map[string]error{}
	h := func(hd http.Header) {
		if tok != "" {
			hd.Set(authn.StaffTokenHeader, tok)
		}
	}
	g := connect.NewRequest(&catalogv1.GetAdminProductRequest{})
	h(g.Header())
	_, out["GetAdminProduct"] = c.GetAdminProduct(ctx, g)
	cr := connect.NewRequest(&catalogv1.CreateProductRequest{})
	h(cr.Header())
	_, out["CreateProduct"] = c.CreateProduct(ctx, cr)
	u := connect.NewRequest(&catalogv1.UpdateProductRequest{})
	h(u.Header())
	_, out["UpdateProduct"] = c.UpdateProduct(ctx, u)
	st := connect.NewRequest(&catalogv1.SetProductStatusRequest{})
	h(st.Header())
	_, out["SetProductStatus"] = c.SetProductStatus(ctx, st)
	v := connect.NewRequest(&catalogv1.AddOptionValueRequest{})
	h(v.Header())
	_, out["AddOptionValue"] = c.AddOptionValue(ctx, v)
	a := connect.NewRequest(&catalogv1.AddSkuRequest{})
	h(a.Header())
	_, out["AddSku"] = c.AddSku(ctx, a)
	us := connect.NewRequest(&catalogv1.UpdateSkuRequest{})
	h(us.Header())
	_, out["UpdateSku"] = c.UpdateSku(ctx, us)
	ls := connect.NewRequest(&catalogv1.ListAdminProductsRequest{})
	h(ls.Header())
	_, out["ListAdminProducts"] = c.ListAdminProducts(ctx, ls)
	fs := connect.NewRequest(&catalogv1.ListAdminSkusRequest{})
	h(fs.Header())
	_, out["ListAdminSkus"] = c.ListAdminSkus(ctx, fs)
	tx := connect.NewRequest(&catalogv1.ListAdminTaxonomyRequest{})
	h(tx.Header())
	_, out["ListAdminTaxonomy"] = c.ListAdminTaxonomy(ctx, tx)
	return out
}

// Catalog decides by the verified token alone: the ADMIN role in the roles claim, an account that is a UUID,
// the admin audience. Whoever else is asking (a missing, forged, expired, shopper's or non-admin token) never reaches the use case.
func TestAdminRPCsNeedAnAdminToken(t *testing.T) {
	iss, v := staffKeys(t)
	spy := &spyAdmin{}
	c := adminClient(t, v, spy)
	ctx, acct := context.Background(), uuid.NewString()
	admin, _, _ := iss.IssueRoles(acct, "sid", []string{"ADMIN"})
	both, _, _ := iss.IssueRoles(acct, "sid", []string{"SUPPORT", "ADMIN"})
	support, _, _ := iss.IssueRoles(acct, "sid", []string{"SUPPORT", "CONTENT_EDITOR"})
	none, _, _ := iss.IssueRoles(acct, "sid", nil)
	notUUID, _, _ := iss.IssueRoles("admin-1", "sid", []string{"ADMIN"})
	nilUUID, _, _ := iss.IssueRoles(uuid.Nil.String(), "sid", []string{"ADMIN"})
	old, _ := iss.IssueAt(acct, "sid", time.Now().Add(-time.Hour))
	shopper, _ := mustIssuer(t, seedOf(7)).Issue(acct, "sid") // the same keys, the shopper's audience
	for name, tc := range map[string]struct {
		tok  string
		want connect.Code
	}{
		"no token": {"", connect.CodeUnauthenticated}, "garbage": {"x.y.z", connect.CodeUnauthenticated}, "expired": {old, connect.CodeUnauthenticated},
		"a shopper's token": {shopper, connect.CodeUnauthenticated}, "an account that is not a uuid": {notUUID, connect.CodeUnauthenticated},
		"the nil uuid":               {nilUUID, connect.CodeUnauthenticated},
		"SUPPORT and CONTENT_EDITOR": {support, connect.CodePermissionDenied}, "no roles at all": {none, connect.CodePermissionDenied},
	} {
		for rpc, err := range adminCalls(c, tc.tok) { // every procedure, not just the first
			if connect.CodeOf(err) != tc.want {
				t.Errorf("%s on %s: %v, want %v", name, rpc, err, tc.want)
			}
		}
	}
	if len(spy.actors) != 0 {
		t.Fatalf("a refused call reached the use case: %v", spy.actors)
	}
	for name, tok := range map[string]string{"ADMIN": admin, "SUPPORT and ADMIN": both} {
		if _, err := c.GetAdminProduct(ctx, withToken(tok)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A write acts as the token's account, whatever the message says: no message carries an account.
	if _, err := c.SetProductStatus(ctx, func() *connect.Request[catalogv1.SetProductStatusRequest] {
		r := connect.NewRequest(&catalogv1.SetProductStatusRequest{Id: "p1", Status: "ACTIVE"})
		r.Header().Set(authn.StaffTokenHeader, admin)
		return r
	}()); err != nil {
		t.Fatal(err)
	}
	if got := spy.actors[len(spy.actors)-1]; got.String() != acct {
		t.Errorf("acted as %v, want %s", got, acct)
	}
}

func mustIssuer(t *testing.T, seeds string) *authn.Issuer {
	t.Helper()
	i, err := authn.NewIssuer(seeds)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

// Until the admin keys have been fetched nothing can be said about a token: UNAVAILABLE (the gateway answers 503), not a guess.
func TestAdminRPCsAreUnavailableBeforeTheKeysLoad(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusInternalServerError) }))
	t.Cleanup(down.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	v := authn.NewVerifier(ctx, authn.VerifierConfig{URL: down.URL, Audience: authn.AdminAudience})
	iss, _ := authn.NewAdminIssuer(seedOf(7))
	tok, _, _ := iss.IssueRoles(uuid.NewString(), "sid", []string{"ADMIN"})
	spy := &spyAdmin{}
	if _, err := adminClient(t, v, spy).GetAdminProduct(ctx, withToken(tok)); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("before the keys load: %v, want Unavailable", err)
	}
	if len(spy.actors) != 0 {
		t.Error("the use case ran")
	}
}

func TestAdminErrorsMapToCodesAndReasons(t *testing.T) {
	iss, v := staffKeys(t)
	spy := &spyAdmin{}
	c := adminClient(t, v, spy)
	tok, _, _ := iss.IssueRoles(uuid.NewString(), "sid", []string{"ADMIN"})
	for _, tc := range []struct {
		err    error
		code   connect.Code
		reason string
	}{
		{model.ErrSlugTaken, connect.CodeAlreadyExists, "SLUG_TAKEN"},
		{model.ErrSkuCodeTaken, connect.CodeAlreadyExists, "SKU_CODE_TAKEN"},
		{model.ErrBarcodeTaken, connect.CodeAlreadyExists, "BARCODE_TAKEN"},
		{model.ErrDuplicateCombination, connect.CodeAlreadyExists, "DUPLICATE_COMBINATION"},
		{model.ErrVersionConflict, connect.CodeFailedPrecondition, "VERSION_CONFLICT"},
		{model.ErrLastActiveSku, connect.CodeFailedPrecondition, "LAST_ACTIVE_SKU"},
		{model.ErrActivationRequirements, connect.CodeFailedPrecondition, "ACTIVATION_REQUIREMENTS"},
		{model.ErrInvalidTransition, connect.CodeInvalidArgument, "INVALID_TRANSITION"},
		{model.ErrSlugRequired, connect.CodeInvalidArgument, "SLUG_REQUIRED"},
		{model.ErrInvalidArgument, connect.CodeInvalidArgument, ""},
		{model.ErrNotFound, connect.CodeNotFound, ""},
		{model.ErrUnauthenticated, connect.CodeUnauthenticated, ""},
		{errors.New("boom: SELECT secret"), connect.CodeInternal, ""},
	} {
		spy.err = tc.err
		_, err := c.GetAdminProduct(context.Background(), withToken(tok))
		var ce *connect.Error
		if !errors.As(err, &ce) || ce.Code() != tc.code || ce.Meta().Get("Error-Reason") != tc.reason || strings.Contains(ce.Error(), "boom") {
			t.Errorf("%v: %v, want %v %q", tc.err, err, tc.code, tc.reason)
		}
	}
	spy.err = nil
	got, err := c.GetAdminProduct(context.Background(), withToken(tok))
	if err != nil || got.Msg.GetProduct().GetVersion() != 4 || got.Msg.GetProduct().GetAttributes().GetFields()["origin"].GetStringValue() != "VN" ||
		got.Msg.GetProduct().GetTranslations()["en"].GetSlug() != "n" {
		t.Errorf("the product is not mapped: %v %v", got, err)
	}
}
