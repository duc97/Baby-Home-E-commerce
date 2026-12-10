"use client";

import { useTranslations } from "next-intl";
import type { CartItem } from "@/types/product";
import { useCart } from "@/lib/use-cart";
import { flyToCart } from "@/lib/fly-to-cart";

/**
 * The one client leaf inside the otherwise-server ProductCard (bước 1.7:
 * only the piece that needs interactivity, not the whole card). Takes the
 * cart-line shape directly rather than a `Product`, since that's what
 * `useCartStore.add()` needs and what the catalog/product-detail pages
 * already build when calling it.
 */
export function AddToCartButton({ item }: { item: Omit<CartItem, "qty"> }) {
  const { add } = useCart();
  const t = useTranslations("AddToCartButton");

  return (
    <button
      type="button"
      aria-label={t("aria")}
      onClick={async (e) => {
        const button = e.currentTarget;
        if (await add(item, 1)) flyToCart(button);
      }}
      className="group/btn relative z-10 flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-cream transition-transform duration-200 hover:-translate-y-1 hover:scale-105 hover:bg-coral"
    >
      <svg
        width="19"
        height="19"
        viewBox="0 0 24 24"
        fill="none"
        strokeWidth="1.9"
        strokeLinecap="round"
        className="stroke-muted-2 group-hover/btn:stroke-white"
      >
        <path d="M12 5v14M5 12h14" />
      </svg>
    </button>
  );
}
