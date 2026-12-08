"use client";

import { useTranslations } from "next-intl";
import type { CartItem } from "@/types/product";
import { ageLabel } from "@/lib/age-label";
import { useCartStore } from "@/lib/cart-store";
import { useServerCart, type CartNotice } from "@/lib/server-cart-store";
import { useSession } from "@/lib/session-store";

/** A cart line as the pages show it; the server's lines also say whether they can still be bought. */
export type CartLineView = CartItem & {
  buyable: boolean;
  availableQty: number | null;
  /** The price now differs from the one the shopper put it in the cart at. */
  priceChanged: boolean;
};

export interface Cart {
  /** False while a signed-in shopper's cart is still loading. */
  ready: boolean;
  signedIn: boolean;
  items: CartLineView[];
  notice: CartNotice | null;
  /** Resolves false when the server refused (the notice says why). */
  add: (item: Omit<CartItem, "qty">, qty?: number) => Promise<boolean>;
  changeQty: (id: string, delta: number) => void;
  remove: (id: string) => void;
  clear: () => void;
  dismiss: () => void;
}

/** The cart in the browser while signed out, the server's cart (services/cart) once signed in. */
export function useCart(): Cart {
  const status = useSession((s) => s.status);
  const guest = useCartStore();
  const server = useServerCart();
  const tAge = useTranslations("Age");

  if (status !== "signed-in") {
    return {
      ready: true,
      signedIn: false,
      items: guest.items.map((it) => ({
        ...it,
        buyable: true,
        availableQty: null,
        priceChanged: false,
      })),
      notice: null,
      add: async (item, qty = 1) => {
        guest.add(item, qty);
        return true;
      },
      changeQty: guest.changeQty,
      remove: guest.remove,
      clear: guest.clear,
      dismiss: () => {},
    };
  }

  return {
    ready: server.loaded,
    signedIn: true,
    items: server.lines.map((l) => {
      const p = l.product;
      const sku = p?.skus.find((s) => s.id === l.skuId);
      return {
        id: l.skuId,
        slug: p?.slug ?? "",
        name: p?.name ?? "—",
        brand: p?.brand.name ?? "",
        variant: p && p.skus.length > 1 ? (sku?.variantLabel ?? "") : "",
        ageLabel: p ? ageLabel(tAge, p.ageMinMonths, p.ageMaxMonths) : "",
        unitPrice: l.unitPrice ?? l.unitPriceSeen,
        qty: l.qty,
        buyable: l.buyable,
        availableQty: l.availableQty,
        priceChanged: l.unitPrice !== null && l.unitPrice !== l.unitPriceSeen,
      };
    }),
    notice: server.notice,
    add: (item, qty = 1) => server.add(item.id, qty, item.unitPrice),
    changeQty: (id, delta) => {
      const line = server.lines.find((l) => l.skuId === id);
      if (line) void server.setQty(id, Math.min(99, line.qty + delta));
    },
    remove: (id) => void server.remove(id),
    clear: () =>
      void (async () => {
        for (const l of server.lines) await server.remove(l.skuId); // one at a time: each answer is the whole cart
      })(),
    dismiss: server.dismiss,
  };
}
