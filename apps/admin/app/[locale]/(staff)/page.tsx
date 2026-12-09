"use client";

import { useContext } from "react";
import { useTranslations } from "next-intl";
import { Link } from "@/i18n/navigation";
import { api } from "@/lib/api";
import { Card, ErrorText, useLoad } from "@/components/ui";
import { RolesContext } from "@/components/Shell";

const shortcut =
  "rounded-pill border border-border bg-white px-3 py-1 text-sm font-semibold hover:bg-cream";

/** What waits for an ADMIN, each with its count and the page that handles it. */
function Todo() {
  const t = useTranslations("home");
  const staff = useLoad(() => api<unknown[]>("GET", "staff/approvals"), "staff");
  const vouchers = useLoad(
    () => api<{ approvals: unknown[] }>("GET", "promotions/voucher-approvals"),
    "vouchers",
  );
  const stock = useLoad(
    () =>
      api<{ products: unknown[]; nextPageToken: string }>(
        "GET",
        "catalog/products?outOfStock=true",
      ),
    "stock",
  );
  const items: [string, string, number | null, boolean][] = [
    ["/staff", t("staffApprovals"), staff.data?.length ?? null, false],
    ["/promotions/vouchers", t("voucherApprovals"), vouchers.data?.approvals.length ?? null, false],
    [
      "/products?outOfStock=true",
      t("outOfStock"),
      stock.data?.products.length ?? null,
      !!stock.data?.nextPageToken,
    ],
  ];
  const waiting = items.filter(([, , n]) => n);
  return (
    <Card title={t("todo")}>
      <ErrorText error={staff.error || vouchers.error || stock.error} />
      {staff.data && vouchers.data && stock.data && waiting.length === 0 && (
        <p className="text-sm text-muted">{t("nothing")}</p>
      )}
      <ul className="flex flex-col gap-1">
        {waiting.map(([href, label, n, more]) => (
          <li key={href}>
            <Link href={href}>{label}</Link>:{" "}
            <strong>{more ? t("moreThan", { count: n ?? 0 }) : n}</strong>
          </li>
        ))}
      </ul>
    </Card>
  );
}

export default function HomePage() {
  const t = useTranslations("home");
  const roles = useContext(RolesContext);
  const admin = roles.includes("ADMIN");
  const editor = roles.includes("CONTENT_EDITOR");
  return (
    <div>
      <h1>{t("title")}</h1>
      {admin && <Todo />}
      <Card title={t("shortcuts")}>
        <div className="flex flex-wrap gap-2">
          {admin && (
            <>
              <Link href="/products/new" className={shortcut}>
                {t("newProduct")}
              </Link>
              <Link href="/promotions/vouchers" className={shortcut}>
                {t("newVoucher")}
              </Link>
              <Link href="/promotions/flash-sales" className={shortcut}>
                {t("newFlashSale")}
              </Link>
            </>
          )}
          {editor && (
            <Link href="/content/articles/new" className={shortcut}>
              {t("newArticle")}
            </Link>
          )}
        </div>
      </Card>
      <p className="text-sm text-muted">{t("noOrders")}</p>
    </div>
  );
}
