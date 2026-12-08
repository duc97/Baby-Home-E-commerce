import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { getTranslations } from "next-intl/server";
import { getLocaleAlternates, Link } from "@/i18n/navigation";
import { getArticles } from "@/lib/api/content";
import { Breadcrumb } from "@/components/ui/Breadcrumb";
import { ArticleGrid } from "@/components/article/ArticleGrid";

export async function generateMetadata({
  params,
  searchParams,
}: PageProps<"/[locale]/article">): Promise<Metadata> {
  const { locale } = await params;
  const { after } = await searchParams;
  const t = await getTranslations("ArticlePage");
  return {
    title: t("listTitle"),
    description: t("listSubtitle"),
    // Later pages are not for search engines.
    alternates: after ? undefined : getLocaleAlternates("/article", locale),
    robots: after ? { index: false } : undefined,
  };
}

export default async function ArticlesPage({
  params,
  searchParams,
}: PageProps<"/[locale]/article">) {
  const { locale } = await params;
  const { after } = await searchParams;
  // A cursor is one short opaque token; anything else is a bad link.
  if (after !== undefined && (typeof after !== "string" || !/^[\w=-]{1,200}$/.test(after))) {
    notFound();
  }
  const [t, { articles, endCursor }] = await Promise.all([
    getTranslations("ArticlePage"),
    getArticles(locale, after ?? null),
  ]);

  return (
    <section className="container-page pt-5.5">
      <Breadcrumb
        items={[{ label: t("breadcrumbHome"), href: "/" }, { label: t("breadcrumbArticles") }]}
      />
      <div className="mb-8 rounded-[28px] bg-[linear-gradient(135deg,var(--color-cream)_0%,var(--color-pink)_100%)] p-[clamp(26px,3.5vw,44px)] shadow-lg">
        <p className="mb-1 font-script text-2xl text-coral">{t("listEyebrow")}</p>
        <h1 className="mb-3 text-[clamp(28px,3.4vw,42px)] font-bold text-ink">
          {t("listHeading")}
        </h1>
        <p className="max-w-[560px] text-pretty text-base leading-[1.7] text-label">
          {t("listSubtitle")}
        </p>
      </div>

      {articles.length === 0 ? (
        <p className="py-10 text-center text-base font-semibold text-muted">{t("empty")}</p>
      ) : (
        <ArticleGrid articles={articles} />
      )}

      {endCursor && (
        <div className="mt-10 flex justify-center">
          <Link
            href={{ pathname: "/article", query: { after: endCursor } }}
            className="rounded-pill border border-border bg-white px-[18px] py-2.5 text-sm font-bold text-label"
          >
            {t("nextPage")}
          </Link>
        </div>
      )}
    </section>
  );
}
