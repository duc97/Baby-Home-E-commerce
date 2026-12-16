import { defineRouting } from "next-intl/routing";

/**
 * `localePrefix: 'always'` per docs/frontend-plan.html — every route is
 * prefixed (`/vi/...`, `/en/...`), including the default locale, so there's
 * no ambiguous unprefixed URL to reason about.
 */
export const routing = defineRouting({
  locales: ["vi", "en"],
  defaultLocale: "vi",
  localePrefix: "always",
});
