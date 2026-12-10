import { getTranslations } from "next-intl/server";
import { Link } from "@/i18n/navigation";
import { Logo } from "./Logo";

const FOOTER_COLUMNS = [
  {
    titleKey: "supportColumnTitle",
    linkKeys: ["supportLink1", "supportLink2", "supportLink3", "supportLink4", "supportLink5"],
    pages: ["order-guide", "returns", "shipping-payment", "faq", "nurse-advice"],
  },
  {
    titleKey: "aboutColumnTitle",
    linkKeys: ["aboutLink1", "aboutLink2", "aboutLink3", "aboutLink4", "aboutLink5"],
    pages: ["our-story", "quality", "stores", "careers", "partnership"],
  },
] as const;

export async function Footer() {
  const t = await getTranslations("Footer");

  return (
    <footer className="mt-20 bg-cream pt-16 pb-8">
      <div className="container-page grid grid-cols-[repeat(auto-fit,minmax(215px,1fr))] gap-10">
        <div>
          <div className="mb-4">
            <Logo size="sm" />
          </div>
          <p className="mb-[18px] max-w-[320px] text-sm leading-[1.75] text-pretty text-muted">
            {t("tagline")}
          </p>
          <div className="text-sm leading-[1.9] font-semibold text-muted">
            {t("hotline")}
            <br />
            {t("supportHours")}
          </div>
        </div>

        {FOOTER_COLUMNS.map((col) => (
          <div key={col.titleKey}>
            <div className="mb-4 text-[15px] font-bold text-ink">{t(col.titleKey)}</div>
            <div className="flex flex-col gap-[11px]">
              {col.linkKeys.map((key, i) => (
                <Link
                  key={key}
                  href={`/info/${col.pages[i]}`}
                  className="text-sm font-semibold text-muted"
                >
                  {t(key)}
                </Link>
              ))}
            </div>
          </div>
        ))}
      </div>

      <div className="container-page mt-11 flex flex-wrap justify-between gap-5 border-t border-border-3 pt-[22px] text-[13px] font-semibold text-muted-3">
        <span>{t("copyright")}</span>
        <span>{t("legal")}</span>
      </div>
    </footer>
  );
}
