import { getTranslations } from "next-intl/server";
import { Link } from "@/i18n/navigation";
import { AGE_BANDS } from "@/lib/age-bands";
import { SectionHeading } from "@/components/ui/SectionHeading";

/** The four ages the catalog can filter by, as big buttons: the hero's "choose by age" lands here. */
export async function AgeShortcuts() {
  const t = await getTranslations("AgeShortcuts");
  const tAge = await getTranslations("Header");

  return (
    <section id="ages" className="container-page section-pad">
      <SectionHeading eyebrow={t("eyebrow")} title={t("title")} />
      <div className="grid grid-cols-2 gap-4 md:grid-cols-4 md:gap-5">
        {AGE_BANDS.map((b) => (
          <Link
            key={b.id}
            href={{ pathname: "/catalog", query: { age: b.id } }}
            className="flex items-center justify-center rounded-lg border border-border bg-white px-4 py-7 text-center font-heading text-lg font-bold text-ink shadow-lg transition-[transform,box-shadow,border-color] duration-300 ease-[cubic-bezier(.34,1.56,.64,1)] hover:-translate-y-2 hover:border-coral hover:shadow-hover"
          >
            {tAge(b.label)}
          </Link>
        ))}
      </div>
    </section>
  );
}
