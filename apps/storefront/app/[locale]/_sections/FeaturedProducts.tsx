import { getTranslations } from "next-intl/server";
import type { Product } from "@/types/product";
import { SectionHeading } from "@/components/ui/SectionHeading";
import { ProductGrid } from "@/components/product/ProductGrid";

export async function FeaturedProducts({ products }: { products: Product[] }) {
  const t = await getTranslations("FeaturedProducts");

  return (
    <section id="products" className="container-page section-pad">
      <SectionHeading eyebrow={t("eyebrow")} title={t("title")} align="left" />
      <ProductGrid products={products} />
    </section>
  );
}
