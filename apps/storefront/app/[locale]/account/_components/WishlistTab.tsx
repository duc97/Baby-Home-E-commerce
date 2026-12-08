"use client";

import { useEffect, useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import type { Locale, ProductCardFragment } from "@nhabe/api-client";
import { Link } from "@/i18n/navigation";
import { useFormatVnd } from "@/components/ui/Price";
import { RemoveFromWishlistMutation, WishlistQuery } from "@/lib/api/queries";
import { gql } from "@/lib/gql";
import { ErrorText, Panel } from "./shared";

export function WishlistTab() {
  const t = useTranslations("AccountDashboard");
  const locale = useLocale();
  const formatVnd = useFormatVnd();
  const [items, setItems] = useState<ProductCardFragment[] | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    gql(WishlistQuery, { locale: locale.toUpperCase() as Locale })
      .then((d) => setItems(d.viewer?.wishlist ?? []))
      .catch(() => setFailed(true));
  }, [locale]);

  async function remove(id: string) {
    setItems((prev) => prev?.filter((p) => p.id !== id) ?? null);
    await gql(RemoveFromWishlistMutation, { productId: id }).catch(() => setFailed(true));
  }

  return (
    <Panel title={t("wishlistTitle")}>
      {failed && <ErrorText>{t("errors.UNAVAILABLE")}</ErrorText>}
      {items && items.length === 0 && <p className="text-[14px] text-muted-3">{t("noWishlist")}</p>}
      <ul className="grid grid-cols-[repeat(auto-fit,minmax(220px,1fr))] gap-3.5">
        {items?.map((p) => (
          <li key={p.id} className="rounded-[20px] border border-border-4 p-4.5">
            <Link href={`/product/${p.slug}`} className="text-[15px] font-bold text-ink">
              {p.name}
            </Link>
            <div className="text-[13px] font-semibold text-muted-2">{p.brand.name}</div>
            <div className="mt-2 flex items-center justify-between">
              <span className="font-heading font-bold text-coral">{formatVnd(p.listingPrice)}</span>
              <button
                type="button"
                onClick={() => void remove(p.id)}
                className="text-[13px] font-semibold text-muted-4 hover:text-coral-dark"
              >
                {t("deleteAction")}
              </button>
            </div>
          </li>
        ))}
      </ul>
    </Panel>
  );
}
