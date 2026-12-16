// Package model is catalog's innermost ring: domain types and errors only, standard
// library only (enforced by depguard, docs/backend-plan.html §10.1).
package model

import (
	"errors"
	"slices"
)

// Domain errors. Outer layers map them to transport codes (HTTP 404/400, gRPC NotFound…)
// and test them with errors.Is; they never leak a driver or protocol error type.
var (
	ErrNotFound        = errors.New("not found")
	ErrInvalidArgument = errors.New("invalid argument")
	ErrBusy            = errors.New("busy") // too many of an expensive call at once; retry later
)

// Locale is a content language (docs/backend-plan.html §4.2: vi + en from launch).
type Locale string

// Supported locales.
const (
	LocaleVI Locale = "vi"
	LocaleEN Locale = "en"
)

// FallbackLocale is the translation every product and category must have; a read in a
// locale without a translation returns this one instead (docs/database-design.html §2.3).
const FallbackLocale = LocaleEN

// Valid reports whether l is a supported locale.
func (l Locale) Valid() bool { return slices.Contains(SupportedLocales(), l) }

// SupportedLocales returns every supported locale, sorted.
func SupportedLocales() []Locale { return []Locale{LocaleEN, LocaleVI} }

// LocalizedSlug lets the language switcher land on the same item in another locale.
type LocalizedSlug struct {
	Locale Locale
	Slug   string
}

// ProductStatus is the product's lifecycle state.
type ProductStatus string

// Product statuses (catalog.products.status).
const (
	ProductDraft    ProductStatus = "DRAFT"
	ProductActive   ProductStatus = "ACTIVE"
	ProductArchived ProductStatus = "ARCHIVED"
)

// Product is one product as seen in one locale.
type Product struct {
	ID string
	// Locale is the language Name, Slug and Description are in: the requested one, or
	// FallbackLocale when the product has no translation in it.
	Locale      Locale
	Name        string
	Slug        string
	Description string
	Status      ProductStatus
	BrandID     string
	CategoryID  string
	// ListingPrice is the lowest current SKU price in VND, for sorting and display only —
	// the price charged always comes from GetPrices. 0 = not priced (only outside ACTIVE).
	ListingPrice        int64
	PromotionRestricted bool            // infant formula under 24 months: no vouchers/points/flash sales
	Slugs               []LocalizedSlug // every supported locale; filled by GetProduct only
	Skus                []Sku           // filled by GetProduct only
	Brand               Brand
	// The age the product suits, in months: AgeMin up to, excluding, AgeMax; nil = no upper limit.
	AgeMin                             int32
	AgeMax                             *int32
	IsVietnamese, IsOrganic, IsBpaFree bool
	// SoldCount (30 days) is filled by the bestseller listing only, to build its page token.
	SoldCount int32
}

// RatingSummary totals the ratings of every active product.
type RatingSummary struct {
	Sum, Count int64
}

// Brand is a product's maker; brands are not translated.
type Brand struct {
	ID, Name, Slug string
}

// Sku is one sellable variant of a product.
type Sku struct {
	ID           string
	Code         string
	VariantLabel string // empty when the product has a single SKU
	Active       bool
}

// ProductSort is the order ListProducts pages in.
type ProductSort string

// Sorts; the zero value is price ascending.
const (
	SortPriceAsc   ProductSort = ""
	SortPriceDesc  ProductSort = "PRICE_DESC"
	SortBestseller ProductSort = "BESTSELLER" // units sold in the last 30 days, most first
)

// Audience is who a product is for; "" = any.
type Audience string

// Audiences (catalog.products.audience).
const (
	AudienceBaby      Audience = "BABY"
	AudienceMother    Audience = "MOTHER"
	AudiencePregnancy Audience = "PREGNANCY"
)

// ProductCursor is a position in the order ListProducts pages through: (ListingPrice, ID) for
// the price sorts, (SoldCount, ID) for BESTSELLER.
type ProductCursor struct {
	Sort         ProductSort
	ListingPrice int64
	SoldCount    int32
	ID           string
}

// ProductFilter narrows a listing; nil/empty fields do not filter.
type ProductFilter struct {
	MinPrice, MaxPrice *int64 // VND, inclusive
	// AgeFrom/AgeTo (both or neither) keep BABY products whose age range overlaps [AgeFrom, AgeTo).
	AgeFrom, AgeTo *int32
	Audience       Audience
}

// ProductQuery is one page request of active products.
type ProductQuery struct {
	Locale     Locale
	CategoryID string // optional: that category and its descendants
	// CategoryIsLeaf says CategoryID has no sub-categories, which allows the cheaper equality filter.
	CategoryIsLeaf bool
	Filter         ProductFilter
	Sort           ProductSort
	After          *ProductCursor // nil for the first page
	Limit          int
}

// ListRequest is ListProducts's input, as validated by the service.
type ListRequest struct {
	Locale      Locale
	CategoryID  string
	PageSize    int // 0 = default
	PageToken   string
	Sort        ProductSort
	Filter      ProductFilter
	PriceFacets bool
}

// PriceFacet is the number of products in the price bucket [Min, Max); Max is nil for the last.
type PriceFacet struct {
	Min   int64
	Max   *int64
	Count int64
}

// ProductPage is one page of products; NextPageToken is empty on the last page.
type ProductPage struct {
	Products      []Product
	NextPageToken string
	PriceFacets   []PriceFacet // only when asked for
}

// Category is one category as seen in one locale.
type Category struct {
	ID        string
	ParentID  string   // empty for a root
	Path      []string // ancestors including itself, root first
	Locale    Locale   // as for Product.Locale: requested, or FallbackLocale
	Name      string
	Slug      string
	SortOrder int32
	Slugs     []LocalizedSlug // every supported locale
}
