"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import { Link, useRouter } from "@/i18n/navigation";
import { readRecent } from "@/lib/catalog";
import { Btn, Card, Field, useLoad } from "@/components/ui";

/** There is no product list API: open one by id, or from the products this browser opened before. */
export default function ProductsPage() {
  const t = useTranslations("products");
  const router = useRouter();
  const [id, setId] = useState("");
  const recent = useLoad(async () => readRecent(), "recent").data ?? [];

  return (
    <div>
      <h1>{t("title")}</h1>
      <p className="mb-3 max-w-prose text-sm text-muted">{t("noListHint")}</p>
      <Card>
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            if (id.trim()) router.push(`/products/${id.trim()}`);
          }}
        >
          <Field label={t("openById")}>
            <input value={id} onChange={(e) => setId(e.target.value)} className="w-96" />
          </Field>
          <Btn type="submit">{t("open")}</Btn>
          <Link href="/products/new" className="ml-auto">
            {t("new")}
          </Link>
        </form>
      </Card>
      <Card title={t("recent")}>
        {recent.length === 0 && <p className="text-sm text-muted">{t("noRecent")}</p>}
        <ul className="flex flex-col gap-1">
          {recent.map((r) => (
            <li key={r.id}>
              <Link href={`/products/${r.id}`}>{r.name}</Link>{" "}
              <span className="font-mono text-xs text-muted">{r.id}</span>
            </li>
          ))}
        </ul>
      </Card>
    </div>
  );
}
