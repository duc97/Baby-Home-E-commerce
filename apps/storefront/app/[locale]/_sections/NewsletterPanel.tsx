import { getTranslations } from "next-intl/server";
import { NewsletterForm } from "@/components/ui/NewsletterForm";

export async function NewsletterPanel() {
  const t = await getTranslations("NewsletterPanel");

  return (
    <section className="container-page mt-20">
      <div className="grid grid-cols-[repeat(auto-fit,minmax(340px,1fr))] items-center gap-10 rounded-2xl bg-[linear-gradient(135deg,var(--color-pink)_0%,var(--color-cream-2)_100%)] p-[clamp(28px,4vw,56px)] shadow-lg">
        <div>
          <p className="mb-1.5 font-script text-[30px] text-coral-dark">{t("script")}</p>
          <h2 className="mb-3.5 font-heading text-4xl font-bold text-ink">{t("title")}</h2>
          <p className="max-w-[440px] text-pretty text-base leading-[1.7] text-label">
            {t("body")}
          </p>
        </div>
        <div>
          <NewsletterForm />
          <div className="mt-3 pl-[22px] text-[13px] font-semibold text-muted-2">
            {t("promoNote")}
          </div>
        </div>
      </div>
    </section>
  );
}
