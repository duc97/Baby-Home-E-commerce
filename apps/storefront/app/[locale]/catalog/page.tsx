import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { getTranslations } from "next-intl/server";
import { getCatalog, getCategories } from "@/lib/api/catalog";
import { ageBand } from "@/lib/age-bands";
import { Breadcrumb } from "@/components/ui/Breadcrumb";
import { getLocaleAlternates } from "@/i18n/navigation";
import { CatalogBrowser } from "./_components/CatalogBrowser";

export async function generateMetadata({
  params,
  searchParams,
}: PageProps<"/[locale]/catalog">): Promise<Metadata> {
  const { locale } = await params;
  const t = await getTranslations("CatalogPage");
  const { category, age, after } = await searchParams;
  return {
    title: t("pageTitle"),
    // Only the plain listing has the same URL in every language; later pages are not for search engines.
    alternates: category || age || after ? undefined : getLocaleAlternates("/catalog", locale),
    robots: after ? { index: false } : undefined,
  };
}

/** A query parameter we use: one short slug/cursor-like value or absent; anything else is a bad link. */
function param(value: string | string[] | undefined): string | null {
  if (value === undefined) return null;
  if (typeof value !== "string" || !/^[\w=-]{1,200}$/.test(value)) notFound();
  return value;
}

export default async function CatalogPage({
  params,
  searchParams,
}: PageProps<"/[locale]/catalog">) {
  const { locale } = await params;
  const query = await searchParams;
  const slug = param(query.category);
  const after = param(query.after);
  const age = param(query.age);
  if (age && !ageBand(age)) notFound();
  const t = await getTranslations("CatalogPage");

  const categories = await getCategories(locale);
  const category = slug ? categories.find((c) => c.slug === slug) : undefined;
  if (slug && !category) notFound();
  const { products, endCursor } = await getCatalog(
    locale,
    category?.id ?? null,
    after,
    undefined,
    age,
  );

  return (
    <>
      <section className="container-page pt-5.5">
        <Breadcrumb
          items={[{ label: t("breadcrumbHome"), href: "/" }, { label: t("breadcrumbCatalog") }]}
        />
        <div className="rounded-[28px] bg-[linear-gradient(135deg,var(--color-cream)_0%,var(--color-pink)_100%)] p-[clamp(26px,3.5vw,44px)] shadow-lg">
          <p className="mb-1 font-script text-2xl text-coral">{t("eyebrow")}</p>
          <h1 className="mb-3 text-[clamp(28px,3.4vw,42px)] font-bold text-ink">
            {category?.name ?? t("title")}
          </h1>
          <p className="max-w-[560px] text-pretty text-base leading-[1.7] text-label">
            {t("subtitle")}
          </p>
        </div>
      </section>

      <CatalogBrowser
        products={products}
        categories={categories}
        active={slug}
        age={age}
        nextCursor={endCursor}
      />
    </>
  );
}
