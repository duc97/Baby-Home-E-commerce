"use client";

import { useEffect } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useParams } from "next/navigation";
import { Link, usePathname } from "@/i18n/navigation";
import { api } from "@/lib/api";
import { productName, productPath, remember, type Product } from "@/lib/catalog";
import { useLoad } from "@/components/ui";

/** The product of the [id] route, loaded once per page and remembered in the "recent" list. */
export function useProduct() {
  const { id } = useParams<{ id: string }>();
  const locale = useLocale();
  const p = useLoad(() => api<Product>("GET", productPath(id)), id);
  useEffect(() => {
    if (p.data) remember(p.data, locale);
  }, [p.data, locale]);
  return { id, ...p };
}

export function ProductTabs({ product }: { product: Product | null }) {
  const t = useTranslations("product");
  const locale = useLocale();
  const pathname = usePathname();
  const { id } = useParams<{ id: string }>();
  const tabs: [string, string][] = [
    [`/products/${id}`, t("tabDetails")],
    [`/products/${id}/prices`, t("tabPrices")],
    [`/products/${id}/stock`, t("tabStock")],
  ];
  return (
    <header className="mb-4">
      <h1 className="mb-1!">{product ? productName(product, locale) : id}</h1>
      {product && (
        <p className="mb-2 text-sm text-muted">
          {product.status} · v{product.version} · <span className="font-mono">{product.id}</span>
        </p>
      )}
      <nav className="flex gap-4 text-sm">
        {tabs.map(([href, label]) => (
          <Link key={href} href={href} className={pathname === href ? "font-bold text-ink" : ""}>
            {label}
          </Link>
        ))}
      </nav>
    </header>
  );
}
