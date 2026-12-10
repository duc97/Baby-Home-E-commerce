// Package model holds order's domain types and errors; nothing here knows about Postgres or gRPC.
package model

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

// Limits of one order (the same as catalog's Reserve accepts).
const (
	MaxLines  = 100
	MaxQty    = 99
	MaxNote   = 500
	MaxPoints = 10_000_000 // points to spend in one order
)

// OrderNotice is what notification asks about an order; UserID is "" once the account is deleted.
type OrderNotice struct {
	UserID, Number, Status, Locale string
	TotalVND                       int64
}

// Errors the handler maps to connect codes.
var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrUnavailable     = errors.New("unavailable") // catalog or user could not be asked, or too slowly
	ErrNotFound        = errors.New("not found")   // the address is not the caller's
	ErrOutOfStock      = errors.New("out of stock")
	ErrHoldExpired     = errors.New("reservation expired")            // catalog no longer holds the order's stock: Reserve it again
	ErrFenced          = errors.New("idempotency key no longer held") // another request took the key over
	ErrRejected        = errors.New("rejected by the database")       // a constraint or a value it cannot take: trying again changes nothing
	// ErrBusy: a flash-sale or voucher row was locked too long, or the database broke a deadlock (40P01) or a serialization
	// failure (40001), so the placement was rolled back; the key is freed and the shopper may send it again.
	ErrBusy = fmt.Errorf("%w: a lock was not free in time", ErrUnavailable)
)

// Request is a checkout as the shopper sent it. Nothing is stored in the shopper's name but what
// this holds and what catalog and user answer.
type Request struct {
	Key       string // the Idempotency-Key
	Lines     []Line
	AddressID string
	Method    string // COD, VNPAY, MOMO or ZALOPAY
	Note      string
	Locale    string // vi or en
	// VoucherCode is empty, or the code in its one form (upper case, 4-32 of A-Z, 0-9 and -).
	VoucherCode string
	// Points is how many loyalty points (at most MaxPoints) the shopper spends on this order; 0 for none.
	Points int64
	// ClientIP is the shopper's address for the payment page; not hashed (a retry may come from elsewhere).
	ClientIP string
}

// Line is what the shopper wants and the price they saw.
type Line struct {
	SkuID         string
	Qty           int32
	ExpectedPrice int64
}

// Quote is what catalog says about a SKU now, with the names an order keeps.
type Quote struct {
	Price      int64
	ProductID  string
	Name       string // of the product, in the order's locale
	Variant    string // empty for a single-SKU product
	Code       string // the SKU code
	Restricted bool   // infant formula: no discount of any kind
	// Regular is the price when no schedule applies; FlashSaleID is set when Price is a flash sale's, whose quota order owns.
	Regular     int64
	FlashSaleID string
}

// FlashKey is one SKU of a flash sale.
type FlashKey struct{ SaleID, SkuID string }

// FlashTerms is what a running flash sale offers one shopper now: Remaining is the quota left, Bought what they have taken.
type FlashTerms struct {
	SalePrice, Remaining, PerUserLimit, Bought int64
}

// Address is the shipping address as it is printed on the waybill.
type Address struct {
	Recipient, Phone, ProvinceCode, WardCode, Street, Text string
}

// OrderLine is a line of a placed order.
type OrderLine struct {
	SkuID, ProductID, Name, Variant, Code string
	Price                                 int64 // 0 for a gift
	Total                                 int64 // after the line's discounts; read back from the order, not set when placing
	Qty                                   int32
	Restricted                            bool
	Gift                                  bool   // added by a gift rule, not bought
	Voucher                               int64  // this line's share of the order's voucher discount
	Points                                int64  // this line's share of the order's points discount, in VND
	FlashSaleID                           string // the flash sale whose quota this line took; empty for a regular price
}

// The statuses an order moves between (RETURN_REQUESTED waits for returns the shopper asks for, B7.4 RMA).
const (
	Pending        = "PENDING_PAYMENT"
	Confirmed      = "CONFIRMED"
	Cancelled      = "CANCELLED"
	Shipped        = "SHIPPED"
	Delivered      = "DELIVERED"
	DeliveryFailed = "DELIVERY_FAILED"
	Returning      = "RETURNING_TO_SENDER"
	Returned       = "RETURNED"
)

// moves is the state machine: where an order may go from each status. Shipping may jump ahead, so a status nobody recorded
// does not strand the order.
var moves = map[string][]string{
	Pending:        {Confirmed, Cancelled},
	Confirmed:      {Shipped, Delivered, DeliveryFailed, Returning, Returned, Cancelled},
	Shipped:        {Delivered, DeliveryFailed, Returning, Returned},
	DeliveryFailed: {Delivered, Returning, Returned},
	Returning:      {Returned},
}

// CanMove says an order may go from one status to the other.
func CanMove(from, to string) bool { return slices.Contains(moves[from], to) }

// ReturnDeliveryFailed is order.returned's return_type for goods that came back undelivered. CUSTOMER_RETURN waits for
// returns (B7.4).
const ReturnDeliveryFailed = "DELIVERY_FAILED"

// Why an order was cancelled.
const (
	ReasonPaymentFailed  = "PAYMENT_FAILED"
	ReasonPaymentExpired = "PAYMENT_EXPIRED"
	ReasonOutOfStock     = "OUT_OF_STOCK"
	ReasonStaff          = "STAFF_CANCELLED"
)

// Order is a placed order. The repository sets Number when it writes the order.
type Order struct {
	ID, Number, Status, Method       string
	Subtotal, Voucher, Points, Total int64 // Points: the VND the points took off; Total = Subtotal - Voucher - Points; 0 makes the method ZERO_TOTAL
	Lines                            []OrderLine
	PlacedAt                         time.Time // UTC, set when the order is read back
	UserID                           string    // "" once the account is deleted; set when the order is read back
	// The shopper's own read (repository.MyOrders) fills these too; ship_* is empty once the order is anonymised.
	DeliveredAt, CancelledAt                                               *time.Time
	CancelReason, Recipient, Phone, Address, Carrier, Tracking, ShipStatus string
	Shipping                                                               bool // a live (not cancelled) shipment exists; read only when the order is locked
}

// Move is what to do with an order: To is empty to leave it as it is. Audit, when set, is the audit action of the admin
// (account id Staff) who asked for it.
type Move struct {
	To, Reason   string
	Audit, Staff string
}

// Buyer is the shopper as the payment page needs them: their address and language (vi or en).
type Buyer struct{ IP, Locale string }

// Payment is the payment of an order, as order sees it.
type Payment struct {
	ID, Status  string
	Amount      int64
	RedirectURL string // where the shopper pays an online order
}

// Refusal is why no order was placed; RefusalNone when one was.
type Refusal int

// The refusals.
const (
	RefusalNone Refusal = iota
	RefusalPriceChanged
	RefusalSkuUnavailable
	RefusalOutOfStock
	RefusalAddressNotFound
	RefusalInProgress
	RefusalKeyReused
	RefusalVoucherNotFound // no such code, or a private one the shopper was not given
	RefusalVoucherExpired
	RefusalVoucherMinOrder
	RefusalVoucherNotApplicable // it would take nothing off this cart
	RefusalVoucherLimitReached  // used up in total, or by this shopper
	RefusalPurchaseLimit        // the shopper has taken all a flash sale lets them
	RefusalPointsInsufficient   // the shopper does not have that many points that are still good
	RefusalPointsNotApplicable  // more points than the lines that may take them are worth
)

// RefusedError is a refusal that only the order's transaction can see (the last use of a voucher, or of a flash sale's quota,
// went to a parallel checkout); SkuID is the line concerned, if any.
type RefusedError struct {
	Refusal Refusal
	SkuID   string
}

func (RefusedError) Error() string { return "refused" }

// Voucher is a voucher as one shopper sees it: Assigned and UserUsed are theirs.
type Voucher struct {
	ID, Kind, Code                                string
	Value, MaxDiscount, MinOrder                  int64 // MaxDiscount 0: none
	StartsAt, EndsAt                              time.Time
	UsageLimit, UsedCount, PerUserLimit, UserUsed int32 // UsageLimit 0: no limit
	Public, Assigned                              bool
	CreatedAt                                     time.Time // staff view only, with AssignedCount
	AssignedCount                                 int32
	Ended                                         bool   // by the database clock
	PendingID                                     string // set instead of the rest when the change was filed for a second ADMIN (P3b)
}

// PendingVoucher is a voucher change that waits for a second ADMIN.
type PendingVoucher struct {
	ID, Action, VoucherID, RequestedBy string
	Voucher                            Voucher // the voucher to create; only ID and UsageLimit for "voucher.usage_limit"
	RequestedAt, ExpiresAt             time.Time
}

// GiftRule adds Qty of GiftSku to a cart that holds TriggerSku, or is worth at least MinOrder (one of the two is set).
type GiftRule struct {
	ID, Name            string // staff view only, with the period
	TriggerSku, GiftSku string
	MinOrder            int64
	Qty                 int32
	StartsAt, EndsAt    time.Time
}

// Result is the answer to a checkout, and what is kept for 24 hours to answer the same request again.
type Result struct {
	Order       *Order
	RedirectURL string // an online order waiting for payment: where the shopper pays
	Refusal     Refusal
	SkuID       string // with RefusalPriceChanged, RefusalPurchaseLimit and RefusalSkuUnavailable
	Price       int64  // with RefusalPriceChanged and RefusalPurchaseLimit: the price now
}

// ClaimState says what became of an attempt to take an Idempotency-Key.
type ClaimState int

// The states.
const (
	Owned      ClaimState = iota // the caller now holds the key and must finish the order
	Completed                    // the same request was answered before: Result is that answer
	InProgress                   // another request with this key is running
	Reused                       // the key was used for another request
)

// Claim is the outcome of taking a key.
type Claim struct {
	State   ClaimState
	OrderID string // with Owned: kept from the first claim when this one took over
	Version int32  // with Owned: 0 for the first holder, more for each takeover
	Result  Result // with Completed
}

// Placement is everything that is written when an order is placed.
type Placement struct {
	UserID, Key  string
	Version      int32 // of the key: the write is refused when another request has taken the key since
	Order        *Order
	Address      Address
	Note, Locale string
	VoucherID    string // empty: none was used; Order.Voucher is what it took off
}
