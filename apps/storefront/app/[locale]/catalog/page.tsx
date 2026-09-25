import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { PRODUCTS } from "@/lib/mock/products";
import { Breadcrumb } from "@/components/ui/Breadcrumb";
import { getLocaleAlternates } from "@/i18n/navigation";
import { CatalogBrowser } from "./_components/CatalogBrowser";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("CatalogPage");
  return { title: t("pageTitle"), alternates: getLocaleAlternates("/catalog") };
}

export default async function CatalogPage() {
  const t = await getTranslations("CatalogPage");

  return (
    <>
      <section className="container-page pt-5.5">
        <Breadcrumb
          items={[{ label: t("breadcrumbHome"), href: "/" }, { label: t("breadcrumbCatalog") }]}
        />
        <div className="rounded-[28px] bg-[linear-gradient(135deg,var(--color-cream)_0%,var(--color-pink)_100%)] p-[clamp(26px,3.5vw,44px)] shadow-lg">
          <p className="mb-1 font-script text-2xl text-coral">{t("eyebrow")}</p>
          <h1 className="mb-3 text-[clamp(28px,3.4vw,42px)] font-bold text-ink">{t("title")}</h1>
          <p className="max-w-[560px] text-pretty text-base leading-[1.7] text-label">
            {t("subtitle")}
          </p>
        </div>
      </section>

      <CatalogBrowser products={PRODUCTS} />
    </>
  );
}
