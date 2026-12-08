package catalog_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/catalog"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

// reviewStub is catalog's ReviewService: it records what the call carried and answers as the test set.
type reviewStub struct {
	catalogv1connect.UnimplementedReviewServiceHandler
	token string
	req   *catalogv1.CreateReviewRequest
	res   *catalogv1.CreateReviewResponse
	err   error
}

func (s *reviewStub) CreateReview(_ context.Context, req *connect.Request[catalogv1.CreateReviewRequest]) (*connect.Response[catalogv1.CreateReviewResponse], error) {
	s.token, s.req = req.Header().Get(authn.UserTokenHeader), req.Msg
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(s.res), nil
}

func reviewClient(t *testing.T, s *reviewStub) *catalog.Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(catalogv1connect.NewReviewServiceHandler(s))
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return catalog.New(catalog.HTTPClient(), srv.URL, time.Second, catalog.Resilience{MaxInFlight: 4, Logger: slog.New(slog.DiscardHandler)}, connect.WithInterceptors(catalog.ForwardShopperToken()))
}

func signedIn() context.Context {
	return session.With(context.Background(), session.Identity{UserID: "u1", Token: "the-token"})
}

func reviewInput() model.CreateReviewInput {
	body := "Tốt"
	return model.CreateReviewInput{OrderID: "o1", ProductID: "p1", Rating: 4, Body: &body, DisplayName: "Ngọc A."}
}

func TestAReviewCarriesTheShoppersTokenAndTheInputAndComesBackAsAnId(t *testing.T) {
	s := &reviewStub{res: &catalogv1.CreateReviewResponse{ReviewId: "r1"}}
	got, err := reviewClient(t, s).CreateReview(signedIn(), reviewInput())
	if err != nil || *got.ReviewID != "r1" || len(got.UserErrors) != 0 || s.token != "the-token" ||
		s.req.GetOrderId() != "o1" || s.req.GetProductId() != "p1" || s.req.GetRating() != 4 || s.req.GetBody() != "Tốt" || s.req.GetDisplayName() != "Ngọc A." {
		t.Errorf("%+v, %v, token %q, %v", got, err, s.token, s.req)
	}
	in := reviewInput()
	in.Body = nil
	if _, err := reviewClient(t, s).CreateReview(signedIn(), in); err != nil || s.req.GetBody() != "" {
		t.Errorf("no body: %v, %q", err, s.req.GetBody())
	}
}

func TestARefusalIsAUserErrorAndAnUnknownOneIsAnError(t *testing.T) {
	for refusal, want := range map[catalogv1.ReviewRefusal]model.ReviewUserErrorCode{
		catalogv1.ReviewRefusal_REVIEW_REFUSAL_NOT_PURCHASED:    model.ReviewUserErrorCodeNotPurchased,
		catalogv1.ReviewRefusal_REVIEW_REFUSAL_ALREADY_REVIEWED: model.ReviewUserErrorCodeAlreadyReviewed,
	} {
		got, err := reviewClient(t, &reviewStub{res: &catalogv1.CreateReviewResponse{Refusal: refusal}}).CreateReview(signedIn(), reviewInput())
		if err != nil || got.ReviewID != nil || len(got.UserErrors) != 1 || got.UserErrors[0].Code != want {
			t.Errorf("%v: %+v, %v", refusal, got, err)
		}
	}
	if _, err := reviewClient(t, &reviewStub{res: &catalogv1.CreateReviewResponse{}}).CreateReview(signedIn(), reviewInput()); !errors.Is(err, model.ErrUnavailable) {
		t.Errorf("neither a review nor a refusal: %v", err)
	}
}

func TestAReviewFailureIsTheModelsErrorAndABadRatingNeverLeaves(t *testing.T) {
	for name, tc := range map[string]struct {
		err  *connect.Error
		want error
	}{
		"a refused shopper token": {connect.NewError(connect.CodeUnauthenticated, nil), model.ErrTokenExpired},
		"a bad request":           {connect.NewError(connect.CodeInvalidArgument, errors.New("bad")), model.ErrInvalidArgument},
		"order down":              {connect.NewError(connect.CodeUnavailable, nil), model.ErrUnavailable},
	} {
		if _, err := reviewClient(t, &reviewStub{err: tc.err}).CreateReview(signedIn(), reviewInput()); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	s := &reviewStub{res: &catalogv1.CreateReviewResponse{ReviewId: "r1"}}
	for _, rating := range []int{0, 6, 1 << 40} {
		in := reviewInput()
		in.Rating = rating
		if _, err := reviewClient(t, s).CreateReview(signedIn(), in); !errors.Is(err, model.ErrInvalidArgument) || s.req != nil {
			t.Errorf("rating %d: %v", rating, err)
		}
	}
}

type readStub struct {
	catalogv1connect.UnimplementedReviewReadServiceHandler
	ratings []*catalogv1.ProductRating
	next    string
	token   string
}

func (s *readStub) GetProductRatings(_ context.Context, req *connect.Request[catalogv1.GetProductRatingsRequest]) (*connect.Response[catalogv1.GetProductRatingsResponse], error) {
	s.token = req.Header().Get(authn.UserTokenHeader)
	return connect.NewResponse(&catalogv1.GetProductRatingsResponse{Ratings: s.ratings}), nil
}

func (s *readStub) ListProductReviews(_ context.Context, req *connect.Request[catalogv1.ListProductReviewsRequest]) (*connect.Response[catalogv1.ListProductReviewsResponse], error) {
	s.token = req.Header().Get(authn.UserTokenHeader)
	return connect.NewResponse(&catalogv1.ListProductReviewsResponse{NextPageToken: s.next, Reviews: []*catalogv1.Review{
		{Id: "r1", DisplayName: "Ngọc A.", Rating: 5, Body: "tốt", PublishedAt: timestamppb.New(time.Date(2026, 11, 6, 10, 0, 0, 0, time.FixedZone("ICT", 7*3600)))}}}), nil
}

func readClient(t *testing.T, s *readStub) *catalog.Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(catalogv1connect.NewReviewReadServiceHandler(s))
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return catalog.New(catalog.HTTPClient(), srv.URL, time.Second, catalog.Resilience{MaxInFlight: 4, Logger: slog.New(slog.DiscardHandler)}, connect.WithInterceptors(catalog.ForwardShopperToken()))
}

func TestRatingsAreAveragedToOneDecimalAndAnUnratedProductIsLeftOut(t *testing.T) {
	s := &readStub{ratings: []*catalogv1.ProductRating{{ProductId: "a", RatingSum: 13, RatingCount: 3}, {ProductId: "b"}}}
	got, err := readClient(t, s).ProductRatings(signedIn(), []string{"a", "b", "c"})
	if err != nil || len(got) != 1 || got["a"].Average != 4.3 || got["a"].Count != 3 || s.token != "" { // 4.33 is 4.3; no shopper token goes to a read
		t.Errorf("%v, %v, token %q", got, err, s.token)
	}
}

func TestAPageOfReviewsHasItsTimeInRFC3339AndACursorOnlyWhileThereIsMore(t *testing.T) {
	s := &readStub{next: "n"}
	page, err := readClient(t, s).ProductReviews(signedIn(), "p1", 10, "")
	if err != nil || len(page.Nodes) != 1 || page.Nodes[0].PublishedAt != "2026-11-06T03:00:00Z" || page.Nodes[0].Rating != 5 || !page.PageInfo.HasNextPage || *page.PageInfo.EndCursor != "n" {
		t.Errorf("%+v, %v", page, err)
	}
	s.next = ""
	if page, err = readClient(t, s).ProductReviews(signedIn(), "p1", 10, ""); err != nil || page.PageInfo.HasNextPage || page.PageInfo.EndCursor != nil {
		t.Errorf("last page %+v, %v", page, err)
	}
}
