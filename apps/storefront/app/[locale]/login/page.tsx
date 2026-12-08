import { Suspense } from "react";
import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { getLocaleAlternates } from "@/i18n/navigation";
import { Link } from "@/i18n/navigation";
import { AuthForm } from "@/components/auth/AuthForm";
import { ResetNotice } from "@/components/auth/ResetNotice";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("LoginPage");
  return {
    title: t("pageTitle"),
    alternates: getLocaleAlternates("/login"),
    robots: { index: false },
  };
}

export default async function LoginPage() {
  const t = await getTranslations("LoginPage");

  return (
    <section className="container-page flex justify-center pt-10 pb-20">
      <div className="w-full max-w-[440px] rounded-2xl bg-white p-[clamp(24px,4vw,40px)] shadow-lg">
        <h1 className="mb-2 text-[clamp(24px,3vw,30px)] font-bold text-ink">{t("heading")}</h1>
        <p className="mb-6 text-[15px] text-muted-2">{t("intro")}</p>
        <Suspense>
          <ResetNotice />
        </Suspense>
        <AuthForm mode="login" />
        <p className="mt-4 text-center text-[14px]">
          <Link href="/forgot-password" className="font-bold text-coral-text underline">
            {t("forgotLink")}
          </Link>
        </p>
        <p className="mt-6 text-center text-[14px] text-muted-2">
          {t("noAccount")}{" "}
          <Link href="/signup" className="font-bold text-coral-text underline">
            {t("goSignup")}
          </Link>
        </p>
      </div>
    </section>
  );
}
