package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// Limits of a review (docs/database-design.html §2.2 sets the column limits, in characters).
const (
	maxReviewBody = 4000
	maxReviewName = 60

	defaultReviewPage = 10 // reviews in a storefront page when the caller does not say
	maxReviewPage     = 50
	pendingPage       = 50 // the moderators' queue
	maxRatingIDs      = 100
)

// Orders is what catalog asks of order: nil when the shopper the token names bought the product in the order and it was
// delivered lately; model.ErrNotFound when not; model.ErrUnauthenticated when order refused the token.
type Orders interface {
	CheckPurchase(ctx context.Context, token, orderID, productID string) error
}

// ReviewStore is the reviews table (repository.Reviews). A page's next is "" at the last page; SetStatus says whether it
// changed anything and is model.ErrNotFound for an unknown id.
type ReviewStore interface {
	Insert(ctx context.Context, id, userID string, r model.Review) (bool, error)
	Ratings(ctx context.Context, ids []string) ([]model.ProductRating, error)
	Published(ctx context.Context, productID string, size int32, token string) ([]model.PublishedReview, string, error)
	Pending(ctx context.Context, size int32, token string) ([]model.PendingReview, string, error)
	SetStatus(ctx context.Context, actor uuid.UUID, id, status string) (bool, error)
}

// Reviews implements the shoppers' reviews.
type Reviews struct {
	store  ReviewStore
	orders Orders
}

// NewReviews returns the use cases.
func NewReviews(store ReviewStore, orders Orders) *Reviews {
	return &Reviews{store: store, orders: orders}
}

// reviewText returns s as NFC (the CHECKs count characters, and "ệ" is one however it was typed) and trimmed, when it is valid
// text of at most max characters. Control characters (a NUL byte makes Postgres fail, which would read as an outage), format
// characters (bidi overrides, zero-width) and line or paragraph separators are refused; a body may keep newlines.
func reviewText(s string, maxLen int, newlines bool) (string, bool) {
	if !utf8.ValidString(s) {
		return "", false
	}
	s = strings.TrimSpace(norm.NFC.String(s))
	return s, utf8.RuneCountInString(s) <= maxLen && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && (!newlines || r != '\n') || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
	})
}

func canonicalID(s string) bool {
	u, err := uuid.Parse(s)
	return err == nil && u.String() == s
}

// Create writes the shopper's review as PENDING and returns its id. model.ErrNotPurchased and model.ErrAlreadyReviewed are
// the refusals; model.ErrInvalidArgument a bad request.
func (r *Reviews) Create(ctx context.Context, userID, token string, in model.Review) (string, error) {
	name, nameOK := reviewText(in.DisplayName, maxReviewName, false)
	body, bodyOK := reviewText(in.Body, maxReviewBody, true)
	if !nameOK || !bodyOK || name == "" || in.Rating < 1 || in.Rating > 5 || !canonicalID(in.OrderID) || !canonicalID(in.ProductID) {
		return "", model.ErrInvalidArgument
	}
	in.DisplayName, in.Body = name, body
	if err := r.orders.CheckPurchase(ctx, token, in.OrderID, in.ProductID); errors.Is(err, model.ErrNotFound) {
		return "", model.ErrNotPurchased
	} else if err != nil {
		return "", err
	}
	id := uuid.Must(uuid.NewV7()).String()
	created, err := r.store.Insert(ctx, id, userID, in)
	if err == nil && !created {
		err = model.ErrAlreadyReviewed
	}
	return id, err
}

// Ratings returns the totals of the products with a stats row, at most 100 products.
func (r *Reviews) Ratings(ctx context.Context, ids []string) ([]model.ProductRating, error) {
	if len(ids) > maxRatingIDs || slices.ContainsFunc(ids, func(id string) bool { return !canonicalID(id) }) {
		return nil, model.ErrInvalidArgument
	}
	return r.store.Ratings(ctx, ids)
}

// List returns a page of the product's published reviews, newest first.
func (r *Reviews) List(ctx context.Context, productID string, size int32, token string) ([]model.PublishedReview, string, error) {
	if size == 0 {
		size = defaultReviewPage
	}
	if size < 1 || size > maxReviewPage || !canonicalID(productID) {
		return nil, "", model.ErrInvalidArgument
	}
	return r.store.Published(ctx, productID, size, token)
}

// Pending returns a page of the reviews waiting for a decision, oldest first.
func (r *Reviews) Pending(ctx context.Context, token string) ([]model.PendingReview, string, error) {
	return r.store.Pending(ctx, pendingPage, token)
}

// SetStatus publishes or rejects the review as the moderator, and says whether it was not already so.
func (r *Reviews) SetStatus(ctx context.Context, actor uuid.UUID, id, status string) (bool, error) {
	if !canonicalID(id) || status != "PUBLISHED" && status != "REJECTED" {
		return false, model.ErrInvalidArgument
	}
	return r.store.SetStatus(ctx, actor, id, status)
}
