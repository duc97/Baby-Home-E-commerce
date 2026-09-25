"use client";

import { useState } from "react";
import type { ReactNode } from "react";
import { useTranslations } from "next-intl";
import { Link } from "@/i18n/navigation";
import { Badge } from "@/components/ui/Badge";
import { Button, LinkButton } from "@/components/ui/Button";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";
import { Price } from "@/components/ui/Price";

type TabKey = "profile" | "orders" | "address" | "wishlist" | "voucher";

const MENU: { key: TabKey; labelKey: string; iconBg: string; icon: ReactNode }[] = [
  {
    key: "profile",
    labelKey: "menuProfile",
    iconBg: "#FADCD9",
    icon: (
      <svg
        width="18"
        height="18"
        viewBox="0 0 24 24"
        fill="none"
        stroke="#D97B6C"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8z" />
        <path d="M4.5 20a7.5 7.5 0 0 1 15 0" />
      </svg>
    ),
  },
  {
    key: "orders",
    labelKey: "menuOrders",
    iconBg: "#FDEBC8",
    icon: (
      <svg
        width="18"
        height="18"
        viewBox="0 0 24 24"
        fill="none"
        stroke="#C89A4B"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M6 6h15l-1.6 8.5a2 2 0 0 1-2 1.6H9.2a2 2 0 0 1-2-1.6L5.4 4H3" />
        <circle cx="9.5" cy="20" r="1.3" />
        <circle cx="18" cy="20" r="1.3" />
      </svg>
    ),
  },
  {
    key: "address",
    labelKey: "menuAddress",
    iconBg: "#DDEFE8",
    icon: (
      <svg
        width="18"
        height="18"
        viewBox="0 0 24 24"
        fill="none"
        stroke="#5C9E86"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M12 21s7-5.6 7-11a7 7 0 1 0-14 0c0 5.4 7 11 7 11z" />
        <circle cx="12" cy="10" r="3" />
      </svg>
    ),
  },
  {
    key: "wishlist",
    labelKey: "menuWishlist",
    iconBg: "#EDE4F5",
    icon: (
      <svg
        width="18"
        height="18"
        viewBox="0 0 24 24"
        fill="none"
        stroke="#8B72AE"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M12 20s-7-4.3-7-9a4 4 0 0 1 7-2.6A4 4 0 0 1 19 11c0 4.7-7 9-7 9z" />
      </svg>
    ),
  },
  {
    key: "voucher",
    labelKey: "menuVoucher",
    iconBg: "#FDEBC8",
    icon: (
      <svg
        width="18"
        height="18"
        viewBox="0 0 24 24"
        fill="none"
        stroke="#C89A4B"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M4 8a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2 2 2 0 0 0 0 4 2 2 0 0 1 0 4 2 2 0 0 1-2 2H6a2 2 0 0 1-2-2 2 2 0 0 0 0-4 2 2 0 0 1 0-4z" />
        <path d="M14 8.5v7" />
      </svg>
    ),
  },
];

/** `labelKey`s are the fixed form-field chrome (translated); `value`s are this mock user's own data. */
const PROFILE_FIELDS = [
  { labelKey: "fieldFullName", value: "Nguyễn Thị Ngọc Anh" },
  { labelKey: "fieldPhone", value: "0912 345 678" },
  { labelKey: "fieldEmail", value: "ngocanh@email.com" },
  { labelKey: "fieldDob", value: "14/07/1994" },
  { labelKey: "fieldProvince", value: "Hà Nội" },
  { labelKey: "fieldStage", value: "Đang nuôi con nhỏ" },
];

const KIDS = [
  { name: "Bé Sóc", meta: "8 tháng · sinh 12/2025", stage: "Đang ăn dặm" },
  { name: "Bé Bơ", meta: "3 tuổi · sinh 05/2023", stage: "Đi mẫu giáo" },
];

const INITIAL_PREFS = [
  { key: "order", titleKey: "notifOrderTitle", subtitleKey: "notifOrderDesc", on: true },
  { key: "tip", titleKey: "notifTipTitle", subtitleKey: "notifTipDesc", on: true },
  { key: "promo", titleKey: "notifPromoTitle", subtitleKey: "notifPromoDesc", on: false },
];

const ORDERS: {
  id: string;
  date: string;
  itemCount: number;
  status: "shipping" | "delivered";
  total: number;
  thumbCount: number;
}[] = [
  {
    id: "NB-24817",
    date: "18/09/2026",
    itemCount: 3,
    status: "shipping",
    total: 1301000,
    thumbCount: 3,
  },
  {
    id: "NB-24455",
    date: "02/09/2026",
    itemCount: 2,
    status: "delivered",
    total: 874000,
    thumbCount: 2,
  },
  {
    id: "NB-23980",
    date: "11/08/2026",
    itemCount: 4,
    status: "delivered",
    total: 2146000,
    thumbCount: 3,
  },
];

const ADDRESSES = [
  {
    title: "Nhà riêng",
    isDefault: true,
    phone: "0912 345 678",
    address: "Số 18, ngõ 24 Trần Duy Hưng, P. Trung Hoà, Q. Cầu Giấy, Hà Nội",
  },
  {
    title: "Nhà ông bà ngoại",
    isDefault: false,
    phone: "0987 654 321",
    address: "Thôn Đông, xã Tân Hội, huyện Đan Phượng, Hà Nội",
  },
];

/**
 * Same names/prices as 3 of `lib/mock/products.ts`'s PRODUCTS in _prototype's
 * account.html, but kept as a plain inline array here rather than looked up
 * by id — matching the precedent just set by article/page.tsx's
 * RELATED_PRODUCTS (also plain inline, also partially overlapping PRODUCTS).
 * This list's 4th item ("Máy tiệt trùng...") isn't in PRODUCTS at all, so a
 * lookup would need to mix an id-based and an ad-hoc item anyway.
 */
const WISHLIST = [
  { name: "Ghế ăn dặm gấp gọn có đai", price: 1150000 },
  { name: "Xe chòi chân gỗ tự nhiên", price: 765000 },
  { name: "Bộ xếp hình gỗ 60 chi tiết", price: 429000 },
  { name: "Máy tiệt trùng bình sữa hơi nước", price: 1290000 },
];

const VOUCHERS: { code: string; bg: string; codeColor: string; title: string; subtitle: string }[] =
  [
    {
      code: "50K",
      bg: "bg-pink",
      codeColor: "text-coral-text",
      title: "Giảm 50.000₫ cho đơn từ 400.000₫",
      subtitle: "Hạn dùng 30/09/2026",
    },
    {
      code: "FREE",
      bg: "bg-green-bg",
      codeColor: "text-green-text",
      title: "Miễn phí giao hàng toàn quốc",
      subtitle: "Hạn dùng 15/10/2026",
    },
    {
      code: "10%",
      bg: "bg-gold-bg",
      codeColor: "text-gold-text",
      title: "Giảm 10% nhóm hàng ăn dặm",
      subtitle: "Tối đa 120.000₫ · Hạn 31/10/2026",
    },
  ];

/**
 * The whole two-column dashboard (tab menu + panels) is one client leaf, same
 * shape as CatalogBrowser: the menu's active state and the visible panel are
 * the same piece of state, and they render as siblings (aside vs content
 * column) so they can't be split across a server/client boundary anyway.
 */
export function AccountDashboard() {
  const [tab, setTab] = useState<TabKey>("profile");
  const [editing, setEditing] = useState(false);
  const [prefs, setPrefs] = useState(INITIAL_PREFS);
  const t = useTranslations("AccountDashboard");

  function togglePref(key: string) {
    setPrefs((prev) => prev.map((p) => (p.key === key ? { ...p, on: !p.on } : p)));
  }

  return (
    <div className="flex flex-wrap items-start gap-7">
      <aside className="flex w-full max-w-[300px] flex-1 basis-[240px] flex-col gap-4">
        <nav className="flex flex-col gap-1.5 rounded-lg bg-white p-4 shadow-md">
          {MENU.map((item) => (
            <button
              key={item.key}
              type="button"
              onClick={() => setTab(item.key)}
              className={`flex w-full items-center gap-3 rounded-[18px] px-4 py-3.5 text-left text-[15px] font-bold transition-colors ${
                tab === item.key ? "bg-cream text-ink" : "text-label hover:bg-cream"
              }`}
            >
              <span
                className="flex h-[34px] w-[34px] shrink-0 items-center justify-center rounded-full"
                style={{ background: item.iconBg }}
              >
                {item.icon}
              </span>
              {t(item.labelKey)}
            </button>
          ))}
        </nav>

        <div className="rounded-lg bg-green-bg p-6">
          <div className="mb-2 font-heading text-lg font-bold text-green-dark">
            {t("pointsTitle")}
          </div>
          <div className="font-heading text-[34px] leading-none font-bold text-green-dark">
            1.240
          </div>
          <p className="my-3.5 text-pretty text-[13.5px] leading-[1.65] text-green-text">
            {t("pointsDesc")}
          </p>
          <div className="h-2 overflow-hidden rounded-pill bg-track">
            <div className="h-full w-[82%] rounded-pill bg-green" />
          </div>
        </div>

        <LinkButton href="/" variant="plain" size="sm">
          {t("logout")}
        </LinkButton>
      </aside>

      <div className="min-w-[320px] flex-[999_1_560px]">
        {tab === "profile" && (
          <div className="flex flex-col gap-5">
            <div className="rounded-lg bg-white p-[clamp(20px,2.5vw,30px)] shadow-md">
              <div className="mb-5 flex flex-wrap items-center justify-between gap-4">
                <h2 className="text-[23px] font-bold text-ink">{t("profileTitle")}</h2>
                <Button variant="soft" size="sm" onClick={() => setEditing((e) => !e)}>
                  {editing ? t("save") : t("edit")}
                </Button>
              </div>
              <div className="grid grid-cols-[repeat(auto-fit,minmax(220px,1fr))] gap-3.5">
                {PROFILE_FIELDS.map((f) => (
                  <label key={f.labelKey} className="flex flex-col gap-1.5">
                    <span className="text-[13.5px] font-bold text-label">{t(f.labelKey)}</span>
                    <input
                      defaultValue={f.value}
                      readOnly={!editing}
                      className={`rounded-md border px-4 py-3.5 text-[15px] text-ink outline-none focus:border-coral ${
                        editing ? "border-border bg-input-bg" : "border-transparent bg-cream"
                      }`}
                    />
                  </label>
                ))}
              </div>
            </div>

            <div className="rounded-lg bg-white p-[clamp(20px,2.5vw,30px)] shadow-md">
              <div className="mb-1.5 flex flex-wrap items-center justify-between gap-4">
                <h2 className="text-[23px] font-bold text-ink">{t("kidsTitle")}</h2>
                <Button variant="dashed" size="sm">
                  {t("addKid")}
                </Button>
              </div>
              <p className="mb-5 text-pretty text-sm font-semibold text-muted-2">
                {t("kidsSubtitle")}
              </p>
              <div className="grid grid-cols-[repeat(auto-fit,minmax(250px,1fr))] gap-4">
                {KIDS.map((kid) => (
                  <div
                    key={kid.name}
                    className="flex items-center gap-4 rounded-[22px] bg-cream p-4.5"
                  >
                    <PlaceholderImage label="Ảnh" shape="circle" className="h-14 w-14 shrink-0" />
                    <div>
                      <div className="text-base font-bold text-ink">{kid.name}</div>
                      <div className="mt-0.5 text-[13.5px] font-semibold text-muted-2">
                        {kid.meta}
                      </div>
                      <div className="mt-1.5">
                        <Badge variant="age">{kid.stage}</Badge>
                      </div>
                    </div>
                  </div>
                ))}
              </div>
            </div>

            <div className="rounded-lg bg-white p-[clamp(20px,2.5vw,30px)] shadow-md">
              <h2 className="mb-4.5 text-[23px] font-bold text-ink">{t("notifTitle")}</h2>
              <div className="flex flex-col gap-3.5">
                {prefs.map((p) => (
                  <div
                    key={p.key}
                    className="flex items-center justify-between gap-4 rounded-[20px] bg-cream px-4.5 py-3.5"
                  >
                    <div>
                      <div className="text-[15px] font-bold text-ink">{t(p.titleKey)}</div>
                      <div className="mt-0.5 text-[13px] font-semibold text-muted-2">
                        {t(p.subtitleKey)}
                      </div>
                    </div>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={p.on}
                      onClick={() => togglePref(p.key)}
                      className={`flex h-8 w-14 shrink-0 items-center rounded-pill p-1 transition-colors ${
                        p.on ? "justify-end bg-coral" : "justify-start bg-track"
                      }`}
                    >
                      <span className="h-6 w-6 rounded-full bg-white shadow-sm" />
                    </button>
                  </div>
                ))}
              </div>
            </div>
          </div>
        )}

        {tab === "orders" && (
          <div className="rounded-lg bg-white p-[clamp(20px,2.5vw,30px)] shadow-md">
            <h2 className="mb-5 text-[23px] font-bold text-ink">{t("ordersTitle")}</h2>
            <div className="flex flex-col gap-4">
              {ORDERS.map((o) => (
                <div key={o.id} className="rounded-[22px] border border-border-4 p-5">
                  <div className="mb-3.5 flex flex-wrap items-center justify-between gap-3.5">
                    <div>
                      <div className="text-[15.5px] font-bold text-ink">
                        {t("orderNumber", { id: o.id })}
                      </div>
                      <div className="mt-0.5 text-[13px] font-semibold text-muted-2">
                        {t("orderMeta", { date: o.date, count: o.itemCount })}
                      </div>
                    </div>
                    <Badge variant={o.status === "shipping" ? "vn" : "safe"} size="lg">
                      {o.status === "shipping" ? t("statusShipping") : t("statusDelivered")}
                    </Badge>
                  </div>
                  <div className="mb-3.5 flex flex-wrap gap-2">
                    {Array.from({ length: o.thumbCount }).map((_, i) => (
                      <PlaceholderImage
                        key={i}
                        label="Ảnh"
                        radius="md"
                        className="h-[60px] w-[60px]"
                      />
                    ))}
                  </div>
                  <div className="flex flex-wrap items-center justify-between gap-3.5">
                    <Price amount={o.total} />
                    <div className="flex flex-wrap gap-2">
                      <LinkButton href="/product" variant="soft" size="sm">
                        {t("viewDetail")}
                      </LinkButton>
                      <LinkButton href="/cart" variant="primary" size="sm">
                        {t("buyAgain")}
                      </LinkButton>
                    </div>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}

        {tab === "address" && (
          <div className="rounded-lg bg-white p-[clamp(20px,2.5vw,30px)] shadow-md">
            <div className="mb-5 flex flex-wrap items-center justify-between gap-4">
              <h2 className="text-[23px] font-bold text-ink">{t("addressTitle")}</h2>
              <Button variant="dashed" size="sm">
                {t("addAddress")}
              </Button>
            </div>
            <div className="grid grid-cols-[repeat(auto-fit,minmax(260px,1fr))] gap-4">
              {ADDRESSES.map((a) => (
                <div
                  key={a.title}
                  className={`rounded-[22px] border-2 p-5 ${a.isDefault ? "border-coral bg-cream" : "border-border bg-white"}`}
                >
                  <div className="mb-2.5 flex flex-wrap items-center gap-2.5">
                    <span className="text-[15.5px] font-bold text-ink">{a.title}</span>
                    {a.isDefault && <Badge variant="safe">{t("defaultAddress")}</Badge>}
                  </div>
                  <div className="text-pretty text-[14.5px] leading-[1.7] font-semibold text-muted">
                    {a.phone}
                    <br />
                    {a.address}
                  </div>
                  <div className="mt-3.5 flex gap-4 text-sm font-bold">
                    <Link href="/account">{t("editAction")}</Link>
                    <Link href="/account" className="text-muted-4">
                      {t("deleteAction")}
                    </Link>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}

        {tab === "wishlist" && (
          <div className="rounded-lg bg-white p-[clamp(20px,2.5vw,30px)] shadow-md">
            <h2 className="mb-5 text-[23px] font-bold text-ink">{t("wishlistTitle")}</h2>
            <div className="grid grid-cols-[repeat(auto-fill,minmax(210px,1fr))] gap-4">
              {WISHLIST.map((w) => (
                <Link
                  key={w.name}
                  href="/product"
                  className="flex flex-col overflow-hidden rounded-[22px] bg-cream text-ink"
                >
                  <PlaceholderImage label="Ảnh sản phẩm" className="h-40 w-full rounded-none" />
                  <div className="flex flex-1 flex-col gap-1.5 p-4">
                    <div className="text-[14.5px] leading-[1.4] font-bold">{w.name}</div>
                    <div className="mt-auto">
                      <Price amount={w.price} size="sm" />
                    </div>
                  </div>
                </Link>
              ))}
            </div>
          </div>
        )}

        {tab === "voucher" && (
          <div className="rounded-lg bg-white p-[clamp(20px,2.5vw,30px)] shadow-md">
            <h2 className="mb-5 text-[23px] font-bold text-ink">{t("voucherTitle")}</h2>
            <div className="grid grid-cols-[repeat(auto-fit,minmax(260px,1fr))] gap-4">
              {VOUCHERS.map((v) => (
                <div key={v.code} className={`flex items-center gap-4 rounded-[22px] p-5 ${v.bg}`}>
                  <div
                    className={`shrink-0 font-heading text-2xl leading-none font-bold ${v.codeColor}`}
                  >
                    {v.code}
                  </div>
                  <div className="border-l-2 border-dashed border-white/70 pl-4">
                    <div className="text-[14.5px] font-bold text-ink">{v.title}</div>
                    <div className="mt-1 text-[13px] font-semibold text-muted">{v.subtitle}</div>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
