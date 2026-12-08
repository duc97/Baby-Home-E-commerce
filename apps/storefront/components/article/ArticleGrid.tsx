import { getFormatter, getTranslations } from "next-intl/server";
import type { ArticleCardFragment } from "@nhabe/api-client";
import { BlogCard } from "@/components/ui/BlogCard";

/** Article cards (home, article list, related articles): tag, title, excerpt, reading time and date. */
export async function ArticleGrid({
  articles,
  excerpt = true,
}: {
  articles: ArticleCardFragment[];
  excerpt?: boolean;
}) {
  const [t, format] = await Promise.all([getTranslations("ArticlePage"), getFormatter()]);
  return (
    <div className="grid grid-cols-[repeat(auto-fit,minmax(285px,1fr))] gap-6">
      {articles.map((a) => (
        <BlogCard
          key={a.id}
          href={`/article/${a.slug}`}
          tag={a.tag?.name}
          title={a.title}
          excerpt={excerpt ? a.excerpt : undefined}
          meta={`${t("readMinutes", { minutes: a.readMinutes })} · ${format.dateTime(new Date(a.publishedAt), { dateStyle: "medium" })}`}
        />
      ))}
    </div>
  );
}
