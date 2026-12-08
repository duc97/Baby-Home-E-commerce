"use client";

import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { Link } from "@/i18n/navigation";
import { api } from "@/lib/api";
import { when } from "@/lib/format";
import type { Article } from "@/lib/content";
import { Btn, Card, ErrorText, Field, useLoad } from "@/components/ui";

const STATUSES = ["", "DRAFT", "PUBLISHED", "ARCHIVED"] as const;

export default function ArticlesPage() {
  const t = useTranslations("articles");
  const locale = useLocale();
  const [status, setStatus] = useState<(typeof STATUSES)[number]>("");
  const [pages, setPages] = useState([""]);
  const token = pages[pages.length - 1];
  const list = useLoad(
    () =>
      api<{ articles: Article[]; nextPageToken: string }>(
        "GET",
        `content/articles?status=${status}&pageToken=${encodeURIComponent(token)}`,
      ),
    `${status}/${token}`,
  );

  return (
    <div>
      <h1>{t("title")}</h1>
      <ErrorText error={list.error} />
      <Card>
        <div className="flex items-end gap-3">
          <Field label={t("status")}>
            <select
              value={status}
              onChange={(e) => {
                setStatus(e.target.value as typeof status);
                setPages([""]);
              }}
            >
              {STATUSES.map((s) => (
                <option key={s} value={s}>
                  {t(`status_${s || "ALL"}`)}
                </option>
              ))}
            </select>
          </Field>
          <Link href="/content/articles/new" className="ml-auto">
            {t("new")}
          </Link>
        </div>
        <table className="mt-3">
          <thead>
            <tr>
              <th>{t("titleCol")}</th>
              <th>{t("status")}</th>
              <th>{t("updated")}</th>
            </tr>
          </thead>
          <tbody>
            {list.data?.articles.map((a) => (
              <tr key={a.id}>
                <td>
                  <Link href={`/content/articles/${a.id}`}>{a.translations.vi?.title || a.id}</Link>
                  <div className="font-mono text-xs text-muted">{a.translations.vi?.slug}</div>
                </td>
                <td>{t(`status_${a.status as "DRAFT"}`)}</td>
                <td className="text-sm">{when(a.updatedAt, locale)}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <div className="mt-3 flex gap-2">
          {pages.length > 1 && <Btn onClick={() => setPages(pages.slice(0, -1))}>{t("prev")}</Btn>}
          {list.data?.nextPageToken && (
            <Btn onClick={() => setPages([...pages, list.data!.nextPageToken])}>{t("next")}</Btn>
          )}
        </div>
      </Card>
    </div>
  );
}
