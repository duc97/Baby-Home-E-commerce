"use client";

import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { ApiError, api } from "@/lib/api";
import { productPath, skuLabel, type Product, type Sku } from "@/lib/catalog";
import { toTimestamp, vnd, when } from "@/lib/format";
import { Btn, Card, ErrorText, Field, useAction, useLoad } from "@/components/ui";
import { ProductTabs, useProduct } from "@/components/product/ProductTabs";

type PriceApproval = {
  id: string;
  productId: string;
  skuId: string;
  priceVnd: string;
  requestedBy: string;
  expiresAt: string;
};

export default function PricesPage() {
  const t = useTranslations("prices");
  const locale = useLocale();
  const p = useProduct();
  const act = useAction();
  const approvals = useLoad(
    () => api<{ approvals: PriceApproval[] }>("GET", "catalog/price-approvals"),
    "price-approvals",
  );
  const [requested, setRequested] = useState(false); // the last price change was filed for a second admin
  const product = p.data;
  const waiting = approvals.data?.approvals.filter((a) => a.productId === product?.id) ?? [];
  // A drop of more than half is only filed; the product comes back unchanged with a pendingId.
  const filed = (next: Product) => {
    setRequested(!!next.pendingId);
    approvals.reload();
    p.setData(next);
  };
  const decide = (id: string, action: "approve" | "reject") =>
    act.run(async () => {
      await api("POST", `catalog/price-approvals/${encodeURIComponent(id)}/${action}`);
      setRequested(false);
      approvals.reload();
      p.reload();
    });

  const write = (rest: string, body: Record<string, unknown>) =>
    act.run(async () => {
      if (!product) return;
      p.setData(
        await api<Product>("POST", productPath(product.id, rest), {
          ...body,
          version: product.version,
        }),
      );
      return true;
    });

  /** A rise of more than 50% is refused until it is confirmed: ask, then send it again confirmed. */
  const setPrice = (sku: Sku, priceVnd: number, compareAtPriceVnd: number) =>
    act.run(async () => {
      if (!product) return;
      const path = productPath(product.id, `/skus/${sku.id}/price`);
      const body = { version: product.version, priceVnd, compareAtPriceVnd };
      try {
        filed(await api<Product>("POST", path, body));
      } catch (e) {
        if (!(e instanceof ApiError && e.code === "LARGE_PRICE_CHANGE")) throw e;
        if (
          !confirm(
            t("confirmLarge", { old: vnd(sku.priceVnd, locale), new: vnd(priceVnd, locale) }),
          )
        )
          return;
        filed(await api<Product>("POST", path, { ...body, confirmLargeChange: true }));
      }
    });

  const skus = product?.skus ?? [];
  const skuById = new Map(skus.map((s) => [s.id, s]));

  return (
    <div>
      <ProductTabs product={product} />
      <ErrorText error={p.error || approvals.error || act.error} onReload={p.reload} />
      {requested && <p className="mb-3 text-sm">{t("requested")}</p>}
      {product && (
        <>
          {waiting.length > 0 && (
            <Card title={t("pendingTitle")}>
              <table>
                <tbody>
                  {waiting.map((a) => (
                    <tr key={a.id}>
                      <td>
                        {skuById.get(a.skuId) ? skuLabel(skuById.get(a.skuId)!, locale) : a.skuId}
                      </td>
                      <td>{vnd(a.priceVnd, locale)}</td>
                      <td className="font-mono text-xs text-muted">
                        {t("requestedBy")} {a.requestedBy} · {when(a.expiresAt, locale)}
                      </td>
                      <td>
                        <Btn
                          kind="primary"
                          disabled={act.busy}
                          onClick={() => decide(a.id, "approve")}
                        >
                          {t("approve")}
                        </Btn>{" "}
                        <Btn
                          kind="danger"
                          disabled={act.busy}
                          onClick={() => decide(a.id, "reject")}
                        >
                          {t("reject")}
                        </Btn>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </Card>
          )}
          <Card title={t("regular")}>
            <table>
              <thead>
                <tr>
                  <th>{t("sku")}</th>
                  <th>{t("current")}</th>
                  <th>{t("newPrice")}</th>
                  <th>{t("compareAt")}</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {skus.map((s) => (
                  <PriceRow
                    key={`${s.id}-${product.version}`}
                    sku={s}
                    busy={act.busy}
                    onSet={setPrice}
                  />
                ))}
              </tbody>
            </table>
          </Card>
          <Card title={t("schedules")}>
            {product.schedules.length === 0 && (
              <p className="text-sm text-muted">{t("noSchedules")}</p>
            )}
            <table>
              <tbody>
                {product.schedules.map((s) => (
                  <tr key={s.id}>
                    <td>
                      {skuById.get(s.skuId) ? skuLabel(skuById.get(s.skuId)!, locale) : s.skuId}
                    </td>
                    <td>{vnd(s.priceVnd, locale)}</td>
                    <td>
                      {when(s.startsAt, locale)} → {when(s.endsAt, locale)}
                    </td>
                    <td>{s.source}</td>
                    <td>
                      {s.source === "CAMPAIGN" && (
                        <Btn
                          kind="danger"
                          disabled={act.busy}
                          onClick={() =>
                            confirm(t("confirmEnd")) &&
                            write(`/skus/${s.skuId}/schedules/${s.id}/end`, {})
                          }
                        >
                          {t("end")}
                        </Btn>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            <NewSchedule key={product.version} skus={skus} busy={act.busy} onCreate={write} />
          </Card>
          <NewCombo
            key={product.version}
            skus={skus}
            busy={act.busy}
            onCreate={(b) => write("/bundles", b)}
          />
        </>
      )}
    </div>
  );
}

function PriceRow({
  sku,
  busy,
  onSet,
}: {
  sku: Sku;
  busy: boolean;
  onSet: (sku: Sku, price: number, compareAt: number) => void;
}) {
  const t = useTranslations("prices");
  const locale = useLocale();
  const [price, setPrice] = useState(Number(sku.priceVnd));
  const [compareAt, setCompareAt] = useState(Number(sku.compareAtPriceVnd));
  return (
    <tr>
      <td>{skuLabel(sku, locale)}</td>
      <td>
        {vnd(sku.priceVnd, locale)}
        {Number(sku.compareAtPriceVnd) > 0 && (
          <span className="ml-2 text-xs text-muted line-through">
            {vnd(sku.compareAtPriceVnd, locale)}
          </span>
        )}
      </td>
      <td>
        <input
          type="number"
          min={0}
          value={price}
          onChange={(e) => setPrice(Number(e.target.value))}
          className="w-32"
        />
      </td>
      <td>
        <input
          type="number"
          min={0}
          value={compareAt}
          onChange={(e) => setCompareAt(Number(e.target.value))}
          className="w-32"
        />
      </td>
      <td>
        <Btn disabled={busy} onClick={() => onSet(sku, price, compareAt)}>
          {t("set")}
        </Btn>
      </td>
    </tr>
  );
}

function NewSchedule({
  skus,
  busy,
  onCreate,
}: {
  skus: Sku[];
  busy: boolean;
  onCreate: (rest: string, body: Record<string, unknown>) => void;
}) {
  const t = useTranslations("prices");
  const locale = useLocale();
  const [s, setS] = useState({ skuId: skus[0]?.id ?? "", priceVnd: 0, startsAt: "", endsAt: "" });
  return (
    <form
      className="mt-4 flex flex-wrap items-end gap-3"
      onSubmit={(e) => {
        e.preventDefault();
        onCreate(`/skus/${s.skuId}/schedules`, {
          priceVnd: s.priceVnd,
          startsAt: toTimestamp(s.startsAt),
          endsAt: toTimestamp(s.endsAt),
        });
      }}
    >
      <Field label={t("sku")}>
        <select value={s.skuId} onChange={(e) => setS({ ...s, skuId: e.target.value })}>
          {skus.map((k) => (
            <option key={k.id} value={k.id}>
              {skuLabel(k, locale)}
            </option>
          ))}
        </select>
      </Field>
      <Field label={t("campaignPrice")}>
        <input
          type="number"
          min={0}
          value={s.priceVnd}
          onChange={(e) => setS({ ...s, priceVnd: Number(e.target.value) })}
          required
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
      <Btn kind="primary" type="submit" disabled={busy}>
        {t("addSchedule")}
      </Btn>
    </form>
  );
}

function NewCombo({
  skus,
  busy,
  onCreate,
}: {
  skus: Sku[];
  busy: boolean;
  onCreate: (b: Record<string, unknown>) => void;
}) {
  const t = useTranslations("prices");
  const locale = useLocale();
  const [s, setS] = useState({ skuCode: "", priceVnd: 0, compareAtPriceVnd: 0, weightGrams: 0 });
  const [parts, setParts] = useState([
    { skuId: "", qty: 1 },
    { skuId: "", qty: 1 },
  ]);
  const setPart = (i: number, patch: Partial<(typeof parts)[number]>) =>
    setParts(parts.map((x, j) => (j === i ? { ...x, ...patch } : x)));
  return (
    <Card title={t("combo")}>
      <p className="mb-2 text-sm text-muted">{t("comboHint")}</p>
      <datalist id="own-skus">
        {skus
          .filter((k) => !k.isBundle)
          .map((k) => (
            <option key={k.id} value={k.id}>
              {skuLabel(k, locale)}
            </option>
          ))}
      </datalist>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          onCreate({ ...s, components: parts.map((x) => ({ skuId: x.skuId.trim(), qty: x.qty })) });
        }}
      >
        <div className="flex flex-wrap gap-3">
          <Field label={t("skuCode")}>
            <input
              value={s.skuCode}
              onChange={(e) => setS({ ...s, skuCode: e.target.value })}
              required
            />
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
        </div>
        {parts.map((x, i) => (
          <div key={i} className="flex flex-wrap items-end gap-3">
            <Field label={t("componentSku")}>
              <input
                list="own-skus"
                value={x.skuId}
                onChange={(e) => setPart(i, { skuId: e.target.value })}
                className="w-96 font-mono"
                required
              />
            </Field>
            <Field label={t("qty")}>
              <input
                type="number"
                min={1}
                value={x.qty}
                onChange={(e) => setPart(i, { qty: Number(e.target.value) })}
                className="w-20"
              />
            </Field>
            {parts.length > 2 && (
              <Btn kind="danger" onClick={() => setParts(parts.filter((_, j) => j !== i))}>
                {t("remove")}
              </Btn>
            )}
          </div>
        ))}
        <div className="flex gap-3">
          {parts.length < 10 && (
            <Btn onClick={() => setParts([...parts, { skuId: "", qty: 1 }])}>
              {t("addComponent")}
            </Btn>
          )}
          <Btn kind="primary" type="submit" disabled={busy}>
            {t("createCombo")}
          </Btn>
        </div>
      </form>
    </Card>
  );
}
