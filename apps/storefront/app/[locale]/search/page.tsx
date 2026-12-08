import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { searchProducts } from "@/lib/api/catalog";
import { searchQuery } from "@/lib/search-query";
import { Breadcrumb } from "@/components/ui/Breadcrumb";
import { LinkButton } from "@/components/ui/Button";
import { ProductGrid } from "@/components/product/ProductGrid";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("SearchPage");
  // Results are per query: not for search engines, and no hreflang (the query is not a page).
  return { title: t("pageTitle"), robots: { index: false, follow: true } };
}

// Reading searchParams makes the route dynamic, which Next answers with
// `Cache-Control: private, no-cache, no-store`, so a CDN never caches a result page.
export default async function SearchPage({ params, searchParams }: PageProps<"/[locale]/search">) {
  const { locale } = await params;
  const q = searchQuery((await searchParams).q);
  const t = await getTranslations("SearchPage");
  // An invalid query is a 200 with a prompt, not a 404: a typed search is never "a bad link".
  const products = q ? await searchProducts(locale, q) : [];
  const busy = products === null;

  return (
    <section className="container-page pt-5.5 pb-8">
      <Breadcrumb items={[{ label: t("breadcrumbHome"), href: "/" }, { label: t("title") }]} />
      <h1 className="mb-6 text-[clamp(24px,3vw,34px)] font-bold text-ink">
        {q ? t("resultsFor", { query: q }) : t("title")}
      </h1>
      {products && products.length > 0 ? (
        <ProductGrid products={products} />
      ) : (
        <div className="flex flex-col items-start gap-4">
          <p className="font-semibold text-muted-2">
            {busy ? t("busy") : q ? t("noResults", { query: q }) : t("prompt")}
          </p>
          <LinkButton href="/catalog" variant="outline">
            {t("browseAll")}
          </LinkButton>
        </div>
      )}
    </section>
  );
}
