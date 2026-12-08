package model

import "errors"

// What the profile calls answer besides data. ErrUnauthenticated covers a missing user and one
// that is not ACTIVE alike, so the answer is no oracle; ErrNotFound covers another user's row and
// a missing one alike (object-level authorisation: the SQL is scoped by the caller's id).
var (
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrNotFound        = errors.New("not found")
	ErrLimitReached    = errors.New("limit reached")
)

// Per-user limits: a household has few children, and an address book no one fills by hand.
const (
	MaxChildren  = 10
	MaxAddresses = 20
)

// Child is a child's profile: a nickname and the month of birth, nothing that identifies them (backend-plan.md §6.3).
type Child struct {
	ID         string
	Nickname   string
	BirthMonth string // YYYY-MM
	Gender     string // FEMALE, MALE or empty
}

// Address is one entry of the address book.
type Address struct {
	ID, Label, RecipientName, Phone, ProvinceCode, WardCode, StreetLine string
	IsDefault                                                           bool
}

// CheckoutAddress is an address with the names of its province and ward, as printed on a waybill.
type CheckoutAddress struct {
	Address
	ProvinceName, WardName string
}

// NotificationPref is the choice for one topic.
type NotificationPref struct {
	Topic   string // ORDER, TIP or PROMO
	Enabled bool
}

// Division is a province or a ward of the reference list.
type Division struct{ Code, Name string }

// Profile is everything GetProfile returns.
type Profile struct {
	MaskedPhone string
	Children    []Child
	Addresses   []Address
	Prefs       []NotificationPref
	Consents    []Consent // the settable purposes only, in SettablePurposes order
	IsStaff     bool      // holds any staff role; a hint for the UI, never an authorization
}
