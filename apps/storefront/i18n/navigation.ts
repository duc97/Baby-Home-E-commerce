import { createNavigation } from "next-intl/navigation";
import { routing } from "./routing";

/**
 * Locale-aware replacements for `next/link`'s `Link` and `next/navigation`'s
 * `useRouter`/`usePathname` — every internal link in the app must import
 * `Link` from here instead of `next/link`, or it'll navigate to an
 * unprefixed URL and get redirected back to the default locale, losing
 * whatever locale the user was actually on.
 */
export const { Link, redirect, permanentRedirect, usePathname, useRouter, getPathname } =
  createNavigation(routing);

/**
 * `alternates.languages` for `generateMetadata` (bước 2.4) — one entry per
 * locale pointing at the *same* page, since routing has no `pathnames` map
 * (every route uses the same path segments in `vi` and `en`). If localized
 * pathnames are ever introduced (e.g. per-locale product slugs from
 * `services/catalog`), this needs the real slug for each locale instead of
 * reusing `pathname` as-is — that's the "confirm with backend" flag
 * `frontend-steps.html`'s bước 2.4 calls out.
 */
export function getLocaleAlternates(pathname: string, locale?: string) {
  return {
    // The page's own URL in the locale it is read in; absolute via the layout's `metadataBase`.
    canonical: locale ? getPathname({ href: pathname, locale }) : undefined,
    languages: Object.fromEntries(
      routing.locales.map((locale) => [locale, getPathname({ href: pathname, locale })]),
    ),
  };
}
