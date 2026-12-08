package catalog

import (
	"math"

	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
)

// conv maps a slice; the result is never nil, so GraphQL sees an empty list, not null.
func conv[T, U any](in []T, f func(T) U) []U {
	out := make([]U, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

// byID maps a slice to a map keyed by f's id.
func byID[T, U any](in []T, f func(T) (string, U)) map[string]U {
	out := make(map[string]U, len(in))
	for _, v := range in {
		id, u := f(v)
		out[id] = u
	}
	return out
}

func locale(l catalogv1.Locale) model.Locale {
	if l == catalogv1.Locale_LOCALE_VI {
		return model.LocaleVi
	}
	return model.LocaleEn
}

func protoLocale(l model.Locale) catalogv1.Locale {
	if l == model.LocaleVi {
		return catalogv1.Locale_LOCALE_VI
	}
	return catalogv1.Locale_LOCALE_EN
}

var protoSort = map[model.ProductSort]catalogv1.ProductSort{
	model.ProductSortPriceAsc:   catalogv1.ProductSort_PRODUCT_SORT_UNSPECIFIED,
	model.ProductSortPriceDesc:  catalogv1.ProductSort_PRODUCT_SORT_PRICE_DESC,
	model.ProductSortBestseller: catalogv1.ProductSort_PRODUCT_SORT_BESTSELLER,
}

var protoAudience = map[model.Audience]catalogv1.Audience{
	model.AudienceBaby:      catalogv1.Audience_AUDIENCE_BABY,
	model.AudienceMother:    catalogv1.Audience_AUDIENCE_MOTHER,
	model.AudiencePregnancy: catalogv1.Audience_AUDIENCE_PREGNANCY,
}

// int32Ptr narrows a GraphQL Int (a Go int here) without wrapping: a value too big for int32 saturates,
// and catalog refuses it, where a wrapped one could turn into a valid age.
func int32Ptr(n *int) *int32 {
	if n == nil {
		return nil
	}
	v := int32(max(math.MinInt32, min(math.MaxInt32, *n))) // #nosec G115 -- clamped above
	return &v
}

func slug(s *catalogv1.LocalizedSlug) *model.LocalizedSlug {
	return &model.LocalizedSlug{Locale: locale(s.GetLocale()), Slug: s.GetSlug()}
}

// product converts a product read in locale requested. Only a detail read carries slugs and
// SKUs; for a list they stay nil, which tells the resolvers to fetch them when a query asks.
func product(p *catalogv1.Product, requested model.Locale, detail bool) *model.Product {
	m := &model.Product{
		ID: p.GetId(), Locale: locale(p.GetLocale()), Name: p.GetName(), Slug: p.GetSlug(), Description: p.GetDescription(),
		BrandID: p.GetBrandId(), CategoryID: p.GetCategoryId(), ListingPrice: p.GetListingPriceVnd(),
		PromotionRestricted: p.GetPromotionRestricted(), RequestedLocale: requested,
		Brand:        &model.Brand{ID: p.GetBrand().GetId(), Name: p.GetBrand().GetName(), Slug: p.GetBrand().GetSlug()},
		AgeMinMonths: int(p.GetAgeMinMonths()), IsVietnamese: p.GetIsVietnamese(), IsOrganic: p.GetIsOrganic(), IsBpaFree: p.GetIsBpaFree(),
	}
	if p.AgeMaxMonths != nil {
		age := int(p.GetAgeMaxMonths())
		m.AgeMaxMonths = &age
	}
	if detail {
		m.Slugs = conv(p.GetSlugs(), slug)
		m.Skus = conv(p.GetSkus(), func(s *catalogv1.Sku) *model.Sku {
			return &model.Sku{ID: s.GetId(), Code: s.GetSkuCode(), VariantLabel: s.GetVariantLabel(), IsActive: s.GetIsActive()}
		})
	}
	return m
}

func category(c *catalogv1.Category) *model.Category {
	m := &model.Category{
		ID: c.GetId(), Path: c.GetPath(), Locale: locale(c.GetLocale()), Name: c.GetName(), Slug: c.GetSlug(),
		Slugs: conv(c.GetSlugs(), slug), SortOrder: int(c.GetSortOrder()),
	}
	if parent := c.GetParentId(); parent != "" {
		m.ParentID = &parent
	}
	return m
}
