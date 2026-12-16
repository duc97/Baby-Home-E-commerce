package model

import (
	"errors"
	"time"
)

// Kinds of admin errors beyond ErrNotFound and ErrInvalidArgument.
var (
	ErrAlreadyExists      = errors.New("already exists")
	ErrFailedPrecondition = errors.New("failed precondition")
	ErrUnauthenticated    = errors.New("unauthenticated")
)

// Reason is an admin error with a code the admin app switches on; Kind says which transport code it is.
type Reason struct {
	Kind error
	Code string
}

func (r *Reason) Error() string { return r.Code }

// Unwrap lets errors.Is find the Kind.
func (r *Reason) Unwrap() error { return r.Kind }

// The reasons an admin write is refused for.
var (
	ErrSlugTaken              = &Reason{ErrAlreadyExists, "SLUG_TAKEN"}
	ErrSkuCodeTaken           = &Reason{ErrAlreadyExists, "SKU_CODE_TAKEN"}
	ErrBarcodeTaken           = &Reason{ErrAlreadyExists, "BARCODE_TAKEN"}
	ErrDuplicateCombination   = &Reason{ErrAlreadyExists, "DUPLICATE_COMBINATION"}
	ErrScheduleOverlap        = &Reason{ErrAlreadyExists, "SCHEDULE_OVERLAP"}
	ErrFlashSaleIDReused      = &Reason{ErrAlreadyExists, "FLASH_SALE_ID_REUSED"}
	ErrVersionConflict        = &Reason{ErrFailedPrecondition, "VERSION_CONFLICT"}
	ErrLastActiveSku          = &Reason{ErrFailedPrecondition, "LAST_ACTIVE_SKU"}
	ErrActivationRequirements = &Reason{ErrFailedPrecondition, "ACTIVATION_REQUIREMENTS"}
	ErrLargePriceChange       = &Reason{ErrFailedPrecondition, "LARGE_PRICE_CHANGE"}
	ErrOwnRequest             = &Reason{ErrFailedPrecondition, "OWN_REQUEST"}
	ErrPromotionRestricted    = &Reason{ErrFailedPrecondition, "PROMOTION_RESTRICTED"}
	ErrActiveSchedules        = &Reason{ErrFailedPrecondition, "ACTIVE_SCHEDULES"}
	ErrScheduleAbovePrice     = &Reason{ErrFailedPrecondition, "SCHEDULE_ABOVE_PRICE"}
	ErrBundleRestricted       = &Reason{ErrFailedPrecondition, "BUNDLE_RESTRICTED"}
	ErrSalePriceNotLower      = &Reason{ErrFailedPrecondition, "SALE_PRICE_NOT_LOWER"}
	ErrSkuNotFound            = &Reason{ErrInvalidArgument, "SKU_NOT_FOUND"}
	ErrInUseByBundle          = &Reason{ErrFailedPrecondition, "IN_ACTIVE_BUNDLE"}
	ErrStockRefReused         = &Reason{ErrFailedPrecondition, "STOCK_REF_REUSED"}
	ErrLotExpiryMismatch      = &Reason{ErrFailedPrecondition, "LOT_EXPIRY_MISMATCH"}
	ErrStockChanged           = &Reason{ErrFailedPrecondition, "STOCK_CHANGED"}
	ErrBelowReserved          = &Reason{ErrFailedPrecondition, "BELOW_RESERVED"}
	ErrInvalidTransition      = &Reason{ErrInvalidArgument, "INVALID_TRANSITION"}
	ErrSlugRequired           = &Reason{ErrInvalidArgument, "SLUG_REQUIRED"}
)

// UnboundedAge is products.age_max_months for "no upper limit".
const UnboundedAge = 32767

// ProductFields are a product's own columns; nil in an update means "leave as it is".
type ProductFields struct {
	BrandID, CategoryID, Audience                           *string
	AgeMin, AgeMax                                          *int32
	IsVietnamese, IsOrganic, IsBpaFree, PromotionRestricted *bool
	Attributes                                              []byte // a JSON object; nil = not given
}

// TranslationInput is one locale's text; nil fields are not given.
type TranslationInput struct{ Name, Slug, Description *string }

// OptionInput is a variant axis with its values; names and labels are keyed by locale.
type OptionInput struct {
	Names  map[Locale]string
	Values []map[Locale]string
}

// NewProduct is a product to create, with the axes and the price and weight every generated SKU gets.
type NewProduct struct {
	Fields       ProductFields
	Translations map[Locale]TranslationInput
	Options      []OptionInput
	Price        int64
	WeightGrams  int32
	CodePrefix   string
}

// NewSku is a SKU to add to a product that has variant axes: one value of each.
type NewSku struct {
	ValueIDs         []string
	Code, Barcode    string
	Price, CompareAt int64 // CompareAt 0: none
	WeightGrams      int32
}

// SkuPatch is the SKU fields an admin may change here (not the price); nil = leave. Barcode ""
// and CompareAt 0 clear the column.
type SkuPatch struct {
	Code, Barcode *string
	CompareAt     *int64
	WeightGrams   *int32
	Active        *bool
	SortOrder     *int32
}

// PriceChange is a SKU's new regular price; CompareAt 0 clears it. Confirm lets a rise of more than MaxRisePct percent through.
type PriceChange struct {
	Price, CompareAt int64
	Confirm          bool
	MaxRisePct       int64 // set by the service from its tunables, never from a request
	Approved         bool  // set by the approval of a drop of more than half, never from a request
}

// PendingPrice is a drop of more than half that waits for a second ADMIN (P3b).
type PendingPrice struct {
	ID, ProductID, SkuID, RequestedBy string
	Price, CompareAt                  int64
	RequestedAt, ExpiresAt            time.Time
}

// Campaign is a CAMPAIGN price for [Start, End).
type Campaign struct {
	Price      int64
	Start, End time.Time
}

// BundleComponent is qty units of a SKU inside a combo.
type BundleComponent struct {
	SkuID string
	Qty   int32
}

// NewBundle is a combo SKU to add to a product without variant axes.
type NewBundle struct {
	Code             string
	Price, CompareAt int64
	WeightGrams      int32
	Components       []BundleComponent
}

// AdminSchedule is a price schedule that has not ended.
type AdminSchedule struct {
	ID, SkuID, Source string
	Price             int64
	Start, End        time.Time
}

// AdminProduct is a product as the admin sees it, in every locale.
type AdminProduct struct {
	ID                                             string
	Version                                        int32
	Status                                         ProductStatus
	BrandID, CategoryID, Audience                  string
	AgeMin, AgeMax                                 int32
	IsVietnamese, IsOrganic, IsBpaFree, Restricted bool
	Attributes                                     []byte
	ListingPrice                                   int64
	PendingID                                      string // set by SetSkuPrice when the change was filed for approval instead of applied
	Translations                                   map[Locale]AdminTranslation
	Options                                        []AdminOption
	Skus                                           []AdminSku
	SlugHistory                                    []LocalizedSlug
	Schedules                                      []AdminSchedule
}

// AdminTranslation is one locale's text of a product.
type AdminTranslation struct{ Name, Slug, Description string }

// AdminOption is a variant axis.
type AdminOption struct {
	ID       string
	Position int32
	Names    map[Locale]string
	Values   []AdminValue
}

// AdminValue is one value of an axis.
type AdminValue struct {
	ID       string
	Position int32
	Labels   map[Locale]string
}

// AdminSku is a SKU as the admin sees it; ValueIDs are in axis order.
type AdminSku struct {
	ID, Code, Barcode      string
	Price, CompareAt       int64
	WeightGrams, SortOrder int32
	IsBundle, Active       bool
	ValueIDs               []string
	Labels                 map[Locale]string
	Components             []BundleComponent
}

// ReceiptLine is Qty units of a SKU in one lot; ExpiresOn is YYYY-MM-DD, empty for no expiry.
type ReceiptLine struct {
	SkuID, LotCode, ExpiresOn string
	Qty                       int32
}

// StockCount is a lot counted at Counted units by someone who saw Expected.
type StockCount struct {
	LotID             string
	Counted, Expected int32
}

// StockLot is a lot as the admin sees it.
type StockLot struct {
	ID, Code, ExpiresOn string
	OnHand              int32
	ReceivedAt          time.Time
}

// SkuStock is a SKU's stock in the default warehouse.
type SkuStock struct {
	SkuID            string
	OnHand, Reserved int32
	Lots             []StockLot
}

// ProductRow is one line of the staff product list.
type ProductRow struct {
	ID, Name, MatchedSku              string // MatchedSku: the SKU code or barcode hit that q matched, if any
	Version                           int32
	Status                            ProductStatus
	UpdatedAt                         time.Time
	SellingPrice                      int64 // 0 until the product has an active SKU
	OnSchedule                        bool
	ActiveSkus, TotalSkus, OutOfStock int32
	Available                         int32
}

// SkuHit is one SKU found for a picker.
type SkuHit struct{ ID, Code, ProductID, ProductName string }

// AdminProductFilter is what the product list is narrowed by; every field is optional.
type AdminProductFilter struct {
	Statuses               []string
	Q, BrandID, CategoryID string
	OnlyOutOfStock         bool
}

// AdminBrand is a brand picker's option.
type AdminBrand struct{ ID, Name string }

// AdminCategory is a category picker's option; Depth is 1 for a root.
type AdminCategory struct {
	ID, Name string
	Depth    int32
}
