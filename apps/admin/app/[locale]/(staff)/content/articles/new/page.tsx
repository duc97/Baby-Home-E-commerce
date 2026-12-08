"use client";

import { useTranslations } from "next-intl";
import { useRouter } from "@/i18n/navigation";
import { api } from "@/lib/api";
import type { Article } from "@/lib/content";
import { ErrorText, useAction } from "@/components/ui";
import { ArticleEditor } from "@/components/content/ArticleEditor";

export default function NewArticlePage() {
  const t = useTranslations("article");
  const router = useRouter();
  const act = useAction();
  return (
    <div>
      <h1>{t("newTitle")}</h1>
      <ErrorText error={act.error} />
      <ArticleEditor
        busy={act.busy}
        onSubmit={(b) =>
          act.run(async () => {
            const r = await api<{ article: Article }>("POST", "content/articles", b);
            router.replace(`/content/articles/${r.article.id}`);
          })
        }
      />
    </div>
  );
}
