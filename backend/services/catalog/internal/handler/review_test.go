package handler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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

type fakeReviews struct {
	user, token string
	in          model.Review
	err         error
	actor       uuid.UUID
	id, status  string // what SetStatus was asked
	changed     bool
	size        int32
	pageToken   string
}

func (f *fakeReviews) Ratings(_ context.Context, ids []string) ([]model.ProductRating, error) {
	return []model.ProductRating{{ProductID: ids[0], Sum: 13, Count: 3}}, f.err
}

func (f *fakeReviews) List(_ context.Context, _ string, size int32, token string) ([]model.PublishedReview, string, error) {
	f.size, f.pageToken = size, token
	return []model.PublishedReview{{ID: "r1", DisplayName: "Ngọc A.", Rating: 5, Body: "tốt", PublishedAt: time.Unix(1_700_000_000, 0)}}, "next", f.err
}

func (f *fakeReviews) Pending(_ context.Context, token string) ([]model.PendingReview, string, error) {
	f.pageToken = token
	return []model.PendingReview{{ID: "r2", ProductID: "p", OrderID: "o", Rating: 1, Body: "x", DisplayName: "n", CreatedAt: time.Unix(1_700_000_000, 0)}}, "more", f.err
}

func (f *fakeReviews) SetStatus(_ context.Context, actor uuid.UUID, id, status string) (bool, error) {
	f.actor, f.id, f.status = actor, id, status
	return f.changed, f.err
}

func (f *fakeReviews) Create(_ context.Context, user, token string, in model.Review) (string, error) {
	f.user, f.token, f.in = user, token, in
	return "r1", f.err
}

type shopperVerifier struct{}

func (shopperVerifier) Verify(_ context.Context, raw string) (string, string, authn.Result) {
	if raw == "good" {
		return "user-1", "sid", authn.Valid
	}
	return "", "", authn.Invalid
}

func reviewClient(t *testing.T, uc handler.ReviewUseCases) catalogv1connect.ReviewServiceClient {
	t.Helper()
	path, h := catalogv1connect.NewReviewServiceHandler(handler.NewReviewServer(uc, slog.New(slog.NewTextHandler(io.Discard, nil))),
		connect.WithInterceptors(authn.ForwardedUser(shopperVerifier{})))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return catalogv1connect.NewReviewServiceClient(srv.Client(), srv.URL)
}

func createReview(token string) *connect.Request[catalogv1.CreateReviewRequest] {
	req := connect.NewRequest(&catalogv1.CreateReviewRequest{OrderId: "o", ProductId: "p", Rating: 4, Body: "b", DisplayName: "n"})
	if token != "" {
		req.Header().Set(authn.UserTokenHeader, token)
	}
	return req
}

func TestAReviewIsWrittenForTheShopperOfTheTokenAndARefusalIsData(t *testing.T) {
	uc := &fakeReviews{}
	res, err := reviewClient(t, uc).CreateReview(context.Background(), createReview("good"))
	if err != nil || res.Msg.GetReviewId() != "r1" || uc.user != "user-1" || uc.token != "good" || uc.in != (model.Review{OrderID: "o", ProductID: "p", Rating: 4, Body: "b", DisplayName: "n"}) {
		t.Errorf("%v, %v, got user %q token %q %+v", res, err, uc.user, uc.token, uc.in)
	}
	for err, want := range map[error]catalogv1.ReviewRefusal{
		model.ErrNotPurchased:    catalogv1.ReviewRefusal_REVIEW_REFUSAL_NOT_PURCHASED,
		model.ErrAlreadyReviewed: catalogv1.ReviewRefusal_REVIEW_REFUSAL_ALREADY_REVIEWED,
	} {
		res, e := reviewClient(t, &fakeReviews{err: err}).CreateReview(context.Background(), createReview("good"))
		if e != nil || res.Msg.GetRefusal() != want || res.Msg.GetReviewId() != "" {
			t.Errorf("%v: %v, %v", err, res, e)
		}
	}
}

func TestAReviewFailureIsACode(t *testing.T) {
	for name, tc := range map[string]struct {
		err   error
		token string
		want  connect.Code
	}{
		"no token":      {nil, "", connect.CodeUnauthenticated},
		"a bad token":   {nil, "bad", connect.CodeUnauthenticated},
		"order refused": {model.ErrUnauthenticated, "good", connect.CodeUnauthenticated},
		"a bad request": {model.ErrInvalidArgument, "good", connect.CodeInvalidArgument},
		"order down":    {model.ErrRetryable, "good", connect.CodeUnavailable},
		"anything else": {errors.New("boom"), "good", connect.CodeInternal},
	} {
		_, err := reviewClient(t, &fakeReviews{err: tc.err}).CreateReview(context.Background(), createReview(tc.token))
		if connect.CodeOf(err) != tc.want {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

func TestTheStorefrontReadsReviewsWithTheServiceTokenAloneAndSeesNeitherOrderNorAuthor(t *testing.T) {
	uc := &fakeReviews{}
	path, h := catalogv1connect.NewReviewReadServiceHandler(handler.NewReviewServer(uc, slog.New(slog.NewTextHandler(io.Discard, nil))))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := catalogv1connect.NewReviewReadServiceClient(srv.Client(), srv.URL)
	ratings, err := c.GetProductRatings(context.Background(), connect.NewRequest(&catalogv1.GetProductRatingsRequest{ProductIds: []string{"p1"}}))
	if err != nil || len(ratings.Msg.GetRatings()) != 1 || ratings.Msg.GetRatings()[0].GetRatingSum() != 13 || ratings.Msg.GetRatings()[0].GetRatingCount() != 3 {
		t.Errorf("ratings: %v, %v", ratings, err)
	}
	page, err := c.ListProductReviews(context.Background(), connect.NewRequest(&catalogv1.ListProductReviewsRequest{ProductId: "p1", PageSize: 5, PageToken: "t"}))
	r := page.Msg.GetReviews()
	if err != nil || len(r) != 1 || r[0].GetDisplayName() != "Ngọc A." || r[0].GetPublishedAt().AsTime().Unix() != 1_700_000_000 || page.Msg.GetNextPageToken() != "next" || uc.size != 5 || uc.pageToken != "t" {
		t.Errorf("reviews: %v, %v", page, err)
	}
	uc.err = model.ErrInvalidArgument
	if _, err := c.ListProductReviews(context.Background(), connect.NewRequest(&catalogv1.ListProductReviewsRequest{})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a bad request: %v", err)
	}
}

func TestOnlyAnAdminModeratesAndTheDecisionIsTheirs(t *testing.T) {
	iss, v := staffKeys(t)
	uc := &fakeReviews{changed: true}
	path, h := catalogv1connect.NewReviewAdminServiceHandler(handler.NewReviewServer(uc, slog.New(slog.NewTextHandler(io.Discard, nil))), connect.WithInterceptors(authn.RequireRole(v, "ADMIN")))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := catalogv1connect.NewReviewAdminServiceClient(srv.Client(), srv.URL)
	acct := uuid.NewString()
	admin, _, _ := iss.IssueRoles(acct, "sid", []string{"ADMIN"})
	support, _, _ := iss.IssueRoles(acct, "sid", []string{"SUPPORT"})
	set := func(tok string) (*connect.Response[catalogv1.SetReviewStatusResponse], error) {
		r := connect.NewRequest(&catalogv1.SetReviewStatusRequest{Id: "r1", Status: "PUBLISHED"})
		if tok != "" {
			r.Header().Set(authn.StaffTokenHeader, tok)
		}
		return c.SetReviewStatus(context.Background(), r)
	}
	if _, err := set(""); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("no token: %v", err)
	}
	if _, err := set(support); connect.CodeOf(err) != connect.CodePermissionDenied || uc.id != "" {
		t.Errorf("another role: %v", err)
	}
	if res, err := set(admin); err != nil || !res.Msg.GetChanged() || uc.actor.String() != acct || uc.id != "r1" || uc.status != "PUBLISHED" {
		t.Errorf("admin: %v, %v, %+v", res, err, uc)
	}
	list := connect.NewRequest(&catalogv1.ListPendingReviewsRequest{PageToken: "t"})
	list.Header().Set(authn.StaffTokenHeader, admin)
	if res, err := c.ListPendingReviews(context.Background(), list); err != nil || len(res.Msg.GetReviews()) != 1 || res.Msg.GetReviews()[0].GetOrderId() != "o" || res.Msg.GetNextPageToken() != "more" || uc.pageToken != "t" {
		t.Errorf("queue: %v, %v", res, err)
	}
	uc.err = model.ErrNotFound
	if _, err := set(admin); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("unknown review: %v", err)
	}
}
