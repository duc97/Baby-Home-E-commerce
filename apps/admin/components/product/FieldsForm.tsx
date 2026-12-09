"use client";

import { useState, type ReactNode } from "react";
import { useTranslations } from "next-intl";
import type { Product, Translation } from "@/lib/catalog";
import { Btn, Field } from "@/components/ui";
import { categoryLabel, useTaxonomy } from "@/components/product/useTaxonomy";

const LOCALES = ["vi", "en"] as const;
const AUDIENCES = ["BABY", "MOTHER", "PREGNANCY"];
const FLAGS = ["isVietnamese", "isOrganic", "isBpaFree", "promotionRestricted"] as const;

type State = {
  brandId: string;
  categoryId: string;
  audience: string;
  ageMinMonths: number;
  ageMaxMonths: number;
  attributes: string;
  tr: Record<(typeof LOCALES)[number], Translation>;
} & Record<(typeof FLAGS)[number], boolean>;

const empty: Translation = { name: "", slug: "", description: "" };

function fromProduct(p?: Product): State {
  return {
    brandId: p?.brandId ?? "",
    categoryId: p?.categoryId ?? "",
    audience: p?.audience ?? "BABY",
    ageMinMonths: p?.ageMinMonths ?? 0,
    ageMaxMonths: p?.ageMaxMonths ?? 32767,
    isVietnamese: p?.isVietnamese ?? false,
    isOrganic: p?.isOrganic ?? false,
    isBpaFree: p?.isBpaFree ?? false,
    promotionRestricted: p?.promotionRestricted ?? false,
    attributes: JSON.stringify(p?.attributes ?? {}, null, 2),
    tr: { vi: { ...empty, ...p?.translations.vi }, en: { ...empty, ...p?.translations.en } },
  };
}

/** The `product` fields and `translations` of a create or update request. */
export type FieldsBody = {
  product: Record<string, unknown>;
  translations: Record<string, Partial<Translation>>;
};

function toBody(s: State): FieldsBody {
  const { tr, attributes, ...product } = s;
  const translations: FieldsBody["translations"] = {};
  for (const l of LOCALES) {
    // A translation is created only with a name; an empty slug is made from the name (create) or kept (update).
    if (tr[l].name.trim()) {
      translations[l] = {
        name: tr[l].name.trim(),
        description: tr[l].description,
        ...(tr[l].slug.trim() ? { slug: tr[l].slug.trim() } : {}),
      };
    }
  }
  return { product: { ...product, attributes: JSON.parse(attributes || "{}") }, translations };
}

export function FieldsForm({
  product,
  busy,
  onSubmit,
  children,
}: {
  product?: Product;
  busy: boolean;
  onSubmit: (b: FieldsBody) => void;
  children?: ReactNode;
}) {
  const t = useTranslations("product");
  const { brands, categories } = useTaxonomy();
  const [s, setS] = useState(() => fromProduct(product));
  const [badJson, setBadJson] = useState(false);
  const set = (patch: Partial<State>) => setS((o) => ({ ...o, ...patch }));
  const setTr = (l: (typeof LOCALES)[number], patch: Partial<Translation>) =>
    setS((o) => ({ ...o, tr: { ...o.tr, [l]: { ...o.tr[l], ...patch } } }));

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        let body: FieldsBody;
        try {
          body = toBody(s);
        } catch {
          setBadJson(true);
          return;
        }
        setBadJson(false);
        onSubmit(body);
      }}
    >
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3">
        <Field label={t("brandId")}>
          <select value={s.brandId} onChange={(e) => set({ brandId: e.target.value })} required>
            <option value="">{t("choose")}</option>
            {brands.map((b) => (
              <option key={b.id} value={b.id}>
                {b.name}
              </option>
            ))}
          </select>
        </Field>
        <Field label={t("categoryId")}>
          <select
            value={s.categoryId}
            onChange={(e) => set({ categoryId: e.target.value })}
            required
          >
            <option value="">{t("choose")}</option>
            {categories.map((c) => (
              <option key={c.id} value={c.id}>
                {categoryLabel(c)}
              </option>
            ))}
          </select>
        </Field>
        <Field label={t("audience")}>
          <select value={s.audience} onChange={(e) => set({ audience: e.target.value })}>
            {AUDIENCES.map((a) => (
              <option key={a}>{a}</option>
            ))}
          </select>
        </Field>
        <Field label={t("ageMin")}>
          <input
            type="number"
            min={0}
            value={s.ageMinMonths}
            onChange={(e) => set({ ageMinMonths: Number(e.target.value) })}
          />
        </Field>
        <Field label={t("ageMax")}>
          <input
            type="number"
            min={0}
            max={32767}
            value={s.ageMaxMonths}
            onChange={(e) => set({ ageMaxMonths: Number(e.target.value) })}
          />
        </Field>
      </div>
      <div className="flex flex-wrap gap-4 text-sm">
        {FLAGS.map((f) => (
          <label key={f} className="flex items-center gap-1">
            <input
              type="checkbox"
              checked={s[f]}
              onChange={(e) => set({ [f]: e.target.checked })}
            />
            {t(f)}
          </label>
        ))}
      </div>
      <div className="grid gap-4 md:grid-cols-2">
        {LOCALES.map((l) => (
          <fieldset key={l} className="flex flex-col gap-2 rounded-sm border border-border-2 p-3">
            <legend className="px-1 text-sm font-bold">{t(`locale_${l}`)}</legend>
            <Field label={t("name")}>
              <input
                value={s.tr[l].name}
                onChange={(e) => setTr(l, { name: e.target.value })}
                required={l === "en"}
              />
            </Field>
            <Field label={t("slug")}>
              <input
                value={s.tr[l].slug}
                onChange={(e) => setTr(l, { slug: e.target.value })}
                placeholder={t("slugHint")}
              />
            </Field>
            <Field label={t("description")}>
              <textarea
                rows={4}
                value={s.tr[l].description}
                onChange={(e) => setTr(l, { description: e.target.value })}
              />
            </Field>
          </fieldset>
        ))}
      </div>
      <Field label={t("attributes")}>
        <textarea
          rows={4}
          className="font-mono"
          value={s.attributes}
          onChange={(e) => set({ attributes: e.target.value })}
        />
      </Field>
      {badJson && <p className="text-sm text-coral-text">{t("badJson")}</p>}
      {children}
      <div>
        <Btn kind="primary" type="submit" disabled={busy}>
          {product ? t("save") : t("create")}
        </Btn>
      </div>
    </form>
  );
}
