"use client";

import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { api } from "@/lib/api";
import { newId, toTimestamp, vnd, when } from "@/lib/format";
import type { FlashSale } from "@/lib/promotion";
import { Btn, Card, ErrorText, Field, useAction, useLoad } from "@/components/ui";
import { SkuPicker } from "@/components/product/SkuPicker";
import type { CreateFlashSaleRequestJson } from "@/lib/gen/order/v1/admin_pb";

type Item = { skuId: string; salePriceVnd: number; quota: number; perUserLimit: number };
const emptyItem: Item = { skuId: "", salePriceVnd: 0, quota: 1, perUserLimit: 1 };

export default function FlashSalesPage() {
  const t = useTranslations("flashSales");
  const locale = useLocale();
  const list = useLoad(() => api<{ sales: FlashSale[] }>("GET", "promotions/flash-sales"), "sales");
  const act = useAction();
  const [id, setId] = useState(newId);
  const [s, setS] = useState({ name: "", startsAt: "", endsAt: "" });
  const [items, setItems] = useState<Item[]>([{ ...emptyItem }]);
  const setItem = (i: number, patch: Partial<Item>) =>
    setItems(items.map((x, j) => (j === i ? { ...x, ...patch } : x)));

  const create = () =>
    act.run(async () => {
      await api("POST", "promotions/flash-sales", {
        id,
        name: s.name,
        startsAt: toTimestamp(s.startsAt),
        endsAt: toTimestamp(s.endsAt),
        items: items.map((x) => ({
          ...x,
          skuId: x.skuId.trim(),
          salePriceVnd: String(x.salePriceVnd),
        })),
      } satisfies CreateFlashSaleRequestJson);
      setId(newId());
      setS({ name: "", startsAt: "", endsAt: "" });
      setItems([{ ...emptyItem }]);
      list.reload();
    });
  const end = (sale: FlashSale) =>
    confirm(t("confirmEnd", { name: sale.name })) &&
    act.run(async () => {
      await api("POST", `promotions/flash-sales/${sale.id}/end`, {});
      list.reload();
    });

  return (
    <div>
      <h1>{t("title")}</h1>
      <ErrorText error={list.error || act.error} />
      <Card>
        <table>
          <thead>
            <tr>
              <th>{t("name")}</th>
              <th>{t("period")}</th>
              <th>{t("items")}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list.data?.sales.map((sale) => (
              <tr key={sale.id}>
                <td>{sale.name}</td>
                <td className="text-sm">
                  {when(sale.startsAt, locale)} → {when(sale.endsAt, locale)}
                  {sale.ended && <strong className="ml-2">{t("ended")}</strong>}
                </td>
                <td className="text-xs">
                  {sale.items.map((it) => (
                    <div key={it.skuId}>
                      <span className="font-mono">{it.skuId}</span> · {vnd(it.salePriceVnd, locale)}{" "}
                      · {t("soldOf", { sold: it.sold, quota: it.quota })}
                    </div>
                  ))}
                </td>
                <td>
                  {!sale.ended && (
                    <Btn kind="danger" disabled={act.busy} onClick={() => end(sale)}>
                      {t("end")}
                    </Btn>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </Card>
      <Card title={t("newTitle")}>
        <form
          className="flex flex-col gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            create();
          }}
        >
          <div className="flex flex-wrap gap-3">
            <Field label={t("name")}>
              <input
                value={s.name}
                onChange={(e) => setS({ ...s, name: e.target.value })}
                required
                maxLength={200}
              />
            </Field>
            <Field label={t("startsAt")}>
              <input
                type="datetime-local"
                value={s.startsAt}
                onChange={(e) => setS({ ...s, startsAt: e.target.value })}
                required
              />
            </Field>
            <Field label={t("endsAt")}>
              <input
                type="datetime-local"
                value={s.endsAt}
                onChange={(e) => setS({ ...s, endsAt: e.target.value })}
                required
              />
            </Field>
          </div>
          {items.map((x, i) => (
            <div key={i} className="flex flex-wrap items-end gap-3">
              <Field label={t("skuId")}>
                <SkuPicker onChange={(skuId) => setItem(i, { skuId })} />
              </Field>
              {(["salePriceVnd", "quota", "perUserLimit"] as const).map((k) => (
                <Field key={k} label={t(k)}>
                  <input
                    type="number"
                    min={1}
                    value={x[k]}
                    onChange={(e) => setItem(i, { [k]: Number(e.target.value) })}
                    className="w-32"
                  />
                </Field>
              ))}
              {items.length > 1 && (
                <Btn kind="danger" onClick={() => setItems(items.filter((_, j) => j !== i))}>
                  {t("remove")}
                </Btn>
              )}
            </div>
          ))}
          <p className="text-xs text-muted">{t("hint")}</p>
          <div className="flex gap-3">
            {items.length < 50 && (
              <Btn onClick={() => setItems([...items, { ...emptyItem }])}>{t("addItem")}</Btn>
            )}
            <Btn kind="primary" type="submit" disabled={act.busy}>
              {t("create")}
            </Btn>
          </div>
        </form>
      </Card>
    </div>
  );
}
