package model

import "time"

// PriceSource says where a charged price comes from.
type PriceSource string

// Price sources: a SKU's regular price, or a price schedule (sku_price_schedules.source).
const (
	PriceRegular   PriceSource = "REGULAR"
	PriceFlashSale PriceSource = "FLASH_SALE"
	PriceCampaign  PriceSource = "CAMPAIGN"
)

// ScheduledPrice is a price schedule in effect.
type ScheduledPrice struct {
	Price     int64
	Source    PriceSource
	SourceRef string // the flash sale / campaign id (order's quota is keyed on it), "" if none
	EndsAt    time.Time
}

// SkuPricing is the raw input to the pricing rule at one instant.
type SkuPricing struct {
	SkuID               string
	ProductID           string
	RegularPrice        int64
	CompareAtPrice      int64 // 0 = none
	Active              bool  // skus.is_active
	ProductActive       bool  // products.status = 'ACTIVE'
	PromotionRestricted bool
	Current             *ScheduledPrice // the schedule in effect, if any
	NextStart           *time.Time      // when the next schedule starts, if any
}

// SkuPrice is the price to charge now.
type SkuPrice struct {
	SkuID               string
	ProductID           string
	Price               int64
	RegularPrice        int64
	CompareAtPrice      int64
	Source              PriceSource
	SourceRef           string    // set for FLASH_SALE/CAMPAIGN: order checks its quota by it
	ValidUntil          time.Time // zero = nothing planned; callers must not cache beyond it
	Active              bool      // buyable: the SKU and its product are both active
	PromotionRestricted bool      // order snapshots it (order_items.promotion_restricted)
}

// FlashPrice is the sale price of one SKU in a flash sale.
type FlashPrice struct {
	SkuID string
	Price int64
}
