"use client";

import { useSearchParams } from "next/navigation";
import { useTranslations } from "next-intl";

/** "Password changed" banner of the login page; read on the client so the page itself stays static. */
export function ResetNotice() {
  const t = useTranslations("LoginPage");
  if (useSearchParams().get("reset") !== "1") return null;
  return (
    <p role="status" className="mb-4 rounded-lg bg-cream px-4 py-3 text-sm font-semibold text-ink">
      {t("resetNotice")}
    </p>
  );
}
