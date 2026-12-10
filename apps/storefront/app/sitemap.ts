import type { MetadataRoute } from "next";
import { unstable_rethrow } from "next/navigation";
import { getPathname } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { gateway } from "@/lib/api/gateway";
import { gqlLocale } from "@/lib/api/catalog";
import { ArticlesQuery, SitemapProductsQuery } from "@/lib/api/queries";
import { absoluteUrl } from "@/lib/site";
import { INFO_SLUGS } from "./[locale]/info/content";

const STATIC_PATHS = [
  "/",
  "/catalog",
  "/article",
  "/terms",
  ...INFO_SLUGS.map((s) => `/info/${s}`),
];
// A sitemap holds at most 50,000 URLs: stop well before (2 locales × 100 pages × 100).
const MAX_PAGES = 100;

/** Every slug of a paginated list, in one locale. */
async function slugs(
  next: (after: string | null) => Promise<{
    nodes: { slug: string }[];
    pageInfo: { hasNextPage: boolean; endCursor?: string | null };
  }>,
) {
  const out: string[] = [];
  let after: string | null = null;
  for (let page = 0; page < MAX_PAGES; page++) {
    const { nodes, pageInfo } = await next(after);
    out.push(...nodes.map((n) => n.slug));
    if (!pageInfo.hasNextPage || !pageInfo.endCursor) break;
    after = pageInfo.endCursor;
  }
  return out;
}

const url = (href: string, locale: string) => absoluteUrl(getPathname({ href, locale }));

// Rendered per request (the gateway call reads request headers), never at build time.
export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  const entries: MetadataRoute.Sitemap = STATIC_PATHS.map((path) => ({
    url: url(path, routing.defaultLocale),
    alternates: {
      languages: Object.fromEntries(routing.locales.map((l) => [l, url(path, l)])),
    },
  }));

  for (const locale of routing.locales) {
    const l = gqlLocale(locale);
    try {
      const [products, articles] = await Promise.all([
        slugs(
          async (after) =>
            (await gateway(SitemapProductsQuery, { locale: l, first: 100, after })).products,
        ),
        slugs(
          async (after) => (await gateway(ArticlesQuery, { locale: l, first: 50, after })).articles,
        ),
      ]);
      entries.push(
        ...products.map((s) => ({ url: url(`/product/${s}`, locale) })),
        ...articles.map((s) => ({ url: url(`/article/${s}`, locale) })),
      );
    } catch (e) {
      // Gateway down: the static pages are still a valid sitemap.
      unstable_rethrow(e);
      console.error(
        JSON.stringify({ msg: "sitemap: gateway failed", locale, error: (e as Error).name }),
      );
    }
  }
  return entries;
}
