import path from "node:path";
import type { NextConfig } from "next";
import createNextIntlPlugin from "next-intl/plugin";

const withNextIntl = createNextIntlPlugin();

const nextConfig: NextConfig = {
  // @nhabe/api-client is TypeScript source linked from outside this app (packages/api-client).
  transpilePackages: ["@nhabe/api-client"],
  turbopack: { root: path.join(import.meta.dirname, "../..") },
  // A self-contained server for the Docker image. Traced from the repo root (it must match
  // turbopack.root), so the server lands at .next/standalone/apps/storefront/server.js.
  output: "standalone",
  outputFileTracingRoot: path.join(import.meta.dirname, "../.."),
  // Shared HTML caching at the CDN (docs/frontend-plan.html §2): public pages for 60 s, served stale
  // up to 10 min while one request refreshes them. The shopper's own pages are never stored. The
  // later rule wins for the same header, so the private one comes last.
  async headers() {
    return [
      {
        source: "/:locale(vi|en)/:path*",
        headers: [
          { key: "Cache-Control", value: "public, s-maxage=60, stale-while-revalidate=600" },
        ],
      },
      {
        source: "/:locale(vi|en)/:area(cart|account|checkout|order|login|signup|forgot-password)/:rest*",
        headers: [{ key: "Cache-Control", value: "private, no-store" }],
      },
    ];
  },
  // The browser calls /api/* on its own origin, so the session cookies and Sec-Fetch-Site:
  // same-origin reach the gateway. In production Envoy routes /api before the storefront sees it;
  // this rewrite is for `next dev`, where nothing sits in front.
  async rewrites() {
    const gateway = new URL(process.env.GATEWAY_URL ?? "http://127.0.0.1:8081/api/graphql").origin;
    return [{ source: "/api/:path*", destination: `${gateway}/api/:path*` }];
  },
};

export default withNextIntl(nextConfig);
