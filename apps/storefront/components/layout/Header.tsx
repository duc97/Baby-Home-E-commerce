import { getTranslations } from "next-intl/server";
import { Link } from "@/i18n/navigation";
import { Logo } from "./Logo";
import { CartBadge } from "./CartBadge";
import { LanguageSwitcher } from "./LanguageSwitcher";

const AGE_PILLS = [
  { labelKey: "age0to6", href: "/catalog" },
  { labelKey: "age6to12", href: "/catalog" },
  { labelKey: "age1to3", href: "/catalog" },
  { labelKey: "age3to6", href: "/catalog" },
] as const;

const NAV_LINKS = [
  { labelKey: "navCatalog", href: "/catalog" },
  { labelKey: "navArticles", href: "/article" },
  { labelKey: "navWhyUs", href: "#why-us" },
  { labelKey: "navAccount", href: "/account" },
] as const;

export async function Header() {
  const t = await getTranslations("Header");

  return (
    <header className="sticky top-0 z-40 border-b border-border-2 bg-header-bg/92 backdrop-blur-md">
      <div className="container-page flex flex-wrap items-center gap-6 py-4">
        <Logo />

        <div className="flex min-w-[220px] flex-1 items-center gap-2.5 rounded-pill border border-border bg-white px-[18px] py-[11px] shadow-sm">
          <svg
            width="18"
            height="18"
            viewBox="0 0 24 24"
            fill="none"
            stroke="var(--color-icon)"
            strokeWidth="1.8"
            strokeLinecap="round"
          >
            <circle cx="11" cy="11" r="7" />
            <path d="M20 20l-3.2-3.2" />
          </svg>
          <input
            placeholder={t("searchPlaceholder")}
            className="w-full border-none bg-transparent text-[15px] text-ink outline-none placeholder:text-muted-2"
          />
        </div>

        <div className="flex shrink-0 items-center gap-2">
          <LanguageSwitcher />
          <Link
            href="/account"
            aria-label={t("accountAria")}
            className="flex h-11 w-11 items-center justify-center rounded-full border border-border bg-white transition-transform duration-200 hover:-translate-y-0.5"
          >
            <svg
              width="20"
              height="20"
              viewBox="0 0 24 24"
              fill="none"
              stroke="var(--color-muted-2)"
              strokeWidth="1.6"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              <path d="M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8z" />
              <path d="M4.5 20a7.5 7.5 0 0 1 15 0" />
            </svg>
          </Link>
          <Link
            href="/cart"
            className="flex h-11 items-center gap-2.5 rounded-pill bg-coral px-[18px] text-sm font-bold text-white shadow-[0_6px_16px_rgba(232,131,111,.32)] transition-transform duration-200 hover:-translate-y-0.5"
          >
            <svg
              width="19"
              height="19"
              viewBox="0 0 24 24"
              fill="none"
              stroke="#fff"
              strokeWidth="1.7"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              <path d="M6 6h15l-1.6 8.5a2 2 0 0 1-2 1.6H9.2a2 2 0 0 1-2-1.6L5.4 4H3" />
              <circle cx="9.5" cy="20" r="1.3" />
              <circle cx="18" cy="20" r="1.3" />
            </svg>
            <CartBadge />
          </Link>
        </div>
      </div>

      <nav className="container-page flex flex-wrap items-center gap-2 pb-3.5">
        <span className="mr-1.5 text-[13px] font-bold text-muted-3">{t("byAge")}</span>
        {AGE_PILLS.map((pill) => (
          <Link
            key={pill.labelKey}
            href={pill.href}
            className="rounded-pill border border-border-2 bg-cream px-4 py-2 text-sm font-semibold text-label transition-all duration-200 hover:-translate-y-0.5 hover:bg-pink hover:text-ink"
          >
            {t(pill.labelKey)}
          </Link>
        ))}
        <span className="mx-2 h-5 w-px bg-border-3" />
        {NAV_LINKS.map((link) => (
          <Link
            key={link.labelKey}
            href={link.href}
            className="ml-1 text-sm font-semibold text-label"
          >
            {t(link.labelKey)}
          </Link>
        ))}
      </nav>
    </header>
  );
}
