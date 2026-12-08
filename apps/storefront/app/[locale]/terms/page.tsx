import type { Metadata } from "next";
import { getLocale } from "next-intl/server";
import { getLocaleAlternates } from "@/i18n/navigation";
import { TERMS } from "./content";

export async function generateMetadata(): Promise<Metadata> {
  const doc = TERMS[await getLocale()] ?? TERMS.vi;
  return { title: doc.title, alternates: getLocaleAlternates("/terms") };
}

export default async function TermsPage() {
  const doc = TERMS[await getLocale()] ?? TERMS.vi;
  return (
    <article className="container-page max-w-[760px] pt-10 pb-20">
      <h1 className="mb-3 text-[clamp(24px,3vw,32px)] font-bold text-ink">{doc.title}</h1>
      <p className="mb-8 rounded-lg bg-cream-2 px-4 py-3 text-[14px] text-muted-2">
        {doc.draftNotice}
      </p>
      {doc.sections.map((s) => (
        <section key={s.heading} className="mb-6">
          <h2 className="mb-2 text-[19px] font-bold text-ink">{s.heading}</h2>
          {s.paragraphs.map((p) => (
            <p key={p} className="mb-2 text-[15px] leading-[1.7] text-ink-soft">
              {p}
            </p>
          ))}
        </section>
      ))}
    </article>
  );
}
