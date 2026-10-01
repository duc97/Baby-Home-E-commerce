"use client";

import { useEffect } from "react";
import { useTranslations } from "next-intl";
import { useCartStore, cartCount } from "@/lib/cart-store";

/**
 * The one client leaf inside the otherwise-server Header — reads the
 * zustand cart store, which persists to localStorage. `cart-store.ts` sets
 * `skipHydration: true` specifically so this component's first client
 * render matches the server's (both use `DEFAULT_ITEMS`); this effect
 * triggers the real rehydration once, after mount — same timing as any
 * other client-only state read, and the only place in the app that needs
 * to do this (one shared store instance, `Header` is mounted on every
 * page via the root layout).
 */
export function CartBadge() {
  const items = useCartStore((s) => s.items);
  const t = useTranslations("CartBadge");

  useEffect(() => {
    useCartStore.persist.rehydrate();
  }, []);

  return <span>{t("label", { count: cartCount(items) })}</span>;
}
