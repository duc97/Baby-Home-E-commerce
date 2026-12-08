import type { MetadataRoute } from "next";
import { routing } from "@/i18n/routing";
import { absoluteUrl } from "@/lib/site";

const PRIVATE = ["/cart", "/account", "/checkout", "/order", "/login"];

// Read per request so SITE_URL comes from the running container, not the build.
export const dynamic = "force-dynamic";

export default function robots(): MetadataRoute.Robots {
  return {
    rules: {
      userAgent: "*",
      allow: "/",
      disallow: [
        ...PRIVATE,
        ...routing.locales.flatMap((l) => PRIVATE.map((p) => `/${l}${p}`)),
        "/api/",
      ],
    },
    sitemap: absoluteUrl("/sitemap.xml"),
  };
}
