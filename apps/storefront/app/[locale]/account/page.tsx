import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { getLocaleAlternates } from "@/i18n/navigation";
import { Breadcrumb } from "@/components/ui/Breadcrumb";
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
      </section>

      <AccountDashboard />
    </>
  );
}
