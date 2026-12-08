// Package model holds notification's domain types; nothing here knows about Postgres, NATS or gRPC.
package model

import (
	"errors"
	"time"
)

// ErrNotFound is what order and user say when there is nobody or nothing to write about.
var ErrNotFound = errors.New("not found")

// The messages notification sends: each is the template key of the row.
const (
	OrderConfirmed  = "order_confirmed"
	OrderCancelled  = "order_cancelled"
	PaymentRefunded = "payment_refunded"
)

// Statuses of a message row.
const (
	Queued  = "QUEUED"
	Failed  = "FAILED" // waiting for its next attempt
	Sent    = "SENT"
	Skipped = "SKIPPED" // not sent on purpose: Code says why
	Dead    = "DEAD"    // given up: needs a person
)

// New is a message to queue; Skip, when set, records it as SKIPPED with that code instead.
type New struct {
	EventID, OrderID, Template, Skip string
	Params                           map[string]string // values that are not personal
}

// Due is a message a sender has taken.
type Due struct {
	ID, OrderID, Template string
	Params                map[string]string
	Attempts, Claims      int32
	CreatedAt             time.Time
}

// Outcome is what became of a Due: the status it moves to and why.
type Outcome struct {
	Status, Code, ProviderID string
	Delay                    time.Duration // until the next attempt, for Failed
	CountAttempt             bool          // the provider failed (an outage of order or user is not the message's fault)
}

// OrderNotice is what order says about an order when a message is sent; UserID is "" once the account is deleted.
type OrderNotice struct {
	UserID, Number, Status, Locale string
	TotalVND                       int64
}
