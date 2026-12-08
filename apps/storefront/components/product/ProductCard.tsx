import { useTranslations } from "next-intl";
import { Link } from "@/i18n/navigation";
import type { Product } from "@/types/product";
import { Badge } from "@/components/ui/Badge";
import { Price } from "@/components/ui/Price";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";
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
    <div className="group relative has-[[data-pending]]:animate-pulse motion-reduce:animate-none flex flex-col overflow-hidden rounded-lg bg-white shadow-md transition-[transform,box-shadow] duration-300 ease-[cubic-bezier(.34,1.56,.64,1)] hover:-translate-y-2 hover:shadow-hover">
      <Link
        href={`/product/${product.slug}`}
        className="absolute inset-0 z-0"
        aria-label={product.name}
      >
        <PendingHint />
      </Link>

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
        </div>

        <div className="mt-auto flex items-center justify-between gap-2.5 pt-3">
          <Price amount={product.price} />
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
  );
}
