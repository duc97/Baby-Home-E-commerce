import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { PRODUCTS } from "@/lib/mock/products";
import { SectionHeading } from "@/components/ui/SectionHeading";
import { getLocaleAlternates } from "@/i18n/navigation";
import { Hero } from "./_sections/Hero";
import { CategoryGrid } from "./_sections/CategoryGrid";
import { FeaturedProducts } from "./_sections/FeaturedProducts";
import { TrustGrid } from "./_sections/TrustGrid";
import { Testimonials } from "./_sections/Testimonials";
import { GuidesPreview } from "./_sections/GuidesPreview";
import { NewsletterPanel } from "./_sections/NewsletterPanel";

export async function generateMetadata(): Promise<Metadata> {
  return { alternates: getLocaleAlternates("/") };
}

export default async function Home() {
  const t = await getTranslations("WhyUs");

  return (
    <>
      <Hero />
      <CategoryGrid />
      <FeaturedProducts products={PRODUCTS} />

      <section id="why-us" className="mt-20 bg-cream py-[72px]">
        <div className="container-page">
          <SectionHeading eyebrow={t("eyebrow")} title={t("title")} />
          <TrustGrid />
          <Testimonials />
        </div>
      </section>

      <GuidesPreview />
      <NewsletterPanel />
    </>
  );
}
