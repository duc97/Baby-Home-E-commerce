"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import { api } from "@/lib/api";
import { filled, type Tag } from "@/lib/content";
import { Btn, Card, ErrorText, Field, useAction, useLoad } from "@/components/ui";
import type { CreateTagRequestJson } from "@/lib/gen/content/v1/admin_pb";

export default function TagsPage() {
  const t = useTranslations("tags");
  const list = useLoad(() => api<{ tags: Tag[] }>("GET", "content/tags"), "tags");
  const act = useAction();
  const [s, setS] = useState({ slug: "", vi: "", en: "" });

  return (
    <div>
      <h1>{t("title")}</h1>
      <ErrorText error={list.error || act.error} />
      <Card>
        <table>
          <thead>
            <tr>
              <th>{t("slug")}</th>
              <th>{t("nameVi")}</th>
              <th>{t("nameEn")}</th>
            </tr>
          </thead>
          <tbody>
            {list.data?.tags.map((g) => (
              <tr key={g.id}>
                <td className="font-mono">{g.slug}</td>
                <td>{g.names.vi}</td>
                <td>{g.names.en}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </Card>
      <Card title={t("newTitle")}>
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            act.run(async () => {
              await api("POST", "content/tags", {
                slug: s.slug.trim(),
                names: filled({ vi: s.vi, en: s.en }),
              } satisfies CreateTagRequestJson);
              setS({ slug: "", vi: "", en: "" });
              list.reload();
            });
          }}
        >
          <Field label={t("slug")}>
            <input
              value={s.slug}
              onChange={(e) => setS({ ...s, slug: e.target.value })}
              required
              pattern="[a-z0-9]+(-[a-z0-9]+)*"
            />
          </Field>
          <Field label={t("nameVi")}>
            <input
              value={s.vi}
              onChange={(e) => setS({ ...s, vi: e.target.value })}
              required
              maxLength={100}
            />
          </Field>
          <Field label={t("nameEn")}>
            <input
              value={s.en}
              onChange={(e) => setS({ ...s, en: e.target.value })}
              maxLength={100}
            />
          </Field>
          <Btn kind="primary" type="submit" disabled={act.busy}>
            {t("create")}
          </Btn>
        </form>
      </Card>
    </div>
  );
}
