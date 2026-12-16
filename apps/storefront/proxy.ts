import { NextRequest } from "next/server";
import createMiddleware from "next-intl/middleware";
import { routing } from "./i18n/routing";

// Next.js 16 renamed middleware.ts to proxy.ts; next-intl's handler is a plain (request) => response function.
const intl = createMiddleware(routing);

// Report-Only first (docs/admin-security-plan.html P1): violations go to the gateway's /api/v1/csp-report; it is enforced after
// 7 days without a legitimate one. A fresh nonce per request, so every page is rendered dynamically. style-src-attr: React
// renders style="…" attributes on the server.
export default function proxy(request: NextRequest) {
  const nonce = btoa(crypto.randomUUID());
  const dev = process.env.NODE_ENV === "development"; // React needs eval for dev-only stack traces
  const csp = [
    "default-src 'self'",
    `script-src 'self' 'nonce-${nonce}' 'strict-dynamic'${dev ? " 'unsafe-eval'" : ""}`,
    `style-src 'self' 'nonce-${nonce}'`,
    "style-src-attr 'unsafe-inline'",
    "img-src 'self' data: blob:",
    "font-src 'self'",
    "connect-src 'self'",
    "object-src 'none'",
    "base-uri 'none'",
    "form-action 'self'",
    "frame-ancestors 'none'",
    "report-uri /api/v1/csp-report",
  ].join("; ");

  const headers = new Headers(request.headers);
  headers.set("x-nonce", nonce);
  headers.set("Content-Security-Policy-Report-Only", csp);
  const response = intl(new NextRequest(request, { headers }));
  response.headers.set("Content-Security-Policy-Report-Only", csp);
  return response;
}

export const config = {
  // Skip API routes, the /healthz probe, Next internals, and any request for a file with an
  // extension (static assets) — matches next-intl's own recommended matcher.
  matcher: ["/((?!api|healthz|_next|_vercel|.*\\..*).*)"],
};
