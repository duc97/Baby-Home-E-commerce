import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { NextIntlClientProvider, hasLocale } from "next-intl";
import { setRequestLocale } from "next-intl/server";
import { Quicksand, Baloo_2, Dancing_Script } from "next/font/google";
import { routing } from "@/i18n/routing";
import { TopBar } from "@/components/layout/TopBar";
import { Header } from "@/components/layout/Header";
import { Footer } from "@/components/layout/Footer";
import "../globals.css";

const quicksand = Quicksand({
  variable: "--font-body",
  subsets: ["latin", "vietnamese"],
  weight: ["400", "500", "600", "700"],
});

const baloo2 = Baloo_2({
  variable: "--font-heading",
  subsets: ["latin", "vietnamese"],
  weight: ["500", "600", "700"],
});

const dancingScript = Dancing_Script({
  variable: "--font-script",
  subsets: ["latin"],
  weight: ["600", "700"],
});

export const metadata: Metadata = {
  title: "Nhà Bé — Mẹ & Bé",
  description: "Mọi thứ mẹ cần, cho những năm đầu đời của bé.",
};

/**
 * This is the app's root layout — Next.js allows the root layout to live
 * under a dynamic segment for i18n (`app/[locale]/layout.tsx`), so there is
 * deliberately no separate `app/layout.tsx` (confirmed in
 * `node_modules/next/dist/docs/.../layout.md`: "The root layout can be
 * under a dynamic segment"). `app/favicon.ico` stays where it is —
 * favicons can *only* be resolved from the true top-level `app/` segment.
 */
export function generateStaticParams() {
  return routing.locales.map((locale) => ({ locale }));
}

export default async function RootLayout({ children, params }: LayoutProps<"/[locale]">) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) {
    notFound();
  }

  // Enables static rendering for this locale (next-intl requirement) — see
  // https://next-intl.dev/docs/getting-started/app-router/with-i18n-routing.
  setRequestLocale(locale);

  return (
    <html
      lang={locale}
      className={`${quicksand.variable} ${baloo2.variable} ${dancingScript.variable}`}
    >
      <body className="flex min-h-screen flex-col overflow-x-hidden bg-bg font-body text-ink antialiased">
        <NextIntlClientProvider>
          <TopBar />
          <Header />
          <main className="flex-1">{children}</main>
          <Footer />
        </NextIntlClientProvider>
      </body>
    </html>
  );
}
