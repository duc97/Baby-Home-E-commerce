"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import { useRouter } from "@/i18n/navigation";
import { AddToWishlistMutation } from "@/lib/api/queries";
import { gql } from "@/lib/gql";
import { useSession } from "@/lib/session-store";

/** Saves the product to the signed-in shopper's wishlist; signed out, it leads to sign-in. */
export function WishlistButton({ productId }: { productId: string }) {
  const t = useTranslations("PurchaseBox");
  const status = useSession((s) => s.status);
  const router = useRouter();
  const [state, setState] = useState<"idle" | "saved" | "failed">("idle");

  async function save() {
    if (status !== "signed-in") return router.push("/login");
    try {
      const { addToWishlist } = await gql(AddToWishlistMutation, { productId });
      setState(addToWishlist.userErrors.length > 0 ? "failed" : "saved"); // LIMIT_REACHED: the list holds 200
    } catch {
      setState("failed");
    }
  }

  return (
    <button
      type="button"
      onClick={() => void save()}
      disabled={state === "saved"}
      className="mt-3.5 text-sm font-bold text-coral-text hover:underline disabled:no-underline"
    >
      {state === "saved"
        ? t("wishlistSaved")
        : state === "failed"
          ? t("wishlistFailed")
          : t("wishlistAdd")}
    </button>
  );
}
