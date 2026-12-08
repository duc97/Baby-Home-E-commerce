import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { connection } from "next/server";
import { NextIntlClientProvider, hasLocale } from "next-intl";
import { routing } from "@/i18n/routing";
import "../globals.css";

export const metadata: Metadata = {
  title: "Nhà Bé — Admin",
  robots: { index: false, follow: false },
};

// The root layout, under the locale segment as in apps/storefront (no app/layout.tsx).
export default async function RootLayout({ children, params }: LayoutProps<"/[locale]">) {
  await connection(); // rendered per request, so the CSP nonce reaches the scripts; never prerendered
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  return (
    <html lang={locale}>
      <body className="min-h-screen bg-bg font-body text-ink antialiased">
        <NextIntlClientProvider>{children}</NextIntlClientProvider>
      </body>
    </html>
  );
}
