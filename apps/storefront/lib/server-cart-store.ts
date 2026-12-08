import { create } from "zustand";
import type {
  CartFieldsFragment,
  Locale,
  MergeCartMutation as MergeCartResult,
} from "@nhabe/api-client";
import {
  AddToCartMutation,
  CartQuery,
  MergeCartMutation,
  RemoveCartItemMutation,
  SetCartItemQtyMutation,
} from "@/lib/api/queries";
import { useCartStore } from "@/lib/cart-store";
import { gql } from "@/lib/gql";

export type ServerLine = CartFieldsFragment["lines"][number];

type Refusal = { code: string; currentPrice?: number | null; availableQty?: number | null };

/** What the shopper is told after a cart change: a refusal, the merge notes, or a failure. */
export type CartNotice =
  | ({ kind: "refused" } & Refusal)
  | { kind: "merged"; notes: MergeCartResult["mergeCart"]["notes"] }
  | { kind: "failed" };

type Payload = { cart: CartFieldsFragment; userErrors: Refusal[] };

interface ServerCartState {
  lines: ServerLine[];
  loaded: boolean;
  notice: CartNotice | null;
  /** The price a PRICE_CHANGED answer gave per SKU: the next add asks for it, not the page's. */
  priceSeen: Record<string, number>;
  locale: Locale;
  load: (locale: string) => Promise<void>;
  /** Adds the signed-out cart (once per guestCartId), then shows the merged cart. */
  merge: (locale: string) => Promise<void>;
  add: (skuId: string, qty: number, price: number) => Promise<boolean>;
  setQty: (skuId: string, qty: number) => Promise<void>;
  remove: (skuId: string) => Promise<void>;
  reset: () => void;
  dismiss: () => void;
}

const toLocale = (locale: string) => locale.toUpperCase() as Locale;

export const useServerCart = create<ServerCartState>()((set, get) => {
  // A mutation's answer carries the cart as it stands, refused or not.
  async function run(skuId: string, fn: () => Promise<Payload>): Promise<boolean> {
    try {
      const p = await fn();
      const refusal = p.userErrors[0];
      set((s) => ({
        lines: p.cart.lines,
        notice: refusal ? { kind: "refused", ...refusal } : null,
        priceSeen:
          refusal?.code === "PRICE_CHANGED" && refusal.currentPrice
            ? { ...s.priceSeen, [skuId]: refusal.currentPrice }
            : s.priceSeen,
      }));
      return !refusal;
    } catch {
      set({ notice: { kind: "failed" } });
      await get().load(get().locale); // undo the optimistic change
      return false;
    }
  }

  return {
    lines: [],
    loaded: false,
    notice: null,
    priceSeen: {},
    locale: "VI",

    load: async (locale) => {
      const l = toLocale(locale);
      set({ locale: l });
      try {
        const data = await gql(CartQuery, { locale: l });
        set({ lines: data.viewer?.cart.lines ?? [], loaded: true });
      } catch {
        set({ loaded: true, notice: { kind: "failed" } });
      }
    },

    merge: async (locale) => {
      const guest = useCartStore.getState();
      if (guest.items.length === 0) return get().load(locale);
      const l = toLocale(locale);
      set({ locale: l });
      try {
        const { mergeCart } = await gql(MergeCartMutation, {
          guestCartId: guest.ensureGuestCartId(),
          lines: guest.items.map((it) => ({
            skuId: it.id,
            qty: Math.min(99, it.qty),
            unitPriceSeen: it.unitPrice,
          })),
          locale: l,
        });
        guest.clear(); // only now: a merge that got no answer is sent again with the same id
        set({
          lines: mergeCart.cart.lines,
          loaded: true,
          notice: mergeCart.notes.length ? { kind: "merged", notes: mergeCart.notes } : null,
        });
      } catch {
        set({ notice: { kind: "failed" } });
        await get().load(locale);
      }
    },

    add: (skuId, qty, price) =>
      run(skuId, async () => {
        const { addToCart } = await gql(AddToCartMutation, {
          skuId,
          qty,
          expectedUnitPrice: get().priceSeen[skuId] ?? price,
          locale: get().locale,
        });
        return addToCart;
      }),

    setQty: async (skuId, qty) => {
      const line = get().lines.find((l) => l.skuId === skuId);
      if (!line || line.unitPrice === null || qty < 1) return;
      const expectedUnitPrice = line.unitPrice;
      set((s) => ({ lines: s.lines.map((l) => (l.skuId === skuId ? { ...l, qty } : l)) }));
      await run(skuId, async () => {
        const { setCartItemQty } = await gql(SetCartItemQtyMutation, {
          skuId,
          qty,
          expectedUnitPrice,
          locale: get().locale,
        });
        return setCartItemQty;
      });
    },

    remove: async (skuId) => {
      set((s) => ({ lines: s.lines.filter((l) => l.skuId !== skuId) }));
      await run(skuId, async () => {
        const { removeCartItem } = await gql(RemoveCartItemMutation, {
          skuId,
          locale: get().locale,
        });
        return removeCartItem;
      });
    },

    reset: () => set({ lines: [], loaded: false, notice: null, priceSeen: {} }),
    dismiss: () => set({ notice: null }),
  };
});
