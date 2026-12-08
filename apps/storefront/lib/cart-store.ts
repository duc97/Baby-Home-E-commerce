import { create } from "zustand";
import { persist } from "zustand/middleware";
import type { CartItem } from "@/types/product";

/**
 * Ported from _prototype/assets/js/cart-store.js — same merge-by-id behavior
 * on add(); a line is one SKU (`id` is the SKU id). v2: v1 held the prototype's
 * mock product ids, which mean nothing to the catalog. This is the guest
 * cart and needs no backend: `services/cart` + merging into a server cart
 * on login is Giai đoạn 3 bước 3.4, layered on top of this later, not a
 * replacement for it.
 */
interface CartState {
  items: CartItem[];
  /** The id mergeCart sends for this guest cart (B5.3): made once, kept until the cart is cleared. */
  guestCartId: string | null;
  ensureGuestCartId: () => string;
  add: (item: Omit<CartItem, "qty">, qty?: number) => void;
  setQty: (id: string, qty: number) => void;
  changeQty: (id: string, delta: number) => void;
  remove: (id: string) => void;
  clear: () => void;
}

export const useCartStore = create<CartState>()(
  persist(
    (set, get) => ({
      items: [],
      guestCartId: null,
      ensureGuestCartId: () => {
        const id = get().guestCartId ?? crypto.randomUUID();
        set({ guestCartId: id });
        return id;
      },
      add: (item, qty = 1) =>
        set((state) => {
          const existing = state.items.find((it) => it.id === item.id);
          if (existing) {
            return {
              items: state.items.map((it) =>
                it.id === item.id ? { ...it, qty: it.qty + qty } : it,
              ),
            };
          }
          return { items: [...state.items, { ...item, qty }] };
        }),
      setQty: (id, qty) =>
        set((state) => ({
          items: state.items.map((it) => (it.id === id ? { ...it, qty: Math.max(1, qty) } : it)),
        })),
      changeQty: (id, delta) => {
        const it = get().items.find((x) => x.id === id);
        if (!it) return;
        get().setQty(id, it.qty + delta);
      },
      remove: (id) => set((state) => ({ items: state.items.filter((it) => it.id !== id) })),
      clear: () => set({ items: [], guestCartId: null }),
    }),
    /**
     * `skipHydration: true` because zustand's `persist` otherwise reads
     * `localStorage` SYNCHRONOUSLY as part of `create()` itself, on the
     * client — before React ever gets to render, let alone hydrate. That
     * means the client's *first* render already reflects the real
     * persisted cart while the server-rendered HTML (no `localStorage`
     * there) used `DEFAULT_ITEMS` — a real hydration mismatch, not a
     * hypothetical one (verified directly against this exact zustand
     * version: `create()` returns with `persist.hasHydrated() === true`
     * already). Skipping it here means the first client render matches
     * SSR; `CartBadge`'s `useEffect` calls `persist.rehydrate()` once,
     * after mount, to apply the real data — the actual "safe" version of
     * what this file's comment used to (incorrectly) claim already
     * happened automatically.
     */
    { name: "nhabe_cart_v2", skipHydration: true },
  ),
);

export function cartCount(items: CartItem[]): number {
  return items.reduce((sum, it) => sum + it.qty, 0);
}

export function cartSubtotal(items: CartItem[]): number {
  return items.reduce((sum, it) => sum + it.unitPrice * it.qty, 0);
}

export const FREE_SHIP_AT = 399000;
export const STANDARD_SHIPPING = 30000;
export const PROMO_CODE = "NHABE50";
export const PROMO_DISCOUNT = 50000;
