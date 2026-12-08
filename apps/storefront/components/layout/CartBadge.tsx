"use client";

import { useEffect } from "react";
import { useLocale, useTranslations } from "next-intl";
import { cartCount, useCartStore } from "@/lib/cart-store";
import { useServerCart } from "@/lib/server-cart-store";
import { useSession } from "@/lib/session-store";
import { useCart } from "@/lib/use-cart";

/**
 * The one client leaf inside the otherwise-server Header, mounted on every page. It rehydrates the
 * guest cart after mount (`cart-store.ts` sets `skipHydration` so the first client render matches
 * the server's), and follows the session: signing in merges the guest cart into the server cart,
 * signing out forgets the server cart.
 */
export function CartBadge() {
  const { items } = useCart();
  const status = useSession((s) => s.status);
  const locale = useLocale();
  const t = useTranslations("CartBadge");

  useEffect(() => {
    useCartStore.persist.rehydrate();
  }, []);

  useEffect(() => {
    if (status === "signed-in") void useServerCart.getState().merge(locale);
    else if (status === "anonymous") useServerCart.getState().reset();
  }, [status, locale]);

  return <span>{t("label", { count: cartCount(items) })}</span>;
}
