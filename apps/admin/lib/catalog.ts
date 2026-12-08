// Shapes of the catalog admin API (backend/libs/proto/catalog/v1/admin.proto in protojson form:
// lowerCamelCase, int64 prices as strings, every field present). Writes answer the whole product.

export type Translation = { name: string; slug: string; description: string };
export type Labels = Record<string, string>;
export type Option = {
  id: string;
  position: number;
  names: Labels;
  values: { id: string; position: number; labels: Labels }[];
};
export type Sku = {
  id: string;
  skuCode: string;
  barcode: string;
  priceVnd: string;
  compareAtPriceVnd: string;
  weightGrams: number;
  isBundle: boolean;
  isActive: boolean;
  sortOrder: number;
  valueIds: string[];
  variantLabels: Labels;
  components: { skuId: string; qty: number }[];
};
export type Schedule = {
  id: string;
  skuId: string;
  priceVnd: string;
  startsAt: string;
  endsAt: string;
  source: string;
};
export type Product = {
  id: string;
  pendingId?: string; // only in the answer to a price drop that waits for a second admin
  version: number;
  status: string;
  brandId: string;
  categoryId: string;
  audience: string;
  ageMinMonths: number;
  ageMaxMonths: number;
  isVietnamese: boolean;
  isOrganic: boolean;
  isBpaFree: boolean;
  promotionRestricted: boolean;
  attributes: Record<string, unknown> | null;
  listingPriceVnd: string;
  translations: Record<string, Translation>;
  options: Option[];
  skus: Sku[];
  slugHistory: { locale: string; slug: string }[];
  schedules: Schedule[];
};
export type SkuStock = {
  skuId: string;
  onHand: number;
  reserved: number;
  lots: { id: string; lotCode: string; expiresOn: string; onHand: number; receivedAt: string }[];
};

export const productPath = (id: string, rest = "") =>
  `catalog/products/${encodeURIComponent(id)}${rest}`;

export const skuLabel = (s: Sku, locale: string) =>
  `${s.skuCode}${s.variantLabels[locale] || s.variantLabels.en ? ` — ${s.variantLabels[locale] || s.variantLabels.en}` : ""}`;

export const productName = (p: Product, locale: string) =>
  p.translations[locale]?.name || p.translations.en?.name || p.id;

// Products this browser opened: the staff API has no product list or search (only GET by id).
const RECENT = "nhabe_admin_recent_products";
export type Recent = { id: string; name: string };
export function readRecent(): Recent[] {
  try {
    // The storefront shares this origin, so anything may have been written here: keep only well-formed entries.
    const list: unknown = JSON.parse(localStorage.getItem(RECENT) ?? "[]");
    return (Array.isArray(list) ? list : []).filter(
      (r): r is Recent =>
        typeof r?.id === "string" && /^[\w-]{1,64}$/.test(r.id) && typeof r?.name === "string",
    );
  } catch {
    return [];
  }
}
export function remember(p: Product, locale: string) {
  const next = [
    { id: p.id, name: productName(p, locale) },
    ...readRecent().filter((r) => r.id !== p.id),
  ];
  localStorage.setItem(RECENT, JSON.stringify(next.slice(0, 30)));
}
