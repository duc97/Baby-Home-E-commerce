"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import { Button, LinkButton } from "@/components/ui/Button";
import { Card } from "@/components/ui/Card";
import { useFormatVnd } from "@/components/ui/Price";
import { useCartStore } from "@/lib/cart-store";

const PRODUCT_ID = "p1";
const PRODUCT_NAME = "Sữa công thức số 1 hữu cơ 800g";
const PRODUCT_BRAND = "Vinamilk Organic";
const PRODUCT_AGE_LABEL = "0–6 tháng";

const VARIANTS = [
  { label: "400g", price: 629000, oldPrice: 719000 },
  { label: "800g", price: 629000, oldPrice: 719000 },
  { label: "Combo 2 hộp 800g", price: 1190000, oldPrice: 1390000 },
];

/**
 * Price/variant/qty/add-to-cart — one client island since variant choice
 * changes the displayed price (shared state), matching
 * _prototype/assets/js/product.js, now against the real `useCartStore`
 * (bước 1.6 giỏ hàng) instead of the placeholder confirmation-only version.
 */
export function PurchaseBox() {
  const [variantIndex, setVariantIndex] = useState(0);
  const [qty, setQty] = useState(1);
  const [added, setAdded] = useState(false);
  const add = useCartStore((s) => s.add);
  const variant = VARIANTS[variantIndex];
  const t = useTranslations("PurchaseBox");
  const formatVnd = useFormatVnd();

  function handleAddToCart() {
    add(
      {
        id: PRODUCT_ID,
        name: PRODUCT_NAME,
        brand: PRODUCT_BRAND,
        variant: variant.label,
        ageLabel: PRODUCT_AGE_LABEL,
        unitPrice: variant.price,
      },
      qty,
    );
    setAdded(true);
    setTimeout(() => setAdded(false), 2000);
  }

  return (
    <>
      <Card padded className="mb-5.5">
        <div className="flex flex-wrap items-baseline gap-3.5">
          <span className="font-heading text-4xl font-bold text-coral">
            {formatVnd(variant.price)}
          </span>
          <span className="text-[17px] font-semibold text-muted-4 line-through">
            {formatVnd(variant.oldPrice)}
          </span>
          <span className="rounded-pill bg-gold-bg px-3 py-1.5 text-xs font-bold text-gold-text">
            {t("savings", { amount: formatVnd(variant.oldPrice - variant.price) })}
          </span>
        </div>
        <div className="mt-2 text-[13px] font-semibold text-muted-2">
          {t("vatNote", { points: Math.round(variant.price / 10000) })}
        </div>
      </Card>

      <div className="mb-5.5">
        <div className="mb-2.5 text-sm font-bold text-label">{t("variantLabel")}</div>
        <div className="flex flex-wrap gap-2.5">
          {VARIANTS.map((v, i) => (
            <button
              key={v.label}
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
          onClick={handleAddToCart}
          className="h-14 min-w-[200px] flex-1"
        >
          {added ? t("added") : t("addToCart")}
        </Button>
        <LinkButton
          href="/cart"
          variant="primary"
          className="h-14 min-w-[200px] flex-1"
          onClick={handleAddToCart}
        >
          {t("buyNow")}
        </LinkButton>
      </div>
    </>
  );
}
