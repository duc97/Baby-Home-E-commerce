import { useTranslations } from "next-intl";
import { Link } from "@/i18n/navigation";
import type { Product } from "@/types/product";
import { Badge } from "@/components/ui/Badge";
import { Price } from "@/components/ui/Price";
import { ProductImage } from "@/components/ui/ProductImage";
import { PendingHint } from "@/components/ui/PendingHint";
import { AddToCartButton } from "./AddToCartButton";

interface ProductCardProps {
  product: Product;
}

/**
 * Structural fix vs. the prototype: _prototype's card was one big `<a>`
 * with a clickable `<span>` "add to cart" nested inside it (not a real
 * `<button>`, and not keyboard-reachable). Here the whole-card link is a
 * separate absolutely-positioned element (the "stretched link" pattern) so
 * the add-to-cart button can be a real, keyboard-focusable `<button>`
 * without nesting one interactive element inside another.
 */
export function ProductCard({ product }: ProductCardProps) {
  const t = useTranslations("Badges");

  return (
    // The outer box stays put and takes the hover: the card inside lifts, so the pointer resting on
    // its bottom edge does not fall out of the hover area and make the card bounce.
    <div className="group h-full">
      <div
        data-fly-source
        className="relative has-[[data-pending]]:animate-pulse motion-reduce:animate-none flex h-full flex-col overflow-hidden rounded-lg border border-border bg-white shadow-lg transition-[transform,box-shadow,border-color] duration-300 ease-[cubic-bezier(.34,1.56,.64,1)] group-hover:-translate-y-2 group-hover:border-coral group-hover:shadow-hover"
      >
        <Link
          href={`/product/${product.slug}`}
          className="absolute inset-0 z-0"
          aria-label={product.name}
        >
          <PendingHint />
        </Link>

        <div className="pointer-events-none relative aspect-square border-b border-border-4 bg-cream">
          <ProductImage
            src={product.image}
            alt={product.name}
            sizes="(min-width: 1024px) 25vw, 50vw"
          />
          {/* Shown while the card is hovered or focused; a touch screen has no hover, so there they stay visible. */}
          <div className="pointer-events-none absolute inset-x-3 bottom-3 flex flex-wrap gap-1.5 opacity-0 transition-opacity duration-200 group-focus-within:opacity-90 group-hover:opacity-90 [@media(hover:none)]:opacity-90">
            <Badge variant="safe">{t("safeForBaby")}</Badge>
            {product.isVietnamese && <Badge variant="vn">{t("vietnamQuality")}</Badge>}
          </div>
        </div>

        <div className="flex flex-1 flex-col gap-1.5 p-4">
          <div>
            <Badge variant="age">{product.ageLabel}</Badge>
          </div>
          {/* two lines reserved, so names of one or two lines leave the prices of a row aligned */}
          <span className="line-clamp-2 min-h-[2.8em] text-[14px] leading-[1.4] font-bold text-ink group-hover:text-coral">
            {product.name}
          </span>
          <div className="text-[12px] font-semibold text-muted-2">{product.brand}</div>

          <div className="mt-auto flex flex-wrap items-center justify-between gap-2 pt-1">
            <Price amount={product.price} size="sm" />
            {product.sku && (
              <AddToCartButton
                item={{
                  id: product.sku.id,
                  slug: product.slug,
                  name: product.name,
                  brand: product.brand,
                  variant: "",
                  ageLabel: product.ageLabel,
                  unitPrice: product.sku.price, // this SKU's price: the server cart checks it against the real one
                }}
              />
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
