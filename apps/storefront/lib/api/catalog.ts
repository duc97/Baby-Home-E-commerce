import "server-only";
import { cache } from "react";
import { notFound, unstable_rethrow } from "next/navigation";
import { getTranslations } from "next-intl/server";
import {
  GatewayError,
  type Locale,
  type ProductCardFragment,
  type TypedDocumentString,
} from "@nhabe/api-client";
import type { Category, Product } from "@/types/product";
import { ageLabel } from "@/lib/age-label";
import { ageBand } from "@/lib/age-bands";
import { gateway } from "./gateway";
import {
  CatalogQuery,
  CategoriesQuery,
  HomeQuery,
  ProductQuery,
  RatingSummaryQuery,
  SearchQuery,
} from "./queries";

export const PAGE_SIZE = 24;

/** The gateway's `Locale` for a URL locale (routing.locales). */
export const gqlLocale = (locale: string) => locale.toUpperCase() as Locale;

/** A malformed cursor or id is the visitor's mistake, not an outage: a 404, not the error page. */
export async function run<R, V>(doc: TypedDocumentString<R, V>, variables: V): Promise<R> {
  try {
    return await gateway(doc, variables);
  } catch (e) {
    if (e instanceof GatewayError && e.code === "BAD_USER_INPUT") notFound();
    throw e;
  }
}

async function toProducts(locale: string, nodes: ProductCardFragment[]): Promise<Product[]> {
  const t = await getTranslations({ locale, namespace: "Age" });
  return nodes.map((p) => {
    const active = p.skus.filter((s) => s.isActive);
    return {
      id: p.id,
      slug: p.slug,
      name: p.name,
      brand: p.brand.name,
      ageLabel: ageLabel(t, p.ageMinMonths, p.ageMaxMonths),
      price: p.listingPrice,
      isVietnamese: p.isVietnamese,
      image: p.images[0] ?? null,
      sku:
        active.length === 1 && active[0].price != null
          ? { id: active[0].id, price: active[0].price }
          : null,
    };
  });
}

// `cache` shares one gateway call between `generateMetadata` and the page of the same request
// (the gateway client itself is `no-store`).
export const getHome = cache(async (locale: string) => {
  const data = await run(HomeQuery, { locale: gqlLocale(locale) });
  return {
    products: await toProducts(locale, data.products.nodes),
    categories: data.categories.filter((c) => !c.parentId),
  };
});

/** The average rating, or null until there is one. A headline extra: if it cannot be had, the page shows no figure instead of failing. */
export const getRatingSummary = cache(async () => {
  try {
    return (await gateway(RatingSummaryQuery, {})).ratingSummary;
  } catch (e) {
    unstable_rethrow(e); // Next's own control-flow errors (dynamic rendering) are not failures
    console.error(JSON.stringify({ msg: "rating summary failed", error: (e as Error).name }));
    return null;
  }
});

export const getCategories = cache(async (locale: string): Promise<Category[]> => {
  const data = await run(CategoriesQuery, { locale: gqlLocale(locale) });
  return data.categories.map(({ id, name, slug }) => ({ id, name, slug }));
});

export const getCatalog = cache(
  async (
    locale: string,
    categoryId: string | null,
    after: string | null,
    first = PAGE_SIZE,
    age: string | null = null, // an AGE_BANDS id
  ) => {
    const band = ageBand(age);
    const { products } = await run(CatalogQuery, {
      locale: gqlLocale(locale),
      first,
      after,
      categoryId,
      filter: band ? { ageFromMonths: band.from, ageToMonths: band.to } : null,
    });
    return {
      products: await toProducts(locale, products.nodes),
      endCursor: products.pageInfo.hasNextPage ? products.pageInfo.endCursor : null,
    };
  },
);

/** The product behind a storefront slug, or null. Compare its `slug` with the one asked for: they differ for an old or other-language link. */
export const getProduct = cache(async (locale: string, slug: string) => {
  const data = await run(ProductQuery, { locale: gqlLocale(locale), slug });
  return data.product;
});

/**
 * Products matching an already validated query (lib/search-query.ts), best match first, at most 24;
 * null when search is busy or down (the gateway's SERVICE_UNAVAILABLE), which the page shows as
 * "try again" rather than the error page.
 */
export async function searchProducts(locale: string, query: string) {
  try {
    const { search } = await run(SearchQuery, { locale: gqlLocale(locale), query });
    return await toProducts(locale, search.nodes);
  } catch (e) {
    if (e instanceof GatewayError && e.code === "SERVICE_UNAVAILABLE") return null;
    throw e;
  }
}
