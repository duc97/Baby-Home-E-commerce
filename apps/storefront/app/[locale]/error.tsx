"use client";

import { useTranslations } from "next-intl";
import { Button } from "@/components/ui/Button";

// Never shows error.message: for a server error Next replaces it with a digest, which is the
// reference to quote (it matches the line logged by onRequestError in instrumentation.ts).
export default function ErrorPage({
  error,
  retry,
}: {
  error: Error & { digest?: string };
  retry: () => void;
}) {
  const t = useTranslations("Errors");

  return (
    <section
      role="alert"
      className="container-page flex flex-col items-center gap-4 py-24 text-center"
    >
      <h1 className="text-[clamp(28px,3.4vw,42px)] font-bold text-ink">{t("errorTitle")}</h1>
      <p className="max-w-[480px] text-base leading-[1.7] text-label">{t("errorText")}</p>
      <Button onClick={() => retry()}>{t("retry")}</Button>
      {error.digest && (
        <p className="text-xs font-semibold text-muted-3">
          {t("reference", { digest: error.digest })}
        </p>
      )}
    </section>
  );
}
