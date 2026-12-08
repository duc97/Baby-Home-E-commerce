package graph_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

type fakeReviews struct {
	calls int
	in    model.CreateReviewInput
	out   *model.CreateReviewPayload
}

func (f *fakeReviews) CreateReview(_ context.Context, in model.CreateReviewInput) (*model.CreateReviewPayload, error) {
	f.calls, f.in = f.calls+1, in
	return f.out, nil
}

const createReview = `mutation { createReview(input: {orderId: "o1", productId: "p1", rating: 5, displayName: "Ngọc A."}) { reviewId userErrors { code } } }`

func reviewServer(f *fakeReviews, id session.Identity) response {
	srv := handler.New(graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{Reviews: f}, Complexity: graph.Complexity()}))
	srv.AddTransport(transport.POST{})
	srv.SetErrorPresenter(graph.PresentError(slog.New(slog.NewTextHandler(io.Discard, nil))))
	body, _ := json.Marshal(map[string]string{"query": createReview})
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body)).WithContext(session.With(context.Background(), id))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	raw, _ := io.ReadAll(rec.Result().Body)
	var r response
	if err := json.Unmarshal(raw, &r); err != nil {
		panic(string(raw))
	}
	return r
}

func TestCreateReviewNeedsASignedInShopperAndPassesTheInputOn(t *testing.T) {
	id := "r1"
	f := &fakeReviews{out: &model.CreateReviewPayload{ReviewID: &id, UserErrors: []*model.ReviewUserError{}}}
	if r := reviewServer(f, session.Identity{}); code(r) != "UNAUTHENTICATED" || f.calls != 0 {
		t.Errorf("anonymous: %+v, %d calls", r.Errors, f.calls)
	}
	r := reviewServer(f, signedIn)
	if len(r.Errors) != 0 || f.calls != 1 || f.in.OrderID != "o1" || f.in.ProductID != "p1" || f.in.Rating != 5 || f.in.Body != nil || f.in.DisplayName != "Ngọc A." || string(r.Data["createReview"]) != `{"reviewId":"r1","userErrors":[]}` {
		t.Errorf("%s, %+v, %d calls, %+v", r.Data["createReview"], r.Errors, f.calls, f.in)
	}
}
