import createMiddleware from "next-intl/middleware";
import { routing } from "./i18n/routing";

/**
 * Next.js 16 renamed `middleware.ts` to `proxy.ts` (same behavior, new file
 * name — see `node_modules/next/dist/docs/.../proxy.md`). `next-intl`'s
 * `createMiddleware` itself is unaware of this naming; it just returns a
 * plain `(request) => NextResponse` handler, which is what `proxy.ts` needs
 * as its default export.
 */
export default createMiddleware(routing);

export const config = {
  // Skip API routes, Next internals, and any request for a file with an
  // extension (static assets) — matches next-intl's own recommended matcher.
  matcher: ["/((?!api|_next|_vercel|.*\\..*).*)"],
};
