"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import type { AgeRange, Product } from "@/types/product";
import { SectionHeading } from "@/components/ui/SectionHeading";
import { PillButton } from "@/components/ui/PillButton";
import { ProductGrid } from "@/components/product/ProductGrid";

const AGE_FILTERS: { key: AgeRange | "all"; labelKey: string }[] = [
  { key: "all", labelKey: "ageAll" },
  { key: "0-6", labelKey: "age0to6" },
  { key: "6-12", labelKey: "age6to12" },
  { key: "1-3", labelKey: "age1to3" },
  { key: "3-6", labelKey: "age3to6" },
];

/**
 * The one interactive piece of the home page — needs 'use client' for the
 * filter state (frontend-steps.md bước 1.7: only the leaf that needs it,
 * not the whole page). Shows all 12 mock products, not just the 8
 * _prototype/assets/js/home.js curated — that list was a second, slightly
 * inconsistent copy of the same catalog data (see bước 1.2), and now that
 * there's one canonical `PRODUCTS` mock, reusing it here instead of
 * maintaining a second curated list is the point of bước 1.1's type work.
 */
export function FeaturedProducts({ products }: { products: Product[] }) {
  const [age, setAge] = useState<AgeRange | "all">("all");
  const filtered = age === "all" ? products : products.filter((p) => p.ageRanges.includes(age));
  const t = useTranslations("FeaturedProducts");

  return (
    <section id="products" className="container-page section-pad">
      <div className="mb-7 flex flex-wrap items-end justify-between gap-6">
        <SectionHeading eyebrow={t("eyebrow")} title={t("title")} align="left" />
        <div className="flex flex-wrap gap-2">
          {AGE_FILTERS.map((f) => (
            <PillButton key={f.key} active={age === f.key} onClick={() => setAge(f.key)}>
              {t(f.labelKey)}
            </PillButton>
          ))}
        </div>
      </div>

      <ProductGrid products={filtered} />
    </section>
  );
}
