"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import { Button, LinkButton } from "@/components/ui/Button";
import { Card } from "@/components/ui/Card";
import { useFormatVnd } from "@/components/ui/Price";
import { useCart } from "@/lib/use-cart";
import { flyToCart } from "@/lib/fly-to-cart";
import { WishlistButton } from "./WishlistButton";

interface PurchaseBoxProps {
  product: { id: string; slug: string; name: string; brand: string; ageLabel: string };
  /** The SKUs that can be bought now. */
  skus: { id: string; label: string; price: number }[];
}

/**
 * Price/variant/qty/add-to-cart — one client island since variant choice
 * is shared state, against the real `useCartStore`. The price shown and stored is the
 * chosen SKU's own.
 */
export function PurchaseBox({ product, skus }: PurchaseBoxProps) {
  const [variantIndex, setVariantIndex] = useState(0);
  const [qty, setQty] = useState(1);
  const [added, setAdded] = useState(false);
  const { add } = useCart();
  const t = useTranslations("PurchaseBox");
  const formatVnd = useFormatVnd();
  const variant = skus[variantIndex];

  async function handleAddToCart(button?: HTMLElement) {
    const ok = await add(
      {
        id: variant.id,
        slug: product.slug,
        name: product.name,
        brand: product.brand,
        variant: skus.length > 1 ? variant.label : "",
        ageLabel: product.ageLabel,
        unitPrice: variant.price, // the chosen SKU's price, not the cheapest one: the server cart checks it
      },
      qty,
    );
    if (!ok) return; // the cart notice says why
    if (button) flyToCart(button);
    setAdded(true);
    setTimeout(() => setAdded(false), 2000);
  }

  if (!variant) return <p className="mb-5.5 font-bold text-muted-2">{t("unavailable")}</p>;

  return (
    <>
      <Card padded className="mb-5.5">
        <span className="font-heading text-4xl font-bold text-coral">
          {formatVnd(variant.price)}
        </span>
        <div className="mt-2 text-[13px] font-semibold text-muted-2">
          {t("vatNote", { points: Math.round(variant.price / 10000) })}
        </div>
      </Card>

      {skus.length > 1 && (
        <div className="mb-5.5">
          <div className="mb-2.5 text-sm font-bold text-label">{t("variantLabel")}</div>
          <div className="flex flex-wrap gap-2.5">
            {skus.map((v, i) => (
              <button
                key={v.id}
                type="button"
                onClick={() => setVariantIndex(i)}
                className={`rounded-2xl border-2 px-5 py-3 text-sm font-bold transition-transform duration-200 hover:-translate-y-0.5 ${
                  i === variantIndex
                    ? "border-coral bg-pink text-coral-text"
                    : "border-border bg-white text-label"
                }`}
              >
                {v.label}
              </button>
            ))}
          </div>
        </div>
      )}

      <div className="mb-5.5 flex flex-wrap items-center gap-3.5">
        <div className="flex items-center gap-1.5 rounded-pill border border-border bg-white p-1.5">
          <button
            type="button"
            aria-label={t("decreaseAria")}
            onClick={() => setQty((q) => Math.max(1, q - 1))}
            className="flex h-[38px] w-[38px] items-center justify-center rounded-full bg-cream text-xl font-bold text-label hover:bg-pink"
          >
            −
          </button>
          <span className="min-w-[34px] text-center text-base font-bold">{qty}</span>
          <button
            type="button"
            aria-label={t("increaseAria")}
            onClick={() => setQty((q) => q + 1)}
            className="flex h-[38px] w-[38px] items-center justify-center rounded-full bg-cream text-xl font-bold text-label hover:bg-pink"
          >
            +
          </button>
        </div>
        <Button
          type="button"
          variant="outline"
          onClick={(e) => void handleAddToCart(e.currentTarget)}
          className="h-14 min-w-[200px] flex-1"
        >
          {added ? t("added") : t("addToCart")}
        </Button>
        <LinkButton
          href="/cart"
          variant="primary"
          className="h-14 min-w-[200px] flex-1"
          onClick={() => void handleAddToCart()}
        >
          {t("buyNow")}
        </LinkButton>
      </div>
      <WishlistButton productId={product.id} />
    </>
  );
}
