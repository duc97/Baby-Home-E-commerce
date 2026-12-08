package handler

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// locale maps the contract's enum to the domain's; UNSPECIFIED becomes "", which the service
// rejects as an invalid argument — required fields are validated in one place.
func locale(l catalogv1.Locale) model.Locale {
	switch l {
	case catalogv1.Locale_LOCALE_VI:
		return model.LocaleVI
	case catalogv1.Locale_LOCALE_EN:
		return model.LocaleEN
	default:
		return ""
	}
}

// sortOf and audienceOf map an unknown enum value to one the service refuses, not to a default.
func sortOf(s catalogv1.ProductSort) model.ProductSort {
	switch s {
	case catalogv1.ProductSort_PRODUCT_SORT_UNSPECIFIED:
		return model.SortPriceAsc
	case catalogv1.ProductSort_PRODUCT_SORT_PRICE_DESC:
		return model.SortPriceDesc
	case catalogv1.ProductSort_PRODUCT_SORT_BESTSELLER:
		return model.SortBestseller
	default:
		return "UNKNOWN"
	}
}

func audienceOf(a catalogv1.Audience) model.Audience {
	switch a {
	case catalogv1.Audience_AUDIENCE_UNSPECIFIED:
		return ""
	case catalogv1.Audience_AUDIENCE_BABY:
		return model.AudienceBaby
	case catalogv1.Audience_AUDIENCE_MOTHER:
		return model.AudienceMother
	case catalogv1.Audience_AUDIENCE_PREGNANCY:
		return model.AudiencePregnancy
	default:
		return "UNKNOWN"
	}
}

func toLocale(l model.Locale) catalogv1.Locale {
	switch l {
	case model.LocaleVI:
		return catalogv1.Locale_LOCALE_VI
	case model.LocaleEN:
		return catalogv1.Locale_LOCALE_EN
	default:
		return catalogv1.Locale_LOCALE_UNSPECIFIED
	}
}

func toSlugs(slugs []model.LocalizedSlug) []*catalogv1.LocalizedSlug {
	out := make([]*catalogv1.LocalizedSlug, len(slugs))
	for i, s := range slugs {
		out[i] = &catalogv1.LocalizedSlug{Locale: toLocale(s.Locale), Slug: s.Slug}
	}
	return out
}

func toProduct(p model.Product) *catalogv1.Product {
	skus := make([]*catalogv1.Sku, len(p.Skus))
	for i, s := range p.Skus {
		skus[i] = &catalogv1.Sku{Id: s.ID, SkuCode: s.Code, VariantLabel: s.VariantLabel, IsActive: s.Active}
	}
	return &catalogv1.Product{
		Id: p.ID, Locale: toLocale(p.Locale), Name: p.Name, Slug: p.Slug, Description: p.Description,
		BrandId: p.BrandID, CategoryId: p.CategoryID, ListingPriceVnd: p.ListingPrice,
		PromotionRestricted: p.PromotionRestricted, Slugs: toSlugs(p.Slugs), Skus: skus,
		Brand: &catalogv1.Brand{Id: p.Brand.ID, Name: p.Brand.Name, Slug: p.Brand.Slug}, AgeMinMonths: p.AgeMin,
		AgeMaxMonths: p.AgeMax, IsVietnamese: p.IsVietnamese, IsOrganic: p.IsOrganic, IsBpaFree: p.IsBpaFree,
	}
}

func toProducts(ps []model.Product) []*catalogv1.Product {
	out := make([]*catalogv1.Product, len(ps))
	for i, p := range ps {
		out[i] = toProduct(p)
	}
	return out
}

func toCategories(cats []model.Category) []*catalogv1.Category {
	out := make([]*catalogv1.Category, len(cats))
	for i, c := range cats {
		out[i] = &catalogv1.Category{
			Id: c.ID, ParentId: c.ParentID, Path: c.Path, Locale: toLocale(c.Locale), Name: c.Name,
			Slug: c.Slug, SortOrder: c.SortOrder, Slugs: toSlugs(c.Slugs),
		}
	}
	return out
}

func toSkuPrice(p model.SkuPrice) *catalogv1.SkuPrice {
	out := &catalogv1.SkuPrice{
		SkuId: p.SkuID, PriceVnd: p.Price, RegularPriceVnd: p.RegularPrice, CompareAtPriceVnd: p.CompareAtPrice,
		Source: toPriceSource(p.Source), IsActive: p.Active,
		ProductId: p.ProductID, PromotionRestricted: p.PromotionRestricted, SourceRef: p.SourceRef,
	}
	if !p.ValidUntil.IsZero() {
		out.ValidUntil = timestamppb.New(p.ValidUntil)
	}
	return out
}

func toPriceSource(s model.PriceSource) catalogv1.PriceSource {
	switch s {
	case model.PriceRegular:
		return catalogv1.PriceSource_PRICE_SOURCE_REGULAR
	case model.PriceFlashSale:
		return catalogv1.PriceSource_PRICE_SOURCE_FLASH_SALE
	case model.PriceCampaign:
		return catalogv1.PriceSource_PRICE_SOURCE_CAMPAIGN
	default:
		return catalogv1.PriceSource_PRICE_SOURCE_UNSPECIFIED
	}
}
