"use client";

import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { api } from "@/lib/api";
import { productPath, skuLabel, type SkuStock } from "@/lib/catalog";
import { newId, when } from "@/lib/format";
import { Btn, Card, ErrorText, Field, useAction, useLoad } from "@/components/ui";
import { ProductTabs, useProduct } from "@/components/product/ProductTabs";
import type {
  AdjustStockRequestJson,
  ReceiveStockRequestJson,
} from "@/lib/gen/catalog/v1/admin_pb";

type Line = { skuId: string; lotCode: string; expiresOn: string; qty: number };

export default function StockPage() {
  const t = useTranslations("stock");
  const locale = useLocale();
  const p = useProduct();
  const stock = useLoad(
    () => api<{ skus: SkuStock[] }>("GET", productPath(p.id, "/inventory")),
    p.id,
  );
  const act = useAction();
  // One id per receipt / count, kept across retries so a resent request is a no-op; new after success.
  const [receiptId, setReceiptId] = useState(newId);
  const [adjustmentId, setAdjustmentId] = useState(newId);
  const [note, setNote] = useState("");
  const [countNote, setCountNote] = useState("");
  const [rows, setRows] = useState<Line[]>([]);
  const [counts, setCounts] = useState<Record<string, string>>({});

  const skus = (p.data?.skus ?? []).filter((s) => !s.isBundle);
  const label = (id: string) => {
    const s = p.data?.skus.find((k) => k.id === id);
    return s ? skuLabel(s, locale) : id;
  };
  const addRow = () =>
    setRows([...rows, { skuId: skus[0]?.id ?? "", lotCode: "", expiresOn: "", qty: 1 }]);
  const setRow = (i: number, patch: Partial<Line>) =>
    setRows(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)));

  const receive = () =>
    act.run(async () => {
      await api("POST", "catalog/inventory/receipts", {
        receiptId,
        note,
        lines: rows,
      } satisfies ReceiveStockRequestJson);
      setReceiptId(newId());
      setRows([]);
      setNote("");
      stock.reload();
    });

  const count = () =>
    act.run(async () => {
      const lots = stock.data?.skus.flatMap((s) => s.lots) ?? [];
      const lines = lots
        .filter((l) => counts[l.id]?.trim())
        .map((l) => ({ lotId: l.id, countedQty: Number(counts[l.id]), expectedOnHand: l.onHand }));
      if (lines.length === 0) return;
      await api("POST", "catalog/inventory/adjustments", {
        adjustmentId,
        note: countNote,
        lines,
      } satisfies AdjustStockRequestJson);
      setAdjustmentId(newId());
      setCounts({});
      setCountNote("");
      stock.reload();
    });

  return (
    <div>
      <ProductTabs product={p.data} />
      <ErrorText error={p.error || stock.error || act.error} />
      <Card title={t("onHand")}>
        <p className="mb-2 text-sm text-muted">{t("countHint")}</p>
        <table>
          <thead>
            <tr>
              <th>{t("sku")}</th>
              <th>{t("onHandCol")}</th>
              <th>{t("reserved")}</th>
              <th>{t("lot")}</th>
              <th>{t("expires")}</th>
              <th>{t("lotOnHand")}</th>
              <th>{t("received")}</th>
              <th>{t("counted")}</th>
            </tr>
          </thead>
          <tbody>
            {stock.data?.skus.flatMap((s) =>
              (s.lots.length ? s.lots : [null]).map((l, i) => (
                <tr key={l?.id ?? s.skuId}>
                  <td>{i === 0 && label(s.skuId)}</td>
                  <td>{i === 0 && s.onHand}</td>
                  <td>{i === 0 && s.reserved}</td>
                  <td>{l?.lotCode}</td>
                  <td>{l?.expiresOn || (l && "—")}</td>
                  <td>{l?.onHand}</td>
                  <td>{l && when(l.receivedAt, locale)}</td>
                  <td>
                    {l && (
                      <input
                        type="number"
                        min={0}
                        className="w-24"
                        value={counts[l.id] ?? ""}
                        onChange={(e) => setCounts({ ...counts, [l.id]: e.target.value })}
                      />
                    )}
                  </td>
                </tr>
              )),
            )}
          </tbody>
        </table>
        <div className="mt-3 flex flex-wrap items-end gap-3">
          <Field label={t("note")}>
            <input
              value={countNote}
              onChange={(e) => setCountNote(e.target.value)}
              className="w-80"
            />
          </Field>
          <Btn kind="primary" disabled={act.busy} onClick={count}>
            {t("saveCount")}
          </Btn>
        </div>
      </Card>
      <Card title={t("receipt")}>
        <form
          className="flex flex-col gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            receive();
          }}
        >
          {rows.map((r, i) => (
            <div key={i} className="flex flex-wrap items-end gap-3">
              <Field label={t("sku")}>
                <select value={r.skuId} onChange={(e) => setRow(i, { skuId: e.target.value })}>
                  {skus.map((s) => (
                    <option key={s.id} value={s.id}>
                      {skuLabel(s, locale)}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label={t("lot")}>
                <input
                  value={r.lotCode}
                  onChange={(e) => setRow(i, { lotCode: e.target.value })}
                  required
                />
              </Field>
              <Field label={t("expires")}>
                <input
                  type="date"
                  value={r.expiresOn}
                  onChange={(e) => setRow(i, { expiresOn: e.target.value })}
                />
              </Field>
              <Field label={t("qty")}>
                <input
                  type="number"
                  min={1}
                  max={100000}
                  value={r.qty}
                  onChange={(e) => setRow(i, { qty: Number(e.target.value) })}
                  className="w-24"
                />
              </Field>
              <Btn kind="danger" onClick={() => setRows(rows.filter((_, j) => j !== i))}>
                {t("remove")}
              </Btn>
            </div>
          ))}
          <p className="text-xs text-muted">{t("expiresHint")}</p>
          <Field label={t("note")}>
            <input value={note} onChange={(e) => setNote(e.target.value)} className="w-80" />
          </Field>
          <div className="flex gap-3">
            <Btn onClick={addRow}>{t("addLine")}</Btn>
            <Btn kind="primary" type="submit" disabled={act.busy || rows.length === 0}>
              {t("receive")}
            </Btn>
          </div>
        </form>
      </Card>
    </div>
  );
}
