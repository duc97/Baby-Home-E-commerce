import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { getLocale } from "next-intl/server";
import { getLocaleAlternates } from "@/i18n/navigation";
import { DRAFT_NOTICE, INFO, isInfoSlug } from "../content";

const docFor = (slug: string, locale: string) =>
  isInfoSlug(slug) ? INFO[slug][locale === "en" ? "en" : "vi"] : null;

export async function generateMetadata({
  params,
}: PageProps<"/[locale]/info/[slug]">): Promise<Metadata> {
  const { slug, locale } = await params;
  const doc = docFor(slug, locale);
  if (!doc) return {};
  return {
    title: doc.title,
    description: doc.intro,
    alternates: getLocaleAlternates(`/info/${slug}`, locale),
  };
}

export default async function InfoPage({ params }: PageProps<"/[locale]/info/[slug]">) {
  const { slug } = await params;
  const locale = await getLocale();
  const doc = docFor(slug, locale);
  if (!doc) notFound();

  return (
    <article className="container-page max-w-[760px] pt-10 pb-20">
      <h1 className="mb-3 text-[clamp(24px,3vw,32px)] font-bold text-ink">{doc.title}</h1>
      <p className="mb-5 text-[16px] leading-[1.7] text-ink-soft">{doc.intro}</p>
      <p className="mb-8 rounded-lg bg-cream-2 px-4 py-3 text-[14px] text-muted-2">
        {DRAFT_NOTICE[locale] ?? DRAFT_NOTICE.vi}
      </p>
      {doc.sections.map((s) => (
        <section key={s.heading} className="mb-6">
          <h2 className="mb-2 text-[19px] font-bold text-ink">{s.heading}</h2>
          {s.paragraphs?.map((p) => (
            <p key={p} className="mb-2 text-[15px] leading-[1.7] text-ink-soft">
              {p}
            </p>
          ))}
          {s.items && (
            <ul className="list-disc space-y-1.5 pl-5 text-[15px] leading-[1.7] text-ink-soft">
              {s.items.map((it) => (
                <li key={it}>{it}</li>
              ))}
            </ul>
          )}
        </section>
      ))}
    </article>
  );
}
