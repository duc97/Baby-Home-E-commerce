import { NextRequest } from "next/server";
import createMiddleware from "next-intl/middleware";
import { routing } from "./i18n/routing";

// Next.js 16's name for middleware.ts. Runs under basePath /admin: Envoy never sends /admin/api/* here, it is the gateway's staff API.
const intl = createMiddleware(routing);

// A fresh nonce per request (docs/admin-security-plan.html P1): every page is rendered dynamically, so Next puts it on its scripts.
// style-src-attr: React renders style="…" attributes on the server. Trusted Types is report-only: nothing here renders raw HTML.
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
    "upgrade-insecure-requests",
  ].join("; ");

  const headers = new Headers(request.headers);
  headers.set("x-nonce", nonce);
  headers.set("Content-Security-Policy", csp);
  // The copy must keep the basePath, or next-intl sees "/admin/vi/…" as a path with no locale.
  const response = intl(new NextRequest(request, { headers, nextConfig: { basePath: "/admin" } }));
  response.headers.set("Content-Security-Policy", csp);
  response.headers.set("Content-Security-Policy-Report-Only", "require-trusted-types-for 'script'");
  // A page of the storefront that opens /admin gets no handle to this tab, though both share an origin.
  response.headers.set("Cross-Origin-Opener-Policy", "noopener-allow-popups");
  return response;
}

export const config = {
  matcher: ["/((?!healthz|_next|_vercel|.*\\..*).*)"],
};
