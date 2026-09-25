"use client";

import { useLocale } from "next-intl";
import { Link, usePathname } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";

const LOCALE_LABELS: Record<string, string> = {
  vi: "VI",
  en: "EN",
};

/**
 * Switches locale while staying on the exact same page (bước 2.4's whole
 * point — the classic i18n-site bug is landing back on the homepage).
 * Works here because routing has no `pathnames` map: every route uses the
 * same path segments in both locales, so `usePathname()` (locale-stripped)
 * is already the right href for every locale — passing `locale` on `Link`
 * does the rest. If localized per-product slugs are ever introduced, this
 * needs the other locale's real slug instead of reusing `pathname` as-is.
 */
export function LanguageSwitcher() {
  const pathname = usePathname();
  const currentLocale = useLocale();

  return (
    <div className="flex items-center gap-0.5 rounded-pill border border-border bg-white p-1">
      {routing.locales.map((locale) => {
        const active = locale === currentLocale;
        return (
          <Link
            key={locale}
            href={pathname}
            locale={locale}
            aria-current={active ? "true" : undefined}
            className={`rounded-pill px-2.5 py-1 text-xs font-bold transition-colors ${
              active ? "bg-coral text-white" : "text-label hover:bg-cream"
            }`}
          >
            {LOCALE_LABELS[locale]}
          </Link>
        );
      })}
    </div>
  );
}
