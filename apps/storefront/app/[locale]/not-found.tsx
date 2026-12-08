import { getTranslations } from "next-intl/server";
import { LinkButton } from "@/components/ui/Button";

export default async function NotFound() {
  const t = await getTranslations("Errors");

  return (
    <section className="container-page flex flex-col items-center gap-4 py-24 text-center">
      <h1 className="text-[clamp(28px,3.4vw,42px)] font-bold text-ink">{t("notFoundTitle")}</h1>
      <p className="max-w-[480px] text-base leading-[1.7] text-label">{t("notFoundText")}</p>
      <div className="flex flex-wrap justify-center gap-3">
        <LinkButton href="/">{t("home")}</LinkButton>
        <LinkButton href="/catalog" variant="outline">
          {t("catalog")}
        </LinkButton>
      </div>
    </section>
  );
}
