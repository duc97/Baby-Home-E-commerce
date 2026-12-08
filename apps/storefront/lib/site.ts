/** The public origin pages are served at, for canonical URLs, the sitemap and JSON-LD. Read at runtime. */
export const SITE_URL = (process.env.SITE_URL ?? "http://localhost:3000").replace(/\/+$/, "");

/** An absolute URL for a path on this site. */
export const absoluteUrl = (path: string) => `${SITE_URL}${path}`;
