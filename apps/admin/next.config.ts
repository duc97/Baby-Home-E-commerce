import type { NextConfig } from "next";
import createNextIntlPlugin from "next-intl/plugin";

const withNextIntl = createNextIntlPlugin();

// The app lives under /admin of the same origin as the storefront (Envoy routes /admin/api/* to the gateway's
// staff-api and every other /admin/* path here), so the host-only __Host- cookies and Sec-Fetch-Site: same-origin
// that the staff API insists on need no second origin.
const nextConfig: NextConfig = {
  basePath: "/admin",
  // A self-contained server for the Docker image (.next/standalone/server.js).
  output: "standalone",
  // Staff pages are never stored by a browser, a proxy or the CDN.
  async headers() {
    return [
      {
        source: "/:locale(vi|en)/:path*",
        headers: [{ key: "Cache-Control", value: "private, no-store" }],
      },
    ];
  },
};

export default withNextIntl(nextConfig);
