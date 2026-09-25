"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import { Link } from "@/i18n/navigation";
import type { AgeRange, Product } from "@/types/product";
import { Card } from "@/components/ui/Card";
import { PillButton } from "@/components/ui/PillButton";
import { ProductGrid } from "@/components/product/ProductGrid";
import { FilterCheckbox } from "./FilterCheckbox";

const AGE_OPTIONS: { value: AgeRange; labelKey: string; count: number }[] = [
  { value: "0-6", labelKey: "age0to6", count: 186 },
  { value: "6-12", labelKey: "age6to12", count: 164 },
  { value: "1-3", labelKey: "age1to3", count: 221 },
  { value: "3-6", labelKey: "age3to6", count: 157 },
  { value: "bau", labelKey: "ageBau", count: 88 },
];

/** Category names are domain taxonomy data (would come from `services/catalog`), not UI copy — left untranslated, same rule as `CategoryGrid`'s `CATEGORIES`. */
const CATEGORY_OPTIONS = [
  { value: "sua", label: "Sữa & dinh dưỡng", count: 148 },
  { value: "ta", label: "Tã & vệ sinh", count: 96 },
  { value: "dochoi", label: "Đồ chơi", count: 132 },
  { value: "quanao", label: "Quần áo", count: 210 },
  { value: "andam", label: "Ăn dặm", count: 74 },
];

type PriceBand = "g1" | "g2" | "g3" | "g4";
const PRICE_OPTIONS: { value: PriceBand; labelKey: string; count: number }[] = [
  { value: "g1", labelKey: "priceUnder200", count: 143 },
  { value: "g2", labelKey: "price200to500", count: 268 },
  { value: "g3", labelKey: "price500to1m", count: 197 },
  { value: "g4", labelKey: "priceOver1m", count: 120 },
];

type Cert = "organic" | "vnclc" | "bpafree";
const CERT_OPTIONS: { value: Cert; labelKey: string; count: number }[] = [
  { value: "organic", labelKey: "certOrganic", count: 64 },
  { value: "vnclc", labelKey: "certVietnamQuality", count: 231 },
  { value: "bpafree", labelKey: "certBpaFree", count: 118 },
];

const SORT_OPTIONS = [
  { value: "hot", labelKey: "sortHot" },
  { value: "thap", labelKey: "sortPriceAsc" },
  { value: "cao", labelKey: "sortPriceDesc" },
] as const;
type Sort = (typeof SORT_OPTIONS)[number]["value"];

function priceBand(price: number): PriceBand {
  if (price < 200000) return "g1";
  if (price < 500000) return "g2";
  if (price <= 1000000) return "g3";
  return "g4";
}

/** Generic toggle for a `string[]` selection state — same shape for all 4 filter groups. */
function useToggle(initial: string[] = []) {
  const [selected, setSelected] = useState<string[]>(initial);
  function toggle(value: string) {
    setSelected((prev) =>
      prev.includes(value) ? prev.filter((v) => v !== value) : [...prev, value],
    );
  }
  return [selected, toggle] as const;
}

export function CatalogBrowser({ products }: { products: Product[] }) {
  const [ageSel, toggleAge] = useToggle();
  const [catSel, toggleCat] = useToggle();
  const [priceSel, togglePrice] = useToggle();
  const [certSel, toggleCert] = useToggle();
  const [sort, setSort] = useState<Sort>("hot");
  const t = useTranslations("CatalogBrowser");

  const filtered = products.filter((p) => {
    const okAge = ageSel.length === 0 || ageSel.some((a) => p.ageRanges.includes(a as AgeRange));
    const okCat = catSel.length === 0 || catSel.includes(p.categoryId);
    const okPrice = priceSel.length === 0 || priceSel.includes(priceBand(p.price));
    const okCert =
      certSel.length === 0 ||
      certSel.some((c) => {
        if (c === "organic") return p.isOrganic;
        if (c === "vnclc") return p.isVietnamese;
        if (c === "bpafree") return p.isBpaFree;
        return false;
      });
    return okAge && okCat && okPrice && okCert;
  });

  const sorted = [...filtered].sort((a, b) => {
    if (sort === "thap") return a.price - b.price;
    if (sort === "cao") return b.price - a.price;
    return (b.soldCount ?? 0) - (a.soldCount ?? 0);
  });

  return (
    <section className="container-page flex flex-wrap items-start gap-7 pt-8">
      <aside className="flex w-full max-w-[320px] flex-1 basis-[260px] flex-col gap-4.5">
        <Card padded>
          <div className="mb-3.5 font-heading text-[19px] font-bold text-ink">
            {t("ageFilterTitle")}
          </div>
          <div className="flex flex-col gap-3">
            {AGE_OPTIONS.map((opt) => (
              <FilterCheckbox
                key={opt.value}
                label={t(opt.labelKey)}
                count={opt.count}
                checked={ageSel.includes(opt.value)}
                onChange={() => toggleAge(opt.value)}
              />
            ))}
          </div>
        </Card>

        <Card padded>
          <div className="mb-3.5 font-heading text-[19px] font-bold text-ink">
            {t("categoryFilterTitle")}
          </div>
          <div className="flex flex-col gap-3">
            {CATEGORY_OPTIONS.map((opt) => (
              <FilterCheckbox
                key={opt.value}
                label={opt.label}
                count={opt.count}
                checked={catSel.includes(opt.value)}
                onChange={() => toggleCat(opt.value)}
              />
            ))}
          </div>
        </Card>

        <Card padded>
          <div className="mb-3.5 font-heading text-[19px] font-bold text-ink">
            {t("priceFilterTitle")}
          </div>
          <div className="flex flex-col gap-3">
            {PRICE_OPTIONS.map((opt) => (
              <FilterCheckbox
                key={opt.value}
                label={t(opt.labelKey)}
                count={opt.count}
                checked={priceSel.includes(opt.value)}
                onChange={() => togglePrice(opt.value)}
              />
            ))}
          </div>
        </Card>

        <Card padded>
          <div className="mb-3.5 font-heading text-[19px] font-bold text-ink">
            {t("certFilterTitle")}
          </div>
          <div className="flex flex-col gap-3">
            {CERT_OPTIONS.map((opt) => (
              <FilterCheckbox
                key={opt.value}
                label={t(opt.labelKey)}
                count={opt.count}
                checked={certSel.includes(opt.value)}
                onChange={() => toggleCert(opt.value)}
              />
            ))}
          </div>
        </Card>

        <div className="rounded-lg bg-green-bg p-6">
          <div className="mb-2 font-heading text-lg font-bold text-green-dark">
            {t("adviceTitle")}
          </div>
          <p className="mb-3.5 text-sm leading-[1.65] text-green-text">{t("adviceDesc")}</p>
          <Link
            href="/article"
            className="inline-block rounded-pill bg-white px-5 py-2.5 text-sm font-bold text-green-text"
          >
            {t("adviceCta")}
          </Link>
        </div>
      </aside>

      <div className="min-w-[320px] flex-[999_1_560px]">
        <div className="mb-5 flex flex-wrap items-center justify-between gap-4">
          <div className="text-[14.5px] font-semibold text-muted-2">
            {t.rich("resultCount", {
              count: sorted.length,
              strong: (chunks) => <strong className="text-ink">{chunks}</strong>,
            })}
          </div>
          <div className="flex flex-wrap gap-2">
            {SORT_OPTIONS.map((opt) => (
              <PillButton
                key={opt.value}
                active={sort === opt.value}
                onClick={() => setSort(opt.value)}
              >
                {t(opt.labelKey)}
              </PillButton>
            ))}
          </div>
        </div>

        {sorted.length > 0 ? (
          <ProductGrid products={sorted} />
        ) : (
          <p className="font-semibold text-muted-2">{t("noResults")}</p>
        )}

        {/* Decorative — _prototype's pagination had no real logic either (only 12 mock products exist). */}
        <div className="mt-10 flex flex-wrap items-center justify-center gap-2.5">
          {["1", "2", "3", "…", "12"].map((label) => (
            <PillButton key={label} active={label === "1"}>
              {label}
            </PillButton>
          ))}
          <PillButton>{t("nextPage")}</PillButton>
        </div>
      </div>
    </section>
  );
}
