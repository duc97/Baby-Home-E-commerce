import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { getLocaleAlternates } from "@/i18n/navigation";
import { Breadcrumb } from "@/components/ui/Breadcrumb";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";
import { AccountDashboard } from "./_components/AccountDashboard";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("AccountPage");
  return { title: t("pageTitle"), alternates: getLocaleAlternates("/account") };
}

export default async function AccountPage() {
  const t = await getTranslations("AccountPage");

  return (
    <>
      <section className="container-page pt-6.5">
        <Breadcrumb
          items={[{ label: t("breadcrumbHome"), href: "/" }, { label: t("breadcrumbCurrent") }]}
        />

        <div className="flex flex-wrap items-center gap-7 rounded-2xl bg-[linear-gradient(135deg,var(--color-cream)_0%,var(--color-pink)_100%)] p-[clamp(28px,4vw,56px)] shadow-lg">
          <div className="relative shrink-0">
            <PlaceholderImage label="Ảnh" shape="circle" className="h-[104px] w-[104px]" />
            <span className="absolute -right-0.5 -bottom-0.5 flex h-[34px] w-[34px] items-center justify-center rounded-full bg-white shadow-[0_6px_14px_rgba(196,150,120,.22)]">
              <svg
                width="16"
                height="16"
                viewBox="0 0 24 24"
                fill="none"
                stroke="#E8836F"
                strokeWidth="1.8"
                strokeLinecap="round"
                strokeLinejoin="round"
              >
                <path d="M4 8h3l1.5-2h7L17 8h3v11H4z" />
                <circle cx="12" cy="13" r="3.4" />
              </svg>
            </span>
          </div>
          <div className="min-w-[280px] flex-1">
            <p className="mb-1 font-script text-[26px] text-coral">{t("welcomeBack")}</p>
            <h1 className="mb-2.5 text-[clamp(26px,3vw,36px)] font-bold text-ink">
              Nguyễn Thị Ngọc Anh
            </h1>
            <div className="flex flex-wrap gap-2">
              <span className="rounded-pill bg-white px-3.5 py-[7px] text-[12.5px] font-bold text-coral-text">
                {t("tierGold")}
              </span>
              <span className="rounded-pill bg-white px-3.5 py-[7px] text-[12.5px] font-bold text-green-text">
                {t("memberSince")} 03/2024
              </span>
            </div>
          </div>
          <div className="flex flex-wrap gap-7">
            <div>
              <div className="font-heading text-[26px] font-bold text-ink">24</div>
              <div className="text-[13px] font-semibold text-muted-2">{t("statOrders")}</div>
            </div>
            <div>
              <div className="font-heading text-[26px] font-bold text-ink">1.240</div>
              <div className="text-[13px] font-semibold text-muted-2">{t("statPoints")}</div>
            </div>
            <div>
              <div className="font-heading text-[26px] font-bold text-ink">6</div>
              <div className="text-[13px] font-semibold text-muted-2">{t("statSaved")}</div>
            </div>
          </div>
        </div>
      </section>

      <section className="container-page pt-7 pb-16">
        <AccountDashboard />
      </section>
    </>
  );
}
