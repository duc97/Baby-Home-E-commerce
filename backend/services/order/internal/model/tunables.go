package model

import (
	"fmt"
	"time"
)

// PaymentWindow is how long the shopper has to pay at the provider: it is sent to payment with every online payment
// (ExpiresAt), so it is stamped on the payment and never read again. Not tunable.
const PaymentWindow = 10 * time.Minute

// expiryMargin is what an unpaid order waits beyond PaymentWindow, for a payment callback still in flight: cancelling
// sooner would refund a payment that was made in time.
const expiryMargin = 3 * time.Minute

// Tunables is what an operator may change at runtime through the config service (scope svc-order). Only the expiry of an
// unpaid order, and only to make it SHORTER: stock is released sooner. Nothing that is bound into an order's money (points,
// vouchers, quotas, prices) is here on purpose: it is evaluated again at cancel and return, so a change would corrupt the
// balances. Plain numbers (the unit is in the name).
type Tunables struct {
	ExpireAfterMinutes int `json:"expireAfterMinutes"` // an order still PENDING_PAYMENT this long after it was placed is cancelled
}

// DefaultTunables are today's values.
func DefaultTunables() Tunables { return Tunables{ExpireAfterMinutes: 15} }

// ExpireAfter is the age at which an unpaid order is cancelled; it is read at every expiry pass, never stored on an order.
func (t Tunables) ExpireAfter() time.Duration {
	return time.Duration(t.ExpireAfterMinutes) * time.Minute
}

// Validate is the bounds. The ceiling is the default (catalog holds the stock 20 minutes: longer is a code change); the floor
// keeps PaymentWindow plus expiryMargin, so no change can make a payment that is valid at the provider arrive to a cancelled order.
func (t Tunables) Validate() error {
	lo, hi := int((PaymentWindow+expiryMargin)/time.Minute), DefaultTunables().ExpireAfterMinutes
	if t.ExpireAfterMinutes < lo || t.ExpireAfterMinutes > hi {
		return fmt.Errorf("expireAfterMinutes must be %d to %d", lo, hi)
	}
	return nil
}
