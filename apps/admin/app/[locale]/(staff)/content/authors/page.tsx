"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import { api } from "@/lib/api";
import { filled, type Author } from "@/lib/content";
import { Btn, Card, ErrorText, Field, useAction, useLoad } from "@/components/ui";
import type { CreateAuthorRequestJson } from "@/lib/gen/content/v1/admin_pb";

export default function AuthorsPage() {
  const t = useTranslations("authors");
  const list = useLoad(() => api<{ authors: Author[] }>("GET", "content/authors"), "authors");
  const act = useAction();
  const [s, setS] = useState({ name: "", vi: "", en: "" });

  return (
    <div>
      <h1>{t("title")}</h1>
      <ErrorText error={list.error || act.error} />
      <Card>
        <table>
          <thead>
            <tr>
              <th>{t("name")}</th>
              <th>{t("roleVi")}</th>
              <th>{t("roleEn")}</th>
            </tr>
          </thead>
          <tbody>
            {list.data?.authors.map((a) => (
              <tr key={a.id}>
                <td>{a.name}</td>
                <td>{a.role.vi}</td>
                <td>{a.role.en}</td>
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
              await api("POST", "content/authors", {
                name: s.name.trim(),
                role: filled({ vi: s.vi, en: s.en }),
              } satisfies CreateAuthorRequestJson);
              setS({ name: "", vi: "", en: "" });
              list.reload();
            });
          }}
        >
          <Field label={t("name")}>
            <input
              value={s.name}
              onChange={(e) => setS({ ...s, name: e.target.value })}
              required
              maxLength={100}
            />
          </Field>
          <Field label={t("roleVi")}>
            <input
              value={s.vi}
              onChange={(e) => setS({ ...s, vi: e.target.value })}
              maxLength={100}
            />
          </Field>
          <Field label={t("roleEn")}>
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
