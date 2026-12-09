"use client";

import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { api } from "@/lib/api";
import { productPath, type Product, type Sku } from "@/lib/catalog";
import { vnd } from "@/lib/format";
import { Btn, Card, ErrorText, Field, useAction } from "@/components/ui";
import { FieldsForm } from "@/components/product/FieldsForm";
import { ProductTabs, useProduct } from "@/components/product/ProductTabs";
import type { ProductWrite } from "@/lib/wire";

const NEXT_STATUS: Record<string, string[]> = {
  DRAFT: ["ACTIVE"],
  ACTIVE: ["ARCHIVED", "DRAFT"],
  ARCHIVED: ["DRAFT"],
};

export default function ProductPage() {
  const t = useTranslations("product");
  const locale = useLocale();
  const p = useProduct();
  const act = useAction();
  const product = p.data;
  const statusName = (s: string) => t(`status_${s}` as "status_DRAFT");

  /** Every write names the version it read and answers the product with the new one. */
  const write = (method: "POST" | "PATCH", rest: string, body: ProductWrite) =>
    act.run(async () => {
      if (!product) return;
      p.setData(
        await api<Product>(method, productPath(product.id, rest), {
          ...body,
          version: product.version,
        }),
      );
    });

  return (
    <div>
      <ProductTabs product={product} />
      <ErrorText error={p.error || act.error} onReload={p.reload} />
      {product && (
        <>
          <Card title={t("status")}>
            <div className="flex items-center gap-3">
              <strong>{statusName(product.status)}</strong>
              {NEXT_STATUS[product.status]?.map((s) => (
                <Btn
                  key={s}
                  disabled={act.busy}
                  onClick={() =>
                    // Taking a live product off sale hides it from shoppers at once.
                    (product.status !== "ACTIVE" ||
                      confirm(t("confirmStatus", { status: statusName(s) }))) &&
                    write("POST", "/status", { status: s })
                  }
                >
                  {t("moveTo", { status: statusName(s) })}
                </Btn>
              ))}
              <span className="text-sm text-muted">
                {t("listingPrice")}: {vnd(product.listingPriceVnd, locale)}
              </span>
            </div>
          </Card>
          <Card title={t("details")}>
            <FieldsForm
              key={product.version}
              product={product}
              busy={act.busy}
              onSubmit={(b) => write("PATCH", "", b)}
            />
            {product.slugHistory.length > 0 && (
              <p className="mt-3 text-xs text-muted">
                {t("oldSlugs")}:{" "}
                {product.slugHistory.map((s) => `${s.locale}/${s.slug}`).join(", ")}
              </p>
            )}
          </Card>
          <Card title={t("axes")}>
            {product.options.length === 0 && <p className="text-sm text-muted">{t("noAxes")}</p>}
            {product.options.map((o) => (
              <AxisRow
                key={`${o.id}-${product.version}`}
                name={o.names[locale] || o.names.en}
                values={o.values.map((v) => v.labels[locale] || v.labels.en)}
                busy={act.busy}
                onAdd={(labels) => write("POST", `/options/${o.id}/values`, { labels })}
              />
            ))}
          </Card>
          <Card title={t("skus")}>
            <table>
              <thead>
                <tr>
                  <th>{t("skuCode")}</th>
                  <th>{t("variant")}</th>
                  <th>{t("barcode")}</th>
                  <th>{t("price")}</th>
                  <th>{t("compareAt")}</th>
                  <th>{t("weight")}</th>
                  <th>{t("sortOrder")}</th>
                  <th>{t("active")}</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {product.skus.map((s) => (
                  <SkuRow
                    key={`${s.id}-${product.version}`}
                    sku={s}
                    busy={act.busy}
                    onSave={(b) => write("PATCH", `/skus/${s.id}`, b)}
                  />
                ))}
              </tbody>
            </table>
            <p className="mt-2 text-xs text-muted">{t("priceElsewhere")}</p>
          </Card>
          {product.options.length > 0 && (
            <AddSku
              key={product.version}
              product={product}
              busy={act.busy}
              onAdd={(b) => write("POST", "/skus", b)}
            />
          )}
        </>
      )}
    </div>
  );
}

function AxisRow({
  name,
  values,
  busy,
  onAdd,
}: {
  name: string;
  values: string[];
  busy: boolean;
  onAdd: (labels: Record<string, string>) => void;
}) {
  const t = useTranslations("product");
  const [en, setEn] = useState("");
  const [vi, setVi] = useState("");
  return (
    <form
      className="mb-3 flex flex-wrap items-end gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        onAdd({ en: en.trim(), ...(vi.trim() ? { vi: vi.trim() } : {}) });
      }}
    >
      <div className="w-64 text-sm">
        <strong>{name}</strong>: {values.join(", ")}
      </div>
      <Field label={t("valueEn")}>
        <input value={en} onChange={(e) => setEn(e.target.value)} required />
      </Field>
      <Field label={t("valueVi")}>
        <input value={vi} onChange={(e) => setVi(e.target.value)} />
      </Field>
      <Btn type="submit" disabled={busy}>
        {t("addValue")}
      </Btn>
    </form>
  );
}

function SkuRow({
  sku,
  busy,
  onSave,
}: {
  sku: Sku;
  busy: boolean;
  onSave: (b: Record<string, unknown>) => void;
}) {
  const t = useTranslations("product");
  const locale = useLocale();
  const [s, setS] = useState({
    skuCode: sku.skuCode,
    barcode: sku.barcode,
    compareAtPriceVnd: Number(sku.compareAtPriceVnd),
    weightGrams: sku.weightGrams,
    sortOrder: sku.sortOrder,
    isActive: sku.isActive,
  });
  return (
    <tr>
      <td>
        <input
          value={s.skuCode}
          onChange={(e) => setS({ ...s, skuCode: e.target.value })}
          className="w-36"
        />
      </td>
      <td className="text-sm">
        {sku.isBundle ? t("combo") : sku.variantLabels[locale] || sku.variantLabels.en || "—"}
      </td>
      <td>
        <input
          value={s.barcode}
          onChange={(e) => setS({ ...s, barcode: e.target.value })}
          className="w-36"
        />
      </td>
      <td className="text-sm">{vnd(sku.priceVnd, locale)}</td>
      <td>
        <input
          type="number"
          min={0}
          value={s.compareAtPriceVnd}
          onChange={(e) => setS({ ...s, compareAtPriceVnd: Number(e.target.value) })}
          className="w-28"
        />
      </td>
      <td>
        <input
          type="number"
          min={0}
          value={s.weightGrams}
          onChange={(e) => setS({ ...s, weightGrams: Number(e.target.value) })}
          className="w-20"
        />
      </td>
      <td>
        <input
          type="number"
          value={s.sortOrder}
          onChange={(e) => setS({ ...s, sortOrder: Number(e.target.value) })}
          className="w-16"
        />
      </td>
      <td>
        <input
          type="checkbox"
          checked={s.isActive}
          onChange={(e) => setS({ ...s, isActive: e.target.checked })}
        />
      </td>
      <td>
        <Btn disabled={busy} onClick={() => onSave(s)}>
          {t("save")}
        </Btn>
      </td>
    </tr>
  );
}

function AddSku({
  product,
  busy,
  onAdd,
}: {
  product: Product;
  busy: boolean;
  onAdd: (b: Record<string, unknown>) => void;
}) {
  const t = useTranslations("product");
  const locale = useLocale();
  const [valueIds, setValueIds] = useState(product.options.map((o) => o.values[0]?.id ?? ""));
  const [s, setS] = useState({
    skuCode: "",
    barcode: "",
    priceVnd: 0,
    compareAtPriceVnd: 0,
    weightGrams: 0,
  });
  return (
    <Card title={t("addSku")}>
      <form
        className="flex flex-wrap items-end gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          onAdd({ ...s, valueIds });
        }}
      >
        {product.options.map((o, i) => (
          <Field key={o.id} label={o.names[locale] || o.names.en}>
            <select
              value={valueIds[i]}
              onChange={(e) => setValueIds(valueIds.map((v, j) => (j === i ? e.target.value : v)))}
            >
              {o.values.map((v) => (
                <option key={v.id} value={v.id}>
                  {v.labels[locale] || v.labels.en}
                </option>
              ))}
            </select>
          </Field>
        ))}
        <Field label={t("skuCode")}>
          <input
            value={s.skuCode}
            onChange={(e) => setS({ ...s, skuCode: e.target.value })}
            required
          />
        </Field>
        <Field label={t("barcode")}>
          <input value={s.barcode} onChange={(e) => setS({ ...s, barcode: e.target.value })} />
        </Field>
        {(["priceVnd", "compareAtPriceVnd", "weightGrams"] as const).map((k) => (
          <Field key={k} label={t(k)}>
            <input
              type="number"
              min={0}
              value={s[k]}
              onChange={(e) => setS({ ...s, [k]: Number(e.target.value) })}
              className="w-32"
            />
          </Field>
        ))}
        <Btn kind="primary" type="submit" disabled={busy}>
          {t("addSku")}
        </Btn>
      </form>
    </Card>
  );
}
