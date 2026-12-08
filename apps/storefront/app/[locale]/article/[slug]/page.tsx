import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { getFormatter, getTranslations } from "next-intl/server";
import type { ArticleQuery } from "@nhabe/api-client";
import { getPathname, permanentRedirect } from "@/i18n/navigation";
import { getArticle, getLatestArticles } from "@/lib/api/content";
import { absoluteUrl } from "@/lib/site";
import { Breadcrumb } from "@/components/ui/Breadcrumb";
import { Badge } from "@/components/ui/Badge";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";
import { NewsletterForm } from "@/components/ui/NewsletterForm";
import { ArticleGrid } from "@/components/article/ArticleGrid";
import { JsonLd } from "@/components/seo/JsonLd";

type Article = NonNullable<ArticleQuery["article"]>;

/** The article's URL in a language it has; the text's own language is the canonical one. */
const articlePath = (slug: string, locale: string) =>
  getPathname({ href: `/article/${slug}`, locale: locale.toLowerCase() });

export async function generateMetadata({
  params,
}: PageProps<"/[locale]/article/[slug]">): Promise<Metadata> {
  const { locale, slug } = await params;
  const article = await getArticle(locale, slug);
  if (!article) return {};
  return {
    title: `${article.title} — Nhà Bé`,
    description: article.excerpt || undefined,
    alternates: {
      canonical: articlePath(article.slug, article.locale),
      languages: Object.fromEntries(
        article.slugs.map(({ locale: l, slug: s }) => [l.toLowerCase(), articlePath(s, l)]),
      ),
    },
    openGraph: {
      type: "article",
      siteName: "Nhà Bé",
      title: article.title,
      description: article.excerpt || undefined,
      locale: article.locale.toLowerCase(),
      publishedTime: article.publishedAt,
      authors: [article.author.name],
    },
  };
}

const H2 = "mt-4 mb-3 text-pretty text-[clamp(23px,2.6vw,29px)] leading-[1.3] font-bold text-ink";
const P = "mb-6.5 text-pretty text-lg leading-[1.85] text-ink-soft";

/** One body block, in the look of the original mock article. Text is plain, never HTML. */
function Block({ block }: { block: Article["blocks"][number] }) {
  switch (block.type) {
    case "HEADING":
      return <h2 className={H2}>{block.text}</h2>;
    case "QUOTE":
      return (
        <blockquote className="mb-6.5 rounded-lg bg-cream px-7.5 py-7">
          <p className="text-pretty font-script text-2xl leading-[1.5] text-coral-dark">
            {block.text}
          </p>
        </blockquote>
      );
    case "LIST":
      return (
        <ol className="mb-6.5 flex flex-col gap-3.5 rounded-lg bg-white p-7 shadow-md">
          {(block.items ?? []).map((item, i) => (
            <li key={i} className="flex items-start gap-3.5">
              <span className="mt-0.5 flex h-6.5 w-6.5 shrink-0 items-center justify-center rounded-full bg-green-bg text-[13.5px] font-bold text-green-text">
                {i + 1}
              </span>
              <div className="text-pretty text-base leading-[1.7] text-ink-soft">
                <strong className="text-ink">{item.title}</strong> {item.text}
              </div>
            </li>
          ))}
        </ol>
      );
    default:
      return <p className={`${P} whitespace-pre-line`}>{block.text}</p>;
  }
}

export default async function ArticlePage({ params }: PageProps<"/[locale]/article/[slug]">) {
  const { locale, slug } = await params;
  const article = await getArticle(locale, slug);
  if (!article) notFound();
  // A renamed article or the other language's slug: one URL per page, for search engines.
  if (article.slug !== slug) permanentRedirect({ href: `/article/${article.slug}`, locale });

  const [t, format, latest] = await Promise.all([
    getTranslations("ArticlePage"),
    getFormatter(),
    getLatestArticles(locale, 4),
  ]);
  const related = latest.filter((a) => a.id !== article.id).slice(0, 3);
  const url = absoluteUrl(articlePath(article.slug, article.locale));

  return (
    <>
      <JsonLd
        data={{
          "@context": "https://schema.org",
          "@type": "Article",
          headline: article.title,
          description: article.excerpt,
          datePublished: article.publishedAt,
          inLanguage: article.locale.toLowerCase(),
          author: { "@type": "Person", name: article.author.name },
          publisher: { "@type": "Organization", name: "Nhà Bé" },
          mainEntityOfPage: url,
          url,
        }}
      />
      <article className="container-narrow pt-7" lang={article.locale.toLowerCase()}>
        <Breadcrumb
          items={[
            { label: t("breadcrumbHome"), href: "/" },
            { label: t("breadcrumbArticles"), href: "/article" },
            ...(article.tag ? [{ label: article.tag.name }] : []),
          ]}
        />
        {article.tag && (
          <Badge variant="age" size="lg">
            {article.tag.name}
          </Badge>
        )}
        <h1 className="mt-4 mb-4 text-pretty text-[clamp(30px,4vw,46px)] leading-[1.2] font-bold text-ink">
          {article.title}
        </h1>
        {article.excerpt && (
          <p className="mb-5.5 text-pretty text-lg leading-[1.75] text-muted">{article.excerpt}</p>
        )}
        <div className="flex flex-wrap items-center gap-3.5 border-b border-border-3 pb-6.5">
          <PlaceholderImage label="Ảnh" shape="circle" className="h-12 w-12 shrink-0" />
          <div>
            <div className="text-[15px] font-bold text-ink">{article.author.name}</div>
            {article.author.role && (
              <div className="text-[13px] font-semibold text-muted-2">{article.author.role}</div>
            )}
          </div>
          <span className="ml-auto text-[13px] font-semibold text-muted-3">
            {format.dateTime(new Date(article.publishedAt), { dateStyle: "medium" })} ·{" "}
            {t("readMinutes", { minutes: article.readMinutes })}
          </span>
        </div>
      </article>

      <div className="container-page mt-8 max-w-[1000px]">
        <PlaceholderImage
          label="Ảnh bài viết"
          className="h-[clamp(240px,34vw,420px)] shadow-[0_16px_38px_rgba(196,150,120,.18)]"
        />
      </div>

      <div className="container-narrow pt-10" lang={article.locale.toLowerCase()}>
        {article.blocks.map((block, i) => (
          <Block key={i} block={block} />
        ))}
      </div>

      {related.length > 0 && (
        <section className="container-page section-pad">
          <h2 className="mb-6 font-heading text-[clamp(26px,3vw,38px)] font-bold text-ink">
            {t("relatedArticlesTitle")}
          </h2>
          <ArticleGrid articles={related} excerpt={false} />
        </section>
      )}

      <section className="container-page mt-[72px]">
        <div className="grid grid-cols-[repeat(auto-fit,minmax(300px,1fr))] items-center gap-8 rounded-2xl bg-[linear-gradient(135deg,var(--color-pink)_0%,var(--color-cream-2)_100%)] p-[clamp(28px,4vw,52px)] shadow-lg">
          <div>
            <p className="mb-1.5 font-script text-[28px] text-coral-dark">
              {t("newsletterScript")}
            </p>
            <h2 className="mb-3 text-[clamp(26px,3vw,34px)] font-bold text-ink">
              {t("newsletterTitle")}
            </h2>
            <p className="max-w-[440px] text-pretty text-base leading-[1.7] text-label">
              {t("newsletterBody")}
            </p>
          </div>
          <NewsletterForm />
        </div>
      </section>
    </>
  );
}
