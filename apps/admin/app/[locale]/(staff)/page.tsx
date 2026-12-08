"use client";

import { useTranslations } from "next-intl";

export default function HomePage() {
  const t = useTranslations("home");
  return (
    <div>
      <h1>{t("title")}</h1>
      <p className="max-w-prose text-sm text-muted">{t("body")}</p>
    </div>
  );
}
