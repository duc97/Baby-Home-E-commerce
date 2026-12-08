package model

import (
	"errors"
	"time"
)

// Review is a shopper's review of a product they bought; the writer is the caller, never a field.
type Review struct {
	OrderID, ProductID, Body, DisplayName string
	Rating                                int32
}

// The refusals of CreateReview the shopper can act on.
var (
	ErrNotPurchased    = errors.New("not purchased")
	ErrAlreadyReviewed = errors.New("already reviewed")
)

// ProductRating is a product's rating totals: the average is Sum / Count.
type ProductRating struct {
	ProductID  string
	Sum, Count int64
}

// PublishedReview is what the storefront shows of a review: never the order or the author.
type PublishedReview struct {
	ID, DisplayName, Body string
	Rating                int32
	PublishedAt           time.Time
}

// PendingReview is what a moderator decides on; the order is there to look the purchase up, the author is not.
type PendingReview struct {
	ID, ProductID, OrderID, DisplayName, Body string
	Rating                                    int32
	CreatedAt                                 time.Time
}
