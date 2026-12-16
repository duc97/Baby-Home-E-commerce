package model

import "errors"

// Inventory errors (docs/database-design.html §2.4). The callers' reactions are in backend-plan.html §5.1.
var (
	ErrOutOfStock         = errors.New("out of stock")        // not enough unreserved (Reserve) or unexpired (Commit) stock; nothing changed
	ErrReservationExpired = errors.New("reservation expired") // Commit on an order whose reservation was released; Reserve again
	ErrRetryable          = errors.New("retryable")           // deadlock or serialization failure; nothing changed, retry the call
)

// StockLine is a requested SKU (a plain SKU or a combo) and quantity.
type StockLine struct {
	SkuID string
	Qty   int
}

// LotOrder is an order that received stock from a lot.
type LotOrder struct {
	OrderID string
	Qty     int
}

// ExpiredLot is a lot past its expiry that still has stock.
type ExpiredLot struct {
	ID, WarehouseID, SkuID string
}

// StockMismatch is an inventory row that breaks an invariant: Invariant is "reserved" (≠ Σ HELD
// reservations) or "on_hand" (≠ Σ lot on_hand).
type StockMismatch struct {
	Invariant          string
	WarehouseID, SkuID string
	Actual, Expected   int64
}
