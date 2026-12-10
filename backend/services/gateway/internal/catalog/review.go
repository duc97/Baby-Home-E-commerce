package catalog

import (
	"context"
	"fmt"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1/catalogv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

// ForwardShopperToken is the client option that adds the verified access token of the request (session.Identity.Token) to
// the review call and to nothing else: catalog verifies it again and asks order whether the shopper bought the product.
func ForwardShopperToken() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if id := session.From(ctx); req.Spec().Procedure == catalogv1connect.ReviewServiceCreateReviewProcedure && id.UserID != "" && id.Token != "" {
				req.Header().Set(authn.UserTokenHeader, id.Token)
			}
			return next(ctx, req)
		}
	})
}

var reviewRefusals = map[catalogv1.ReviewRefusal]model.ReviewUserErrorCode{
	catalogv1.ReviewRefusal_REVIEW_REFUSAL_NOT_PURCHASED:    model.ReviewUserErrorCodeNotPurchased,
	catalogv1.ReviewRefusal_REVIEW_REFUSAL_ALREADY_REVIEWED: model.ReviewUserErrorCodeAlreadyReviewed,
}

// CreateReview writes the shopper's review. A refusal the shopper can act on is a payload with userErrors; any failure is an
// error. A refused user token (catalog or order said UNAUTHENTICATED) reads as an expired one: the client refreshes it.
func (c *Client) CreateReview(ctx context.Context, in model.CreateReviewInput) (*model.CreateReviewPayload, error) {
	if in.Rating < 1 || in.Rating > 5 { // keeps a GraphQL Int from wrapping when it becomes an int32; catalog checks the range too
		return nil, fmt.Errorf("%w: rating must be 1-5", model.ErrInvalidArgument)
	}
	req := &catalogv1.CreateReviewRequest{OrderId: in.OrderID, ProductId: in.ProductID, Rating: int32(in.Rating), DisplayName: in.DisplayName} // #nosec G115 -- range checked above
	if in.Body != nil {
		req.Body = *in.Body
	}
	m, err := callAs(ctx, c, c.reviews.CreateReview, req, mapReviewError,
		connect.CodeUnauthenticated, connect.CodeUnavailable, connect.CodeDeadlineExceeded) // a refused shopper token, or order being down or slow, is not catalog's health
	if err != nil {
		return nil, err
	}
	out := &model.CreateReviewPayload{UserErrors: []*model.ReviewUserError{}}
	if id := m.GetReviewId(); id != "" {
		out.ReviewID = &id
		return out, nil
	}
	code, known := reviewRefusals[m.GetRefusal()]
	if !known {
		return nil, fmt.Errorf("%w: catalog answered neither a review nor a refusal this gateway knows", model.ErrUnavailable)
	}
	out.UserErrors = append(out.UserErrors, &model.ReviewUserError{Code: code, Message: code.String()})
	return out, nil
}

// mapReviewError is mapError, except that UNAUTHENTICATED is about the shopper's token, not the service's (that is caught first).
func mapReviewError(err error) error {
	if connect.CodeOf(err) == connect.CodeUnauthenticated && !authn.Refused(err) {
		return model.ErrTokenExpired
	}
	return mapError(err)
}

// ProductRatings returns the rating of each product that has been rated, by id (at most maxBatch ids).
func (c *Client) ProductRatings(ctx context.Context, ids []string) (map[string]*model.RatingSummary, error) {
	m, err := call(ctx, c, c.reviewRead.GetProductRatings, &catalogv1.GetProductRatingsRequest{ProductIds: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[string]*model.RatingSummary, len(m.GetRatings()))
	for _, r := range m.GetRatings() {
		if s := ratingOf(r.GetRatingSum(), r.GetRatingCount()); s != nil {
			out[r.GetProductId()] = s
		}
	}
	return out, nil
}

// ProductImages returns the storage keys of each product's images, first one first, by product id (at most maxBatch ids).
func (c *Client) ProductImages(ctx context.Context, ids []string) (map[string][]string, error) {
	m, err := call(ctx, c, c.rpc.GetProductImages, &catalogv1.GetProductImagesRequest{ProductIds: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(m.GetImages()))
	for _, i := range m.GetImages() {
		out[i.GetProductId()] = i.GetStorageKeys()
	}
	return out, nil
}

// ProductReviews returns a page of the product's published reviews, newest first; first is 1-50.
func (c *Client) ProductReviews(ctx context.Context, productID string, first int, after string) (*model.ReviewConnection, error) {
	m, err := call(ctx, c, c.reviewRead.ListProductReviews, &catalogv1.ListProductReviewsRequest{ProductId: productID, PageSize: int32(first), PageToken: after}) // #nosec G115 -- the resolver checked 1-50
	if err != nil {
		return nil, err
	}
	out := &model.ReviewConnection{Nodes: make([]*model.Review, len(m.GetReviews())), PageInfo: &model.PageInfo{}}
	for i, r := range m.GetReviews() {
		out.Nodes[i] = &model.Review{ID: r.GetId(), DisplayName: r.GetDisplayName(), Rating: int(r.GetRating()), Body: r.GetBody(), PublishedAt: r.GetPublishedAt().AsTime().UTC().Format(time.RFC3339)}
	}
	if t := m.GetNextPageToken(); t != "" {
		out.PageInfo.HasNextPage, out.PageInfo.EndCursor = true, &t
	}
	return out, nil
}
