// Package model holds payment's domain types and errors; nothing here knows about Postgres or gRPC.
package model

import "errors"

// Errors the handler maps to connect codes.
var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrNotFound        = errors.New("not found")
	ErrConflict        = errors.New("conflict") // the method is not served, the payment exists with other terms, or nothing was paid
	// ErrStatementConflict: a COD statement with this carrier and reference exists with other content.
	ErrStatementConflict = errors.New("statement conflict")
)

// Payment is the payment of an order.
type Payment struct {
	ID, OrderID, Method, Status string
	Amount                      int64
	RedirectURL                 string // where the shopper pays: only in the answer to Create, while an online payment is PENDING
}

// Callback is a gateway's callback whose signature was good.
type Callback struct {
	Provider, Ref, TransactionNo, Status string // Ref is our vnp_TxnRef, Status what the gateway says of it
	Minor                                int64  // the amount as the gateway sent it, in its minor unit
	Paid, Failed                         bool
	Payload                              []byte
}

// Outcome is what a callback did.
type Outcome int

// The outcomes.
const (
	Applied        Outcome = iota // recorded; the payment moved, or the callback said nothing final
	UnknownPayment                // no payment has this reference
	Duplicate                     // received before, or the payment was settled already
	AmountMismatch                // the gateway says another amount than the payment's: nothing was changed
)

// Buyer is what the gateway needs of the shopper: the address they pay from and their language (vi or en).
type Buyer struct{ IP, Locale string }

// CODStatement is a carrier's statement of the COD cash it collected, entered by Staff.
type CODStatement struct {
	Staff, Carrier, Ref string
	Start, End          string // YYYY-MM-DD
	Total               int64
	Lines               []CODLine
}

// CODLine is the cash collected for one order.
type CODLine struct {
	OrderID string
	Amount  int64
}

// COD outcomes of an order in a statement.
const (
	CODCollected = "COLLECTED" // the statements add up to the payment's amount: it is COD_COLLECTED
	CODShort     = "SHORT"     // less than the amount so far
	CODOverpaid  = "OVERPAID"  // more than the amount, or the payment was not waiting for cash
)

// CODResult is what a statement did: the stored statement's id and, unless it came before, each order's outcome.
type CODResult struct {
	ID      string
	Already bool
	Orders  []CODOrder
}

// CODOrder is one order's outcome; Expected is the payment's amount, Settled what all statements say for it.
type CODOrder struct {
	OrderID, Outcome  string
	Expected, Settled int64
}
