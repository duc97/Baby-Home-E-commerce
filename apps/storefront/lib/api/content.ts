import "server-only";
import { cache } from "react";
import { unstable_rethrow } from "next/navigation";
import { ArticleQuery, ArticlesQuery } from "./queries";
import { gqlLocale, run } from "./catalog";

export const ARTICLES_PAGE_SIZE = 12;

/** Published articles, newest first, without their body. */
export const getArticles = cache(
  async (locale: string, after: string | null, first = ARTICLES_PAGE_SIZE) => {
    const { articles } = await run(ArticlesQuery, { locale: gqlLocale(locale), first, after });
    return {
      articles: articles.nodes,
      endCursor: articles.pageInfo.hasNextPage ? articles.pageInfo.endCursor : null,
    };
  },
);

/** The article behind a storefront slug, or null. Its `slug` differs from the one asked for on an old or other-language link. */
export const getArticle = cache(async (locale: string, slug: string) => {
  const { article } = await run(ArticleQuery, { locale: gqlLocale(locale), slug });
  return article;
});

/** The newest articles for a side section: none, rather than a failed page, when content is down. */
export async function getLatestArticles(locale: string, first: number) {
  try {
    return (await getArticles(locale, null, first)).articles;
  } catch (e) {
    unstable_rethrow(e); // Next's own control-flow errors (dynamic rendering) are not failures
    console.error(JSON.stringify({ msg: "latest articles failed", error: (e as Error).name }));
    return [];
  }
}
