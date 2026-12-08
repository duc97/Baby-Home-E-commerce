import { getFormatter, getTranslations } from "next-intl/server";
import { LinkButton } from "@/components/ui/Button";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";

/** `rating` is null until someone has rated a product: then the figure is replaced by a pledge, never by an invented number. */
export async function Hero({ rating }: { rating: { average: number; count: number } | null }) {
  const [t, format] = await Promise.all([getTranslations("Hero"), getFormatter()]);

  return (
    <section className="container-page pt-10 pb-2">
      <div className="grid grid-cols-[repeat(auto-fit,minmax(340px,1fr))] items-center gap-10 rounded-2xl bg-[linear-gradient(135deg,var(--color-cream)_0%,var(--color-pink)_100%)] p-[clamp(28px,4vw,56px)] shadow-lg">
        <div>
          <span className="mb-[22px] inline-block rounded-pill bg-white px-4 py-[7px] text-[13px] font-bold text-muted-2">
            {t("eyebrow")}
          </span>
          <p className="mb-1.5 font-script text-[38px] text-coral">{t("script")}</p>
          <h1 className="mb-5 text-pretty text-[clamp(32px,4vw,54px)] leading-[1.14] font-bold text-ink">
            {t("titleLine1")}
            <br />
            {t("titleLine2")}
          </h1>
          <p className="mb-8 max-w-[460px] text-pretty text-[17px] leading-[1.7] text-muted">
            {t("subtitle")}
          </p>
          <div className="flex flex-wrap gap-3.5">
            <LinkButton href="/catalog" variant="primary">
              {t("ctaShop")}
            </LinkButton>
            <LinkButton href="#categories" variant="soft">
              {t("ctaByAge")}
            </LinkButton>
          </div>
          <div className="mt-10 flex flex-wrap gap-8">
            <div>
              <div className="font-heading text-2xl font-bold text-ink">{t("stat1Num")}</div>
              <div className="text-[13px] font-semibold text-muted-2">{t("stat1Label")}</div>
            </div>
            <div>
              <div className="font-heading text-2xl font-bold text-ink">
                {rating
                  ? t("ratingNum", {
                      average: format.number(rating.average, { minimumFractionDigits: 1 }),
                    })
                  : t("stat2Num")}
              </div>
              <div className="text-[13px] font-semibold text-muted-2">
                {rating ? t("ratingLabel", { count: rating.count }) : t("stat2Label")}
              </div>
            </div>
            <div>
              <div className="font-heading text-2xl font-bold text-ink">{t("stat3Num")}</div>
              <div className="text-[13px] font-semibold text-muted-2">{t("stat3Label")}</div>
            </div>
          </div>
        </div>

        <div className="relative h-[clamp(320px,40vw,480px)]">
          <PlaceholderImage
            label="Ảnh mẹ và bé, ánh sáng tự nhiên ấm"
            className="absolute inset-0 shadow-[0_20px_44px_rgba(196,150,120,.22)]"
          />
          <div className="absolute bottom-[38px] left-[-26px] flex items-center gap-3 rounded-2xl bg-white px-[18px] py-3.5 shadow-[0_12px_28px_rgba(196,150,120,.2)]">
            <div className="flex h-10 w-10 items-center justify-center rounded-full bg-green-bg">
              <svg
                width="21"
                height="21"
                viewBox="0 0 24 24"
                fill="none"
                stroke="var(--color-green)"
                strokeWidth="1.7"
                strokeLinecap="round"
                strokeLinejoin="round"
              >
                <path d="M12 3l7 3v5.5c0 4.3-3 8.1-7 9.5-4-1.4-7-5.2-7-9.5V6z" />
                <path d="M9 12l2 2 4-4" />
              </svg>
            </div>
            <div>
              <div className="text-sm font-bold">{t("badgeTitle")}</div>
              <div className="text-xs font-semibold text-muted-2">{t("badgeDesc")}</div>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
