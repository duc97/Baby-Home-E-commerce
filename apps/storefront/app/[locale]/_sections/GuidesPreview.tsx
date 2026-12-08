import { getTranslations } from "next-intl/server";
import type { ArticleCardFragment } from "@nhabe/api-client";
import { Link } from "@/i18n/navigation";
import { SectionHeading } from "@/components/ui/SectionHeading";
import { ArticleGrid } from "@/components/article/ArticleGrid";

export async function GuidesPreview({ articles }: { articles: ArticleCardFragment[] }) {
  if (articles.length === 0) return null;
  const t = await getTranslations("GuidesPreview");

  return (
    <section id="guides" className="container-page section-pad">
      <div className="mb-8 flex flex-wrap items-end justify-between gap-6">
        <SectionHeading eyebrow={t("eyebrow")} title={t("title")} align="left" />
        <Link href="/article" className="text-[15px] font-bold">
          {t("viewAll")}
        </Link>
      </div>
      <ArticleGrid articles={articles} />
    </section>
  );
}
