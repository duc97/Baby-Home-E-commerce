// Package model holds cart's domain types and errors; nothing here knows about Postgres or gRPC.
package model

import "errors"

// Limits of a cart (docs/backend-steps.html B5.1).
const (
	MaxLines = 50
	MaxQty   = 99
	// MaxWishlist is how many products a user may favourite.
	MaxWishlist = 200
)

// Errors the handler maps to connect codes.
var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrNotFound        = errors.New("not found")
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrUnavailable     = errors.New("unavailable")   // catalog could not be asked
	ErrLimitReached    = errors.New("limit reached") // the wishlist is full
)

// Line is a row of the cart as stored.
type Line struct {
	SkuID         string
	Qty           int32
	UnitPriceSeen int64
}

// Quote is what catalog says about a SKU now.
type Quote struct {
	Price     int64 // to charge, VND
	Available int32 // 0-99
	Buyable   bool  // the SKU and its product are both active
	ProductID string
}

// CartLine is a stored line with the quote for it; the zero Quote (not buyable, no price) when catalog does not know the SKU.
type CartLine struct {
	Line
	Quote
}

// Refusal is why a change was not made; RefusalNone when it was.
type Refusal int

// The refusals, in the order they are checked.
const (
	RefusalNone Refusal = iota
	RefusalSkuUnavailable
	RefusalPriceChanged
	RefusalLimitReached
	RefusalOutOfStock
)

// Change is the cart after a change, or as it stands when the change was refused.
type Change struct {
	Lines     []CartLine
	Refusal   Refusal
	Available int32 // with RefusalOutOfStock
	Price     int64 // with RefusalPriceChanged
}

// MaxMergeLines is how many lines one guest cart may bring.
const MaxMergeLines = 100

// MergeOutcome is what became of a guest line that did not merge as it was.
type MergeOutcome int

// The outcomes.
const (
	MergeUnavailable  MergeOutcome = iota + 1 // dropped: unknown to catalog or not for sale
	MergeOutOfStock                           // dropped: nothing in stock and no such line in the cart
	MergeLimitReached                         // dropped: the cart already has MaxLines lines
	MergeCapped                               // merged with fewer than asked: stock allows no more
	MergePriceChanged                         // merged, but not at the price the browser had seen
)

// MergeNote says what became of one guest line.
type MergeNote struct {
	SkuID   string
	Outcome MergeOutcome
}

// Merge is the cart after a guest cart was merged.
type Merge struct {
	Lines         []CartLine
	AlreadyMerged bool // this guest cart was merged before: nothing was added now
	Notes         []MergeNote
}
