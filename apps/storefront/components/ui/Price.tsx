"use client";

import { useFormatter, useLocale } from "next-intl";

/**
 * Ported from _prototype/assets/js/cart-store.js's `vnd()`, then made
 * locale-aware for bước 2.3: VND stays the only currency for both locales
 * (see docs/frontend-plan.html §3) — only the digit grouping changes
 * (`629.000₫` for `vi`, `629,000 ₫` for `en`), not the currency itself. That
 * grouping difference is exactly what `next-intl`'s `format.number()` gives
 * for free from the current locale; the symbol and its spacing (no space
 * for `vi`, one space for `en`, per the prototype's own convention) are
 * appended manually since `Intl.NumberFormat`'s `currency` style doesn't
 * let you pin the symbol's position independent of locale.
 *
 * A hook, not a plain function, because it needs the current locale from
 * `NextIntlClientProvider`'s context — same reasoning as `ProductCard`
 * (bước 2.2): this only needs to work correctly wherever it's actually
 * rendered client-side, which callers already are.
 */
export function useFormatVnd() {
  const format = useFormatter();
  const locale = useLocale();

  return (amount: number) => {
    const digits = format.number(amount);
    return locale === "vi" ? `${digits}₫` : `${digits} ₫`;
  };
}

const SIZE_CLASSES = {
  sm: "text-lg",
  md: "text-xl",
  lg: "text-4xl",
} as const;

interface PriceProps {
  amount: number;
  oldAmount?: number;
  size?: keyof typeof SIZE_CLASSES;
  /** "stacked" for product cards, "inline" for product-detail hero price. */
  layout?: "stacked" | "inline";
}

export function Price({ amount, oldAmount, size = "md", layout = "stacked" }: PriceProps) {
  const formatVnd = useFormatVnd();

  return (
    <div className={layout === "inline" ? "flex items-baseline gap-3.5" : "flex flex-col"}>
      <span className={`font-heading font-bold text-coral ${SIZE_CLASSES[size]}`}>
        {formatVnd(amount)}
      </span>
      {oldAmount !== undefined && (
        <span className="text-xs font-semibold text-muted-4 line-through">
          {formatVnd(oldAmount)}
        </span>
      )}
    </div>
  );
}
