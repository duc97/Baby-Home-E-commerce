import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { getHome, getRatingSummary } from "@/lib/api/catalog";
import { getLatestArticles } from "@/lib/api/content";
import { SectionHeading } from "@/components/ui/SectionHeading";
import { getLocaleAlternates } from "@/i18n/navigation";
import { Hero } from "./_sections/Hero";
import { AgeShortcuts } from "./_sections/AgeShortcuts";
import { CategoryGrid } from "./_sections/CategoryGrid";
import { FeaturedProducts } from "./_sections/FeaturedProducts";
import { TrustGrid } from "./_sections/TrustGrid";
import { Testimonials } from "./_sections/Testimonials";
import { GuidesPreview } from "./_sections/GuidesPreview";
import { NewsletterPanel } from "./_sections/NewsletterPanel";

export async function generateMetadata({ params }: PageProps<"/[locale]">): Promise<Metadata> {
  const { locale } = await params;
  return { alternates: getLocaleAlternates("/", locale) };
}

export default async function Home({ params }: PageProps<"/[locale]">) {
  const { locale } = await params;
  const [t, { products, categories }, rating, articles] = await Promise.all([
    getTranslations("WhyUs"),
    getHome(locale),
    getRatingSummary(),
    getLatestArticles(locale, 3),
  ]);

  return (
    <>
      <Hero rating={rating} />
      <AgeShortcuts />
      <CategoryGrid categories={categories} />
      <FeaturedProducts products={products} />

      <section id="why-us" className="mt-20 bg-cream py-[72px]">
        <div className="container-page">
          <SectionHeading eyebrow={t("eyebrow")} title={t("title")} />
          <TrustGrid />
          <Testimonials />
        </div>
      </section>

      <GuidesPreview articles={articles} />
      <NewsletterPanel />
    </>
  );
}
