import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { getLocaleAlternates } from "@/i18n/navigation";
import { CartView } from "./_components/CartView";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("CartPage");
  return { title: t("pageTitle"), alternates: getLocaleAlternates("/cart") };
}

export default async function CartPage() {
  const t = await getTranslations("CartPage");

  const STEPS = [
    { num: 1, label: t("step1"), active: true },
    { num: 2, label: t("step2"), active: true },
    { num: 3, label: t("step3"), active: false },
  ];

  return (
    <section className="container-page pt-8">
      <div className="mb-7 flex flex-wrap gap-3.5">
        {STEPS.map((step, i) => (
          <div key={step.num} className="flex items-center gap-2.5">
            <span
              className={`flex h-[34px] w-[34px] items-center justify-center rounded-full text-[15px] font-bold ${
                step.active ? "bg-coral text-white" : "bg-cream text-muted-3"
              }`}
            >
              {step.num}
            </span>
            <span className={`text-[15px] font-bold ${step.active ? "text-ink" : "text-muted-3"}`}>
              {step.label}
            </span>
            {i < STEPS.length - 1 && <span className="h-0.5 w-9 rounded-full bg-border-3" />}
          </div>
        ))}
      </div>

      <CartView />
    </section>
  );
}
