package handler

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// ReviewUseCases is what the review handler needs from the service layer.
type ReviewUseCases interface {
	Create(ctx context.Context, userID, token string, in model.Review) (string, error)
	Ratings(ctx context.Context, ids []string) ([]model.ProductRating, error)
	List(ctx context.Context, productID string, size int32, token string) ([]model.PublishedReview, string, error)
	Pending(ctx context.Context, token string) ([]model.PendingReview, string, error)
	SetStatus(ctx context.Context, actor uuid.UUID, id, status string) (bool, error)
}

// ReviewServer implements catalog.v1.ReviewService, ReviewReadService and ReviewAdminService (one server, three registrations
// with the interceptors of each): parse, call the service, map the result or the error.
type ReviewServer struct {
	uc  ReviewUseCases
	log *slog.Logger
}

var (
	_ catalogv1connect.ReviewServiceHandler      = (*ReviewServer)(nil)
	_ catalogv1connect.ReviewReadServiceHandler  = (*ReviewServer)(nil)
	_ catalogv1connect.ReviewAdminServiceHandler = (*ReviewServer)(nil)
)

// NewReviewServer returns the handler.
func NewReviewServer(uc ReviewUseCases, logger *slog.Logger) *ReviewServer {
	return &ReviewServer{uc: uc, log: logger}
}

// CreateReview implements ReviewService.CreateReview.
func (s *ReviewServer) CreateReview(ctx context.Context, req *connect.Request[catalogv1.CreateReviewRequest]) (*connect.Response[catalogv1.CreateReviewResponse], error) {
	who, ok := authn.CallerFrom(ctx)
	if !ok {
		return nil, toConnect(ctx, s.log, model.ErrUnauthenticated)
	}
	m := req.Msg
	id, err := s.uc.Create(ctx, who.ID, who.Token, model.Review{OrderID: m.GetOrderId(), ProductID: m.GetProductId(), Rating: m.GetRating(), Body: m.GetBody(), DisplayName: m.GetDisplayName()})
	switch {
	case errors.Is(err, model.ErrNotPurchased):
		return connect.NewResponse(&catalogv1.CreateReviewResponse{Refusal: catalogv1.ReviewRefusal_REVIEW_REFUSAL_NOT_PURCHASED}), nil
	case errors.Is(err, model.ErrAlreadyReviewed):
		return connect.NewResponse(&catalogv1.CreateReviewResponse{Refusal: catalogv1.ReviewRefusal_REVIEW_REFUSAL_ALREADY_REVIEWED}), nil
	case err != nil:
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&catalogv1.CreateReviewResponse{ReviewId: id}), nil
}

// GetProductRatings implements ReviewReadService.GetProductRatings.
func (s *ReviewServer) GetProductRatings(ctx context.Context, req *connect.Request[catalogv1.GetProductRatingsRequest]) (*connect.Response[catalogv1.GetProductRatingsResponse], error) {
	rs, err := s.uc.Ratings(ctx, req.Msg.GetProductIds())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	res := &catalogv1.GetProductRatingsResponse{}
	for _, r := range rs {
		res.Ratings = append(res.Ratings, &catalogv1.ProductRating{ProductId: r.ProductID, RatingSum: r.Sum, RatingCount: r.Count})
	}
	return connect.NewResponse(res), nil
}

// ListProductReviews implements ReviewReadService.ListProductReviews.
func (s *ReviewServer) ListProductReviews(ctx context.Context, req *connect.Request[catalogv1.ListProductReviewsRequest]) (*connect.Response[catalogv1.ListProductReviewsResponse], error) {
	rs, next, err := s.uc.List(ctx, req.Msg.GetProductId(), req.Msg.GetPageSize(), req.Msg.GetPageToken())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	res := &catalogv1.ListProductReviewsResponse{NextPageToken: next}
	for _, r := range rs {
		res.Reviews = append(res.Reviews, &catalogv1.Review{Id: r.ID, DisplayName: r.DisplayName, Rating: r.Rating, Body: r.Body, PublishedAt: timestamppb.New(r.PublishedAt)})
	}
	return connect.NewResponse(res), nil
}

// ListPendingReviews implements ReviewAdminService.ListPendingReviews.
func (s *ReviewServer) ListPendingReviews(ctx context.Context, req *connect.Request[catalogv1.ListPendingReviewsRequest]) (*connect.Response[catalogv1.ListPendingReviewsResponse], error) {
	if _, err := actor(ctx); err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	rs, next, err := s.uc.Pending(ctx, req.Msg.GetPageToken())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	res := &catalogv1.ListPendingReviewsResponse{NextPageToken: next}
	for _, r := range rs {
		res.Reviews = append(res.Reviews, &catalogv1.PendingReview{Id: r.ID, ProductId: r.ProductID, OrderId: r.OrderID, Rating: r.Rating, Body: r.Body, DisplayName: r.DisplayName, CreatedAt: timestamppb.New(r.CreatedAt)})
	}
	return connect.NewResponse(res), nil
}

// SetReviewStatus implements ReviewAdminService.SetReviewStatus.
func (s *ReviewServer) SetReviewStatus(ctx context.Context, req *connect.Request[catalogv1.SetReviewStatusRequest]) (*connect.Response[catalogv1.SetReviewStatusResponse], error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	changed, err := s.uc.SetStatus(ctx, a, req.Msg.GetId(), req.Msg.GetStatus())
	if err != nil {
		return nil, toConnect(ctx, s.log, err)
	}
	return connect.NewResponse(&catalogv1.SetReviewStatusResponse{Changed: changed}), nil
}
