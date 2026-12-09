"use client";

import { createContext, useEffect, useState, type ReactNode } from "react";
import { useLocale, useTranslations } from "next-intl";
import { Link, usePathname } from "@/i18n/navigation";
import { call, goToSignIn, refreshSession } from "@/lib/api";
import { Btn, ErrorText } from "./ui";

/** The signed-in staff member's roles, for pages that show only what they may use. */
export const RolesContext = createContext<string[]>([]);

/**
 * The session guard of every staff page: there is no "who am I" route, so a refresh on mount both
 * proves the session and says the roles (it only renews the 5-minute access cookie). Signed out → sign-in.
 */
export function Shell({ children }: { children: ReactNode }) {
  const t = useTranslations("nav");
  const locale = useLocale();
  const pathname = usePathname();
  const [roles, setRoles] = useState<string[] | null>(null);
  const [error, setError] = useState<unknown>(null);

  useEffect(() => {
    refreshSession().then((r) => (r ? setRoles(r) : goToSignIn()), setError);
  }, []);

  async function signOut() {
    try {
      await call("POST", "auth/logout");
      goToSignIn();
    } catch (e) {
      setError(e);
    }
  }

  if (!roles) {
    return <main className="p-8">{error ? <ErrorText error={error} /> : t("loading")}</main>;
  }
  const admin = roles.includes("ADMIN");
  const editor = roles.includes("CONTENT_EDITOR");
  const links: [string, string, boolean][] = [
    ["/staff", t("staff"), admin],
    ["/products", t("products"), admin],
    ["/promotions/vouchers", t("vouchers"), admin],
    ["/promotions/flash-sales", t("flashSales"), admin],
    ["/content/articles", t("articles"), editor],
    ["/content/authors", t("authors"), editor],
    ["/content/tags", t("tags"), editor],
    ["/passkeys", t("passkeys"), true],
  ];
  return (
    <div className="flex min-h-screen">
      <nav className="flex w-52 shrink-0 flex-col gap-1 bg-header-bg p-4 text-sm">
        <Link href="/" className="mb-3 font-heading text-lg font-bold text-ink">
          Nhà Bé Admin
        </Link>
        {links
          .filter(([, , show]) => show)
          .map(([href, label]) => (
            <Link
              key={href}
              href={href}
              className={pathname.startsWith(href) ? "font-bold text-ink" : "text-label"}
            >
              {label}
            </Link>
          ))}
        <div className="mt-auto flex flex-col gap-2 pt-6">
          <span className="text-xs text-muted">{roles.join(", ")}</span>
          <Link href={pathname} locale={locale === "vi" ? "en" : "vi"}>
            {locale === "vi" ? "English" : "Tiếng Việt"}
          </Link>
          <Btn onClick={signOut}>{t("signOut")}</Btn>
        </div>
      </nav>
      <main className="min-w-0 flex-1 p-6">
        <RolesContext.Provider value={roles}>{children}</RolesContext.Provider>
      </main>
    </div>
  );
}
