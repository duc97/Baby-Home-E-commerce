"use client";

import { useEffect } from "react";
import { useTranslations } from "next-intl";
import { useFormatVnd } from "@/components/ui/Price";
import { useCart } from "@/lib/use-cart";

const KNOWN = ["PRICE_CHANGED", "OUT_OF_STOCK", "SKU_UNAVAILABLE", "LIMIT_REACHED"];

/** Tells the shopper why the server cart refused a change, or what merging their cart changed. */
export function CartNoticeToast() {
  const { notice, dismiss } = useCart();
  const t = useTranslations("CartNotice");
  const formatVnd = useFormatVnd();

  useEffect(() => {
    if (!notice) return;
    const id = setTimeout(dismiss, 8000);
    return () => clearTimeout(id);
  }, [notice, dismiss]);

  if (!notice) return null;

  let text: string;
  if (notice.kind === "merged") text = t("merged", { count: notice.notes.length });
  else if (notice.kind === "failed") text = t("failed");
  else if (!KNOWN.includes(notice.code)) text = t("failed");
  else
    text = t(notice.code, {
      price: formatVnd(notice.currentPrice ?? 0),
      qty: notice.availableQty ?? 0,
    });

  return (
    <div
      role="status"
      className="fixed right-4 bottom-4 z-50 flex max-w-[360px] items-start gap-3 rounded-2xl bg-ink px-4 py-3 text-[14px] text-white shadow-lg"
    >
      <p className="flex-1 leading-[1.5]">{text}</p>
      <button type="button" onClick={dismiss} className="font-bold" aria-label={t("dismiss")}>
        ×
      </button>
    </div>
  );
}
