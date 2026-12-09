"use client";

import { Suspense, useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useSearchParams } from "next/navigation";
import { Link, useRouter } from "@/i18n/navigation";
import { api } from "@/lib/api";
import { productPath, type ProductRow } from "@/lib/catalog";
import { download, toCsv, vnd, when } from "@/lib/format";
import { Btn, Card, ErrorText, Field, useAction, useLoad } from "@/components/ui";
import { categoryLabel, useTaxonomy } from "@/components/product/useTaxonomy";
import type { SetProductStatusRequestJson } from "@/lib/gen/catalog/v1/admin_pb";

type Page = { products: ProductRow[]; nextPageToken: string };
const ALL = ["DRAFT", "ACTIVE", "ARCHIVED"];

// The filters live in the URL, so Back from a product returns to the same list.
function Products() {
  const t = useTranslations("products");
  const tp = useTranslations("product");
  const locale = useLocale();
  const router = useRouter();
  const params = useSearchParams();
  const { brands, categories } = useTaxonomy();
  // status: "" is draft and live, "ALL" every status, else one. The others are "" when off.
  const f = Object.fromEntries(
    ["q", "status", "brandId", "categoryId", "outOfStock"].map((k) => [k, params.get(k) ?? ""]),
  );
  const [draft, setDraft] = useState(f.q);
  const [picked, setPicked] = useState<ProductRow[]>([]);
  const act = useAction();

  const url = (from: string) => {
    const p = new URLSearchParams();
    for (const k of ["q", "brandId", "categoryId", "outOfStock"]) if (f[k]) p.set(k, f[k]);
    (f.status === "ALL" ? ALL : f.status ? [f.status] : []).forEach((s) => p.append("status", s));
    if (from) p.set("pageToken", from);
    return `catalog/products?${p}`;
  };
  const key = JSON.stringify(f);
  const first = useLoad(() => api<Page>("GET", url("")), key);
  // Pages loaded with "load more", valid only for the filters they were loaded with.
  const [more, setMore] = useState<{ key: string; rows: ProductRow[]; next: string } | null>(null);
  const extra = more?.key === key ? more : null;
  const rows = [...(first.data?.products ?? []), ...(extra?.rows ?? [])];
  const next = extra ? extra.next : (first.data?.nextPageToken ?? "");

  const go = (patch: Record<string, string>) => {
    const p = new URLSearchParams({ ...f, ...patch });
    for (const [k, v] of [...p]) if (!v) p.delete(k);
    setPicked([]);
    router.replace(`/products?${p}`);
  };
  const loadMore = () =>
    act.run(async () => {
      const r = await api<Page>("GET", url(next));
      setMore({ key, rows: [...(extra?.rows ?? []), ...r.products], next: r.nextPageToken });
    });
  // Every page of the current filters, not just the ones on screen.
  const exportCsv = () =>
    act.run(async () => {
      const all: ProductRow[] = [];
      let from = "";
      do {
        const r = await api<Page>("GET", url(from));
        all.push(...r.products);
        from = r.nextPageToken;
      } while (from);
      download(
        "products.csv",
        toCsv([
          [
            "id",
            "name",
            "status",
            "sellingPriceVnd",
            "activeSkus",
            "totalSkus",
            "available",
            "outOfStockSkus",
            "updatedAt",
          ],
          ...all.map((r) =>
            [
              r.id,
              r.name,
              r.status,
              r.sellingPriceVnd,
              r.activeSkus,
              r.totalSkus,
              r.available,
              r.outOfStockSkus,
              r.updatedAt,
            ].map(String),
          ),
        ]),
      );
    });
  // One audited write per product, each with the version the list read; the first refusal stops the rest.
  const archive = () =>
    confirm(t("confirmArchive", { count: picked.length })) &&
    act.run(async () => {
      try {
        for (const r of picked) {
          await api("POST", productPath(r.id, "/status"), {
            status: "ARCHIVED",
            version: r.version,
          } satisfies SetProductStatusRequestJson);
        }
      } finally {
        setPicked([]);
        setMore(null);
        first.reload();
      }
    });

  return (
    <div>
      <div className="flex items-center justify-between gap-3">
        <h1>{t("title")}</h1>
        {/* A link styled as Btn: a <button> inside a <Link> would nest interactive elements. */}
        <Link
          href="/products/new"
          className="rounded-pill bg-coral px-3 py-1 text-sm font-semibold text-white hover:bg-coral-dark hover:text-white"
        >
          {t("new")}
        </Link>
      </div>
      <Card>
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            go({ q: draft.trim() });
          }}
        >
          <Field label={t("search")}>
            <input value={draft} onChange={(e) => setDraft(e.target.value)} className="w-96" />
          </Field>
          <Btn type="submit">{t("find")}</Btn>
          {f.q && (
            <Btn
              onClick={() => {
                setDraft("");
                go({ q: "" });
              }}
            >
              {t("clear")}
            </Btn>
          )}
          <Field label={t("statusFilter")}>
            <select value={f.status} onChange={(e) => go({ status: e.target.value })}>
              <option value="">{t("statusDefault")}</option>
              {ALL.map((s) => (
                <option key={s} value={s}>
                  {tp(`status_${s}` as "status_DRAFT")}
                </option>
              ))}
              <option value="ALL">{t("statusAll")}</option>
            </select>
          </Field>
          <Field label={t("brand")}>
            <select value={f.brandId} onChange={(e) => go({ brandId: e.target.value })}>
              <option value="">{t("anyBrand")}</option>
              {brands.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
            </select>
          </Field>
          <Field label={t("category")}>
            <select value={f.categoryId} onChange={(e) => go({ categoryId: e.target.value })}>
              <option value="">{t("anyCategory")}</option>
              {categories.map((c) => (
                <option key={c.id} value={c.id}>
                  {categoryLabel(c)}
                </option>
              ))}
            </select>
          </Field>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={f.outOfStock === "true"}
              onChange={(e) => go({ outOfStock: e.target.checked ? "true" : "" })}
            />
            {t("outOfStockOnly")}
          </label>
        </form>
      </Card>
      <ErrorText error={first.error || act.error} onReload={first.reload} />
      <Card>
        <div className="mb-2 flex items-center gap-3">
          {first.data && (
            <p className="text-sm text-muted">
              {t(next ? "resultsMore" : "results", { count: rows.length })}
            </p>
          )}
          <Btn className="ml-auto" disabled={act.busy} onClick={exportCsv}>
            {t("export")}
          </Btn>
          {picked.length > 0 && (
            <Btn kind="danger" disabled={act.busy} onClick={archive}>
              {t("archiveSelected", { count: picked.length })}
            </Btn>
          )}
        </div>
        <table>
          <thead>
            <tr>
              <th />
              <th>{t("name")}</th>
              <th>{tp("status")}</th>
              <th>{t("price")}</th>
              <th>{t("skus")}</th>
              <th>{t("stock")}</th>
              <th>{t("updated")}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.id}>
                <td>
                  {r.status === "ACTIVE" && (
                    <input
                      type="checkbox"
                      aria-label={r.name}
                      checked={picked.some((p) => p.id === r.id)}
                      onChange={(e) =>
                        setPicked(
                          e.target.checked ? [...picked, r] : picked.filter((p) => p.id !== r.id),
                        )
                      }
                    />
                  )}
                </td>
                <td>
                  <Link href={`/products/${r.id}`}>{r.name || r.id}</Link>
                  {r.matchedSkuCode && (
                    <div className="text-xs text-muted">
                      {t("matched")}: <span className="font-mono">{r.matchedSkuCode}</span>
                    </div>
                  )}
                </td>
                <td>{tp(`status_${r.status}` as "status_DRAFT")}</td>
                <td>
                  {r.sellingPriceVnd === "0" ? "—" : vnd(r.sellingPriceVnd, locale)}
                  {r.onSchedule && <strong className="ml-1 text-xs">{t("onSchedule")}</strong>}
                </td>
                <td>
                  {r.activeSkus}/{r.totalSkus}
                </td>
                <td>
                  {r.available}
                  {r.outOfStockSkus > 0 && (
                    <div className="text-xs text-coral-text">
                      {t("outOfStock", { count: r.outOfStockSkus })}
                    </div>
                  )}
                </td>
                <td className="text-sm">{when(r.updatedAt, locale)}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {first.data && rows.length === 0 && <p className="mt-2 text-sm text-muted">{t("none")}</p>}
        {next && (
          <Btn className="mt-3" disabled={act.busy} onClick={loadMore}>
            {t("more")}
          </Btn>
        )}
      </Card>
    </div>
  );
}

export default function ProductsPage() {
  return (
    <Suspense>
      <Products />
    </Suspense>
  );
}
