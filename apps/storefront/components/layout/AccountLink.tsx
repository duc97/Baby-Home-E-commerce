"use client";

import { useEffect } from "react";
import { useTranslations } from "next-intl";
import { Link } from "@/i18n/navigation";
import { useSession } from "@/lib/session-store";

/**
 * The header's account icon: the account page when signed in, the sign-in page otherwise. Checks
 * the session once per tab (the header is in the root layout and stays mounted), which is also
 * what refreshes an expired access token on the first page a returning shopper opens.
 */
export function AccountLink() {
  const t = useTranslations("Header");
  const status = useSession((s) => s.status);

  useEffect(() => {
    void useSession.getState().check();
  }, []);

  const signedIn = status === "signed-in";
  return (
    <Link
      href={signedIn ? "/account" : "/login"}
      aria-label={signedIn ? t("accountAria") : t("signInAria")}
      className={`flex h-11 w-11 items-center justify-center rounded-full border bg-white transition-transform duration-200 hover:-translate-y-0.5 ${
        signedIn ? "border-coral" : "border-border"
      }`}
    >
      <svg
        width="20"
        height="20"
        viewBox="0 0 24 24"
        fill="none"
        stroke={signedIn ? "var(--color-coral)" : "var(--color-muted-2)"}
        strokeWidth="1.6"
        strokeLinecap="round"
        strokeLinejoin="round"
        aria-hidden="true"
      >
        <path d="M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8z" />
        <path d="M4.5 20a7.5 7.5 0 0 1 15 0" />
      </svg>
    </Link>
  );
}
