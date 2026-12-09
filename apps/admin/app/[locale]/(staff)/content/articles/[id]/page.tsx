"use client";

import { useParams } from "next/navigation";
import { useLocale, useTranslations } from "next-intl";
import { api } from "@/lib/api";
import { when } from "@/lib/format";
import type { Article } from "@/lib/content";
import { Btn, Card, ErrorText, useAction, useLoad } from "@/components/ui";
import { ArticleEditor } from "@/components/content/ArticleEditor";
import type { ArticleWrite } from "@/lib/wire";

const NEXT_STATUS: Record<string, string[]> = {
  DRAFT: ["PUBLISHED"],
  PUBLISHED: ["DRAFT", "ARCHIVED"],
  ARCHIVED: ["DRAFT"],
};

export default function ArticlePage() {
  const t = useTranslations("article");
  const ts = useTranslations("articles");
  const locale = useLocale();
  const { id } = useParams<{ id: string }>();
  const path = `content/articles/${encodeURIComponent(id)}`;
  const a = useLoad(() => api<{ article: Article }>("GET", path), id);
  const act = useAction();
  const article = a.data?.article;

  /** Every write names the version it read; a stale one is VERSION_CONFLICT (reload, redo). */
  const write = (method: "POST" | "PATCH", rest: string, body: ArticleWrite) =>
    act.run(async () => {
      if (!article) return;
      a.setData(
        await api<{ article: Article }>(method, path + rest, { ...body, version: article.version }),
      );
    });

  return (
    <div>
      <h1>{article?.translations.vi?.title ?? id}</h1>
      <ErrorText error={a.error || act.error} onReload={a.reload} />
      {article && (
        <>
          <Card>
            <div className="flex flex-wrap items-center gap-3 text-sm">
              <strong>{ts(`status_${article.status as "DRAFT"}`)}</strong>
              <span className="text-muted">
                v{article.version} · {t("published")}: {when(article.publishedAt, locale)}
              </span>
              {NEXT_STATUS[article.status]?.map((s) => (
                <Btn
                  key={s}
                  disabled={act.busy}
                  onClick={() => write("POST", "/status", { status: s })}
                >
                  {t("moveTo", { status: ts(`status_${s as "DRAFT"}`) })}
                </Btn>
              ))}
            </div>
            {article.oldSlugs.length > 0 && (
              <p className="mt-2 text-xs text-muted">
                {t("oldSlugs")}: {article.oldSlugs.map((s) => s.slug).join(", ")}
              </p>
            )}
          </Card>
          <ArticleEditor
            key={article.version}
            article={article}
            busy={act.busy}
            onSubmit={(b) => write("PATCH", "", { ...b, tagIds: { ids: b.tagIds } })}
          />
        </>
      )}
    </div>
  );
}
