package model

import (
	"errors"
	"time"
)

// Kinds of staff refusals beyond ErrNotFound and ErrInvalidArgument.
var (
	ErrAlreadyExists      = errors.New("already exists")
	ErrFailedPrecondition = errors.New("failed precondition")
)

// Reason is a staff refusal with a code the admin app switches on; Kind says which transport code it is.
type Reason struct {
	Kind error
	Code string
}

func (r *Reason) Error() string { return r.Code }

// Unwrap lets errors.Is find the Kind.
func (r *Reason) Unwrap() error { return r.Kind }

// The reasons a promotion write is refused for.
var (
	ErrCodeTaken          = &Reason{ErrAlreadyExists, "CODE_TAKEN"}
	ErrVoucherIDReused    = &Reason{ErrAlreadyExists, "VOUCHER_ID_REUSED"}
	ErrOwnRequest         = &Reason{ErrFailedPrecondition, "OWN_REQUEST"}
	ErrRuleIDReused       = &Reason{ErrAlreadyExists, "GIFT_RULE_ID_REUSED"}
	ErrNotCancellable     = &Reason{ErrFailedPrecondition, "ORDER_NOT_CANCELLABLE"}
	ErrHasShipment        = &Reason{ErrFailedPrecondition, "ORDER_HAS_SHIPMENT"}
	ErrNotShippable       = &Reason{ErrFailedPrecondition, "ORDER_NOT_SHIPPABLE"}
	ErrNoLiveShipment     = &Reason{ErrFailedPrecondition, "NO_LIVE_SHIPMENT"}
	ErrShipmentInProgress = &Reason{ErrFailedPrecondition, "SHIPMENT_IN_PROGRESS"}
	ErrShipmentExists     = &Reason{ErrAlreadyExists, "SHIPMENT_EXISTS"}
	ErrTrackingTaken      = &Reason{ErrAlreadyExists, "TRACKING_TAKEN"}
	ErrStatementConflict  = &Reason{ErrFailedPrecondition, "STATEMENT_CONFLICT"}
	ErrUsageLimitDecrease = &Reason{ErrFailedPrecondition, "USAGE_LIMIT_DECREASE"}
	ErrVoucherPublic      = &Reason{ErrFailedPrecondition, "VOUCHER_PUBLIC"}
	ErrVoucherEnded       = &Reason{ErrFailedPrecondition, "VOUCHER_ENDED"}
	ErrSelfAssignment     = &Reason{ErrFailedPrecondition, "SELF_ASSIGNMENT"}
	ErrKindNotSupported   = &Reason{ErrFailedPrecondition, "KIND_NOT_SUPPORTED"}
	ErrTooManyGifts       = &Reason{ErrFailedPrecondition, "TOO_MANY_GIFT_RULES"}
	ErrRestrictedSku      = &Reason{ErrFailedPrecondition, "PROMOTION_RESTRICTED"}
	ErrSkuNotFound        = &Reason{ErrFailedPrecondition, "SKU_NOT_FOUND"}
	ErrSalePriceNotLower  = &Reason{ErrFailedPrecondition, "SALE_PRICE_NOT_LOWER"}
	ErrFlashSaleIDReused  = &Reason{ErrAlreadyExists, "FLASH_SALE_ID_REUSED"}
	ErrScheduleOverlap    = &Reason{ErrAlreadyExists, "SCHEDULE_OVERLAP"}
)

// FlashItem is one SKU of a flash sale; Sold is read-only.
type FlashItem struct {
	SkuID        string
	SalePrice    int64
	Quota        int32
	Sold         int32
	PerUserLimit int32
}

// FlashSale is a flash sale with its items sorted by SKU id. Ended is read from the database clock.
type FlashSale struct {
	ID       string
	Name     string
	StartsAt time.Time
	EndsAt   time.Time
	Ended    bool
	Items    []FlashItem
}

// Shipment is a waybill a staff member recorded.
type Shipment struct {
	Carrier, Tracking string
	WeightGrams       int32
	Fee, CODAmount    int64
	ID                string // set when it is read back
}

// ShipmentEvent is a carrier's status for the live shipment of a tracking code.
type ShipmentEvent struct {
	Carrier, Tracking, Status string
	At                        time.Time
}

// ShipmentResult says where the order and the shipment stand; Applied is false when nothing changed.
type ShipmentResult struct {
	Order, Shipment string
	Applied         bool
}

// StaffOrder is an order as the staff see it. The list leaves the recipient, Lines, History and the tracking code empty.
type StaffOrder struct {
	ID, Number, Status, Method        string
	Total                             int64
	PlacedAt                          time.Time
	DeliveredAt                       *time.Time
	Carrier, ShipmentStatus, Tracking string
	CODAmount                         int64
	Recipient, Phone, Address         string
	Lines                             []OrderLine
	History                           []Transition
}

// Transition is one row of an order's status history; From is empty for the first.
type Transition struct {
	From, To, Actor, Reason string
	At                      time.Time
}

// CODRow is the order a COD statement's waybill belongs to.
type CODRow struct {
	Tracking, OrderID, Number, Method, Status string
}

// CODLine is the cash collected for one order.
type CODLine struct {
	OrderID string
	Amount  int64
}

// CODOutcome is what payment made of one order of a statement (Outcome is COLLECTED, SHORT or OVERPAID).
type CODOutcome struct {
	OrderID, Outcome  string
	Expected, Settled int64
}

// CODStatement is a carrier's statement as the staff typed it in; its lines are a waybill and the cash collected.
type CODStatement struct {
	Carrier, Ref, Start, End string
	Total                    int64
	Lines                    []CODEntry
}

// CODEntry is one line of a statement.
type CODEntry struct {
	Tracking string
	Amount   int64
}

// CODRecorded is what payment made of a statement: Orders is empty when it was recorded before.
type CODRecorded struct {
	ID      string
	Already bool
	Orders  []CODOutcome
}

// CODImport is what importing a statement came to for the staff: Rejected is set (and nothing recorded) when a line fits
// no delivered COD order; Collected, Short and Overpaid are order numbers (Short and Overpaid with their amounts).
type CODImport struct {
	ID              string
	Already         bool
	Collected       []string
	Short, Overpaid []CODShortfall
	Rejected        []CODRejected
}

// CODShortfall is an order whose statements add up to Settled against the Expected amount.
type CODShortfall struct {
	Number            string
	Expected, Settled int64
}

// CODRejected is a line that fits no delivered COD order, and why.
type CODRejected struct{ Tracking, Problem string }
