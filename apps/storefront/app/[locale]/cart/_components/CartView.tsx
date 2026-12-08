"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import { Link } from "@/i18n/navigation";
import { Card } from "@/components/ui/Card";
import { Badge } from "@/components/ui/Badge";
import { Button, LinkButton } from "@/components/ui/Button";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";
import { useFormatVnd } from "@/components/ui/Price";
import { useCart } from "@/lib/use-cart";
import {
  cartSubtotal,
  FREE_SHIP_AT,
  STANDARD_SHIPPING,
  PROMO_CODE,
  PROMO_DISCOUNT,
} from "@/lib/cart-store";

const DELIVERY_FIELDS = [
  { labelKey: "fieldName", placeholderKey: "fieldNamePh" },
  { labelKey: "fieldPhone", placeholderKey: "fieldPhonePh" },
  { labelKey: "fieldEmail", placeholderKey: "fieldEmailPh" },
  { labelKey: "fieldProvince", placeholderKey: "fieldProvincePh" },
  { labelKey: "fieldDistrict", placeholderKey: "fieldDistrictPh" },
  { labelKey: "fieldAddress", placeholderKey: "fieldAddressPh" },
] as const;

const PAYMENT_OPTIONS = [
  { key: "cod", labelKey: "paymentCod", descKey: "paymentCodDesc" },
  { key: "momo", labelKey: "paymentMomo", descKey: "paymentMomoDesc" },
  { key: "bank", labelKey: "paymentBank", descKey: "paymentBankDesc" },
  { key: "card", labelKey: "paymentCard", descKey: "paymentCardDesc" },
] as const;

export function CartView() {
  const { items, changeQty, remove, clear, ready, signedIn } = useCart();
  const blocked = items.some(
    (it) => !it.buyable || (it.availableQty !== null && it.qty > it.availableQty),
  );
  const t = useTranslations("CartView");
  const tBadges = useTranslations("Badges");
  const formatVnd = useFormatVnd();

  const [promoCode, setPromoCode] = useState("");
  const [promoApplied, setPromoApplied] = useState(false);
  const [promoError, setPromoError] = useState(false);
  const [payment, setPayment] = useState<(typeof PAYMENT_OPTIONS)[number]["key"]>("cod");
  const [ordered, setOrdered] = useState(false);

  const subtotal = cartSubtotal(items);
  const shipping = subtotal >= FREE_SHIP_AT || subtotal === 0 ? 0 : STANDARD_SHIPPING;
  const discount = promoApplied ? PROMO_DISCOUNT : 0;
  const total = Math.max(0, subtotal + shipping - discount);
  const freeshipPercent = Math.min(100, Math.round((subtotal / FREE_SHIP_AT) * 100));

  function handleApplyPromo() {
    if (promoCode.trim().toUpperCase() === PROMO_CODE) {
      setPromoApplied(true);
      setPromoError(false);
    } else {
      setPromoError(true);
      setPromoCode("");
    }
  }

  function handlePlaceOrder() {
    if (ordered || items.length === 0 || blocked) return;
    setOrdered(true);
    if (!signedIn) clear(); // demo checkout (frontend step D is mocked): never empty the real server cart
    setTimeout(() => {
      setOrdered(false);
      setPromoApplied(false);
    }, 2500);
  }

  return (
    <div className="flex flex-wrap items-start gap-7">
      <div className="flex min-w-[320px] flex-[999_1_560px] flex-col gap-5">
        <Card padded>
          <div className="mb-2 flex flex-wrap items-center justify-between gap-4">
            <h1 className="text-[clamp(24px,2.8vw,32px)] font-bold text-ink">{t("title")}</h1>
            <span className="text-sm font-semibold text-muted-2">
              {t("itemCount", { count: items.length })}
            </span>
          </div>

          <div className="my-5.5 rounded-2xl bg-cream p-4.5">
            <div className="mb-2.5 text-sm font-semibold text-label">
              {subtotal >= FREE_SHIP_AT
                ? t("freeshipReached")
                : t("freeshipProgress", { amount: formatVnd(FREE_SHIP_AT - subtotal) })}
            </div>
            <div className="h-2 overflow-hidden rounded-pill bg-[#F2E1CF]">
              <div
                className="h-full rounded-pill bg-coral transition-[width]"
                style={{ width: `${freeshipPercent}%` }}
              />
            </div>
          </div>

          {!ready ? (
            <p className="py-10 text-center text-muted-2">{t("loading")}</p>
          ) : items.length > 0 ? (
            <div className="flex flex-col gap-4.5">
              {items.map((it) => (
                <div
                  key={it.id}
                  className="flex flex-wrap items-center gap-4.5 border-b border-border-4 pb-4.5"
                >
                  <PlaceholderImage
                    label="Ảnh"
                    className="h-[104px] w-[104px] shrink-0 rounded-md"
                  />
                  <div className="flex min-w-[180px] flex-1 flex-col gap-1.5 basis-[220px]">
                    <Link
                      href={`/product/${it.slug}`}
                      className="text-base leading-[1.4] font-bold text-ink"
                    >
                      {it.name}
                    </Link>
                    <div className="text-[13px] font-semibold text-muted-2">
                      {it.brand}
                      {it.variant ? ` · ${it.variant}` : ""}
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      <Badge variant="age">{it.ageLabel}</Badge>
                      {it.buyable ? (
                        <Badge variant="safe">{tBadges("inStock")}</Badge>
                      ) : (
                        <Badge variant="age">{t("unavailable")}</Badge>
                      )}
                    </div>
                    {it.buyable && it.availableQty !== null && it.qty > it.availableQty && (
                      <p className="text-[13px] font-semibold text-coral-dark">
                        {t("onlyLeft", { qty: it.availableQty })}
                      </p>
                    )}
                    {it.priceChanged && (
                      <p className="text-[13px] font-semibold text-coral-dark">
                        {t("priceChanged")}
                      </p>
                    )}
                  </div>
                  <div className="flex items-center gap-1.5 rounded-pill bg-cream p-1.5">
                    <button
                      type="button"
                      aria-label={t("decreaseAria")}
                      onClick={() => changeQty(it.id, -1)}
                      className="flex h-[34px] w-[34px] items-center justify-center rounded-full bg-white text-lg font-bold text-label"
                    >
                      −
                    </button>
                    <span className="min-w-[28px] text-center text-[15px] font-bold">{it.qty}</span>
                    <button
                      type="button"
                      aria-label={t("increaseAria")}
                      onClick={() => changeQty(it.id, 1)}
                      className="flex h-[34px] w-[34px] items-center justify-center rounded-full bg-white text-lg font-bold text-label"
                    >
                      +
                    </button>
                  </div>
                  <div className="min-w-[120px] text-right">
                    <div className="font-heading text-lg font-bold text-coral">
                      {formatVnd(it.unitPrice * it.qty)}
                    </div>
                    <button
                      type="button"
                      onClick={() => remove(it.id)}
                      className="mt-1 text-[13px] font-semibold text-muted-4 hover:text-coral-dark"
                    >
                      {t("remove")}
                    </button>
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <div className="py-10 text-center">
              <p className="mb-2 font-script text-[28px] text-coral">{t("emptyTitle")}</p>
              <LinkButton href="/catalog" variant="primary" className="mt-2.5">
                {t("continueShopping")}
              </LinkButton>
            </div>
          )}

          <Link href="/catalog" className="mt-5.5 inline-flex items-center gap-2 text-sm font-bold">
            {t("continueShoppingArrow")}
          </Link>
        </Card>

        <Card padded>
          <h2 className="mb-4.5 text-xl font-bold text-ink">{t("deliveryTitle")}</h2>
          <div className="grid grid-cols-[repeat(auto-fit,minmax(220px,1fr))] gap-3.5">
            {DELIVERY_FIELDS.map((f) => (
              <label key={f.labelKey} className="flex flex-col gap-1.5">
                <span className="text-[13.5px] font-bold text-label">{t(f.labelKey)}</span>
                <input
                  placeholder={t(f.placeholderKey)}
                  className="rounded-2xl border border-border bg-[#FFFDFA] px-4 py-3.5 text-[15px] text-ink outline-none focus:border-coral"
                />
              </label>
            ))}
          </div>
          <label className="mt-3.5 flex flex-col gap-1.5">
            <span className="text-[13.5px] font-bold text-label">{t("fieldNote")}</span>
            <input
              placeholder={t("fieldNotePh")}
              className="rounded-2xl border border-border bg-[#FFFDFA] px-4 py-3.5 text-[15px] text-ink outline-none focus:border-coral"
            />
          </label>
        </Card>

        <Card padded>
          <h2 className="mb-4.5 text-xl font-bold text-ink">{t("paymentTitle")}</h2>
          <div className="flex flex-col gap-3">
            {PAYMENT_OPTIONS.map((opt) => (
              <button
                key={opt.key}
                type="button"
                onClick={() => setPayment(opt.key)}
                className={`flex w-full items-center gap-3.5 rounded-[20px] border-2 px-4.5 py-4 text-left transition-transform duration-200 hover:-translate-y-0.5 ${
                  payment === opt.key ? "border-coral bg-cream" : "border-border bg-white"
                }`}
              >
                <span
                  className={`h-5.5 w-5.5 shrink-0 rounded-full border-2 ${
                    payment === opt.key ? "border-coral bg-coral" : "border-track bg-white"
                  }`}
                />
                <span className="flex flex-col gap-0.5">
                  <span className="text-[15px] font-bold text-ink">{t(opt.labelKey)}</span>
                  <span className="text-[13px] font-semibold text-muted-2">{t(opt.descKey)}</span>
                </span>
              </button>
            ))}
          </div>
        </Card>
      </div>

      <aside className="sticky top-6 flex w-full max-w-[400px] flex-1 basis-[300px] flex-col gap-4">
        <Card padded>
          <h2 className="mb-4.5 text-xl font-bold text-ink">{t("summaryTitle")}</h2>
          <div className="mb-4.5 flex gap-2.5">
            <input
              value={promoCode}
              onChange={(e) => setPromoCode(e.target.value)}
              placeholder={promoError ? t("promoInvalidPh") : t("promoPh")}
              className="min-w-0 flex-1 rounded-2xl border border-border bg-[#FFFDFA] px-4 py-3.5 text-sm text-ink outline-none focus:border-coral"
            />
            <button
              type="button"
              onClick={handleApplyPromo}
              className="rounded-2xl bg-cream px-5 text-sm font-bold text-label hover:bg-pink"
            >
              {promoApplied ? t("applied") : t("apply")}
            </button>
          </div>

          <div className="flex flex-col gap-3 text-sm font-semibold text-label">
            <div className="flex justify-between">
              <span>{t("subtotal")}</span>
              <span className="font-bold text-ink">{formatVnd(subtotal)}</span>
            </div>
            <div className="flex justify-between">
              <span>{t("shipping")}</span>
              <span className="font-bold text-green-text">
                {shipping === 0 ? t("free") : formatVnd(shipping)}
              </span>
            </div>
            <div className="flex justify-between">
              <span>{t("discount")}</span>
              <span className="font-bold text-coral">
                {discount ? `-${formatVnd(discount)}` : "—"}
              </span>
            </div>
            <div className="my-1 h-px bg-border-4" />
            <div className="flex items-baseline justify-between">
              <span className="text-base font-bold text-ink">{t("total")}</span>
              <span className="font-heading text-3xl font-bold text-coral">{formatVnd(total)}</span>
            </div>
            <div className="text-[13px] font-semibold text-muted-3">
              {t("vatNote", { points: Math.round(total / 10000) })}
            </div>
          </div>

          <Button
            variant="primary"
            block
            className="mt-5 h-14"
            disabled={items.length === 0 || blocked}
            onClick={handlePlaceOrder}
          >
            {ordered ? t("ordered") : t("placeOrder", { total: formatVnd(total) })}
          </Button>
          <div className="mt-3 text-center text-[12.5px] leading-[1.6] font-semibold text-muted-3">
            {t("terms")}
          </div>
        </Card>

        <div className="rounded-lg bg-green-bg p-5.5">
          <div className="mb-2.5 font-heading text-lg font-bold text-green-dark">
            {t("giftTitle")}
          </div>
          <div className="flex items-center gap-3">
            <PlaceholderImage label="Quà" className="h-14 w-14 shrink-0 rounded-md" />
            <div className="text-pretty text-sm leading-[1.6] font-semibold text-green-text">
              {t("giftDesc")}
            </div>
          </div>
        </div>
      </aside>
    </div>
  );
}
