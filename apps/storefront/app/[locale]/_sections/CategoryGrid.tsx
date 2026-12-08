import { getTranslations } from "next-intl/server";
import { Link } from "@/i18n/navigation";
import type { Category } from "@/types/product";
import { SectionHeading } from "@/components/ui/SectionHeading";

// A category has no icon of its own (the catalog holds none): its initial on a rotating tint.
const TINTS = [
  { tint: "#FDEBC8", ink: "#C89A4B" },
  { tint: "#DDEFE8", ink: "#5C9E86" },
  { tint: "#FADCD9", ink: "#D97B6C" },
  { tint: "#EDE4F5", ink: "#8B72AE" },
];

export async function CategoryGrid({ categories }: { categories: Category[] }) {
  const t = await getTranslations("CategoryGrid");

  return (
    <section id="categories" className="container-page section-pad">
      <SectionHeading eyebrow={t("eyebrow")} title={t("title")} />
      <div className="grid grid-cols-[repeat(auto-fit,minmax(165px,1fr))] gap-5">
        {categories.map((cat, i) => (
          <Link
            key={cat.id}
            href={{ pathname: "/catalog", query: { category: cat.slug } }}
            className="flex flex-col items-center gap-3.5 rounded-lg bg-white px-3 py-[26px] text-ink shadow-md transition-transform duration-300 ease-[cubic-bezier(.34,1.56,.64,1)] hover:-translate-y-2 hover:shadow-hover"
          >
            <div
              className="flex h-[74px] w-[74px] items-center justify-center rounded-full font-heading text-3xl font-bold"
              style={{
                background: TINTS[i % TINTS.length].tint,
                color: TINTS[i % TINTS.length].ink,
              }}
              aria-hidden
            >
              {cat.name[0]}
            </div>
            <span className="text-center text-[15px] font-bold text-ink">{cat.name}</span>
          </Link>
        ))}
      </div>
    </section>
  );
}
