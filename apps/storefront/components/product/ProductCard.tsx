"use client";

import { useTranslations } from "next-intl";
import { Link } from "@/i18n/navigation";
import type { Product } from "@/types/product";
import { Badge } from "@/components/ui/Badge";
import { Price } from "@/components/ui/Price";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";
import { AddToCartButton } from "./AddToCartButton";

interface ProductCardProps {
  product: Product;
}

/**
 * `/product` is a single static detail page for now (see
 * CLAUDE.md "Architecture — _prototype") — every card links there until
 * per-product routing exists.
 *
 * Structural fix vs. the prototype: _prototype's card was one big `<a>`
 * with a clickable `<span>` "add to cart" nested inside it (not a real
 * `<button>`, and not keyboard-reachable). Here the whole-card link is a
 * separate absolutely-positioned element (the "stretched link" pattern) so
 * the add-to-cart button can be a real, keyboard-focusable `<button>`
 * without nesting one interactive element inside another.
 *
 * Marked `"use client"` even though nothing here is interactive on its own:
 * its only two call sites (`FeaturedProducts`, `CatalogBrowser`, via
 * `ProductGrid`) are both Client Components, so this already executed in
 * the browser bundle before i18n touched it — `getTranslations` (server-
 * only, async) would have broken silently there. `useTranslations` (the
 * hook) works the same regardless of which side of the boundary a
 * component is nominally on, as long as it's actually rendered client-side.
 */
export function ProductCard({ product }: ProductCardProps) {
  const t = useTranslations("Badges");

  return (
    <div className="group relative flex flex-col overflow-hidden rounded-lg bg-white shadow-md transition-[transform,box-shadow] duration-300 ease-[cubic-bezier(.34,1.56,.64,1)] hover:-translate-y-2 hover:shadow-hover">
      <Link href="/product" className="absolute inset-0 z-0" aria-label={product.name} />

      <div className="relative h-[220px]">
        <PlaceholderImage label="Ảnh sản phẩm nền kem" className="absolute inset-0 rounded-none" />
        <div className="pointer-events-none absolute top-3.5 left-3.5 flex flex-col gap-1.5">
          <Badge variant="safe">{t("safeForBaby")}</Badge>
          {product.isVietnamese && <Badge variant="vn">{t("vietnamQuality")}</Badge>}
        </div>
      </div>

      <div className="flex flex-1 flex-col gap-2.5 p-5">
        <Badge variant="age">{product.ageLabel}</Badge>
        <span className="line-clamp-2 text-[16px] leading-[1.4] font-bold text-ink group-hover:text-coral">
          {product.name}
        </span>
        <div className="flex items-center gap-1.5 text-[13px] font-semibold text-muted-2">
          <span>{product.brand}</span>
          <span>·</span>
          <svg width="15" height="15" viewBox="0 0 24 24" fill="var(--color-gold-star)">
            <path d="M12 3.5l2.6 5.3 5.9.9-4.3 4.1 1 5.8-5.2-2.7-5.2 2.7 1-5.8L3.5 9.7l5.9-.9z" />
          </svg>
          <span>{product.rating}</span>
        </div>

        <div className="mt-auto flex items-center justify-between gap-2.5 pt-3">
          <Price amount={product.price} oldAmount={product.oldPrice} />
          <AddToCartButton
            item={{
              id: product.id,
              name: product.name,
              brand: product.brand,
              variant: "",
              ageLabel: product.ageLabel,
              unitPrice: product.price,
            }}
          />
        </div>
      </div>
    </div>
  );
}
