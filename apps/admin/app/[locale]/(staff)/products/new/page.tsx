"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";
import { useRouter } from "@/i18n/navigation";
import { api } from "@/lib/api";
import type { Product } from "@/lib/catalog";
import { Btn, Card, ErrorText, Field, useAction } from "@/components/ui";
import { FieldsForm } from "@/components/product/FieldsForm";
import type { CreateProductRequestJson } from "@/lib/gen/catalog/v1/admin_pb";

type Axis = { en: string; vi: string; values: string };

/** "en | vi" per line → a value's labels (vi optional). */
function values(text: string) {
  return text
    .split("\n")
    .filter((l) => l.trim())
    .map((l) => {
      const [en, vi] = l.split("|").map((s) => s.trim());
      return { labels: { en, ...(vi ? { vi } : {}) } };
    });
}

export default function NewProductPage() {
  const t = useTranslations("product");
  const router = useRouter();
  const act = useAction();
  const [axes, setAxes] = useState<Axis[]>([]);
  const [defaults, setDefaults] = useState({ priceVnd: 0, weightGrams: 0, skuCodePrefix: "" });
  const setAxis = (i: number, patch: Partial<Axis>) =>
    setAxes((a) => a.map((x, j) => (j === i ? { ...x, ...patch } : x)));

  return (
    <div>
      <h1>{t("newTitle")}</h1>
      <ErrorText error={act.error} />
      <Card>
        <FieldsForm
          busy={act.busy}
          onSubmit={(b) =>
            act.run(async () => {
              const p = await api<Product>("POST", "catalog/products", {
                ...b,
                options: axes.map((a) => ({
                  names: { en: a.en, ...(a.vi ? { vi: a.vi } : {}) },
                  values: values(a.values),
                })),
                skuDefaults: { ...defaults, priceVnd: String(defaults.priceVnd) },
              } satisfies CreateProductRequestJson);
              router.replace(`/products/${p.id}`);
            })
          }
        >
          <fieldset className="flex flex-col gap-3 rounded-sm border border-border-2 p-3">
            <legend className="px-1 text-sm font-bold">{t("axes")}</legend>
            <p className="text-sm text-muted">{t("axesHint")}</p>
            {axes.map((a, i) => (
              <div key={i} className="grid gap-2 md:grid-cols-[1fr_1fr_2fr_auto]">
                <Field label={t("axisNameEn")}>
                  <input
                    value={a.en}
                    onChange={(e) => setAxis(i, { en: e.target.value })}
                    required
                  />
                </Field>
                <Field label={t("axisNameVi")}>
                  <input value={a.vi} onChange={(e) => setAxis(i, { vi: e.target.value })} />
                </Field>
                <Field label={t("axisValues")}>
                  <textarea
                    rows={3}
                    value={a.values}
                    placeholder={"Small | Nhỏ\nLarge | Lớn"}
                    onChange={(e) => setAxis(i, { values: e.target.value })}
                    required
                  />
                </Field>
                <Btn
                  kind="danger"
                  className="self-end"
                  onClick={() => setAxes(axes.filter((_, j) => j !== i))}
                >
                  {t("remove")}
                </Btn>
              </div>
            ))}
            {axes.length < 3 && (
              <div>
                <Btn onClick={() => setAxes([...axes, { en: "", vi: "", values: "" }])}>
                  {t("addAxis")}
                </Btn>
              </div>
            )}
          </fieldset>
          <fieldset className="grid gap-3 rounded-sm border border-border-2 p-3 md:grid-cols-3">
            <legend className="px-1 text-sm font-bold">{t("skuDefaults")}</legend>
            <Field label={t("price")}>
              <input
                type="number"
                min={0}
                value={defaults.priceVnd}
                onChange={(e) => setDefaults({ ...defaults, priceVnd: Number(e.target.value) })}
                required
              />
            </Field>
            <Field label={t("weight")}>
              <input
                type="number"
                min={0}
                value={defaults.weightGrams}
                onChange={(e) => setDefaults({ ...defaults, weightGrams: Number(e.target.value) })}
                required
              />
            </Field>
            <Field label={t("skuCodePrefix")}>
              <input
                value={defaults.skuCodePrefix}
                pattern="[A-Za-z0-9-]{1,24}"
                onChange={(e) => setDefaults({ ...defaults, skuCodePrefix: e.target.value })}
                required
              />
            </Field>
          </fieldset>
        </FieldsForm>
      </Card>
    </div>
  );
}
