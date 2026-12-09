import type { JsonObject } from "@bufbuild/protobuf";

// Shapes of the catalog admin API (backend/libs/proto/catalog/v1/admin.proto in protojson form:
// lowerCamelCase, int64 prices as strings, every field present). Writes answer the whole product.
// lib/wire.ts checks these against the types generated from the proto.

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
  attributes: JsonObject | null;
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

/** One line of the product list (GET catalog/products). int64 as strings, like every price here. */
export type ProductRow = {
  id: string;
  version: number;
  status: string;
  name: string;
  updatedAt: string;
  sellingPriceVnd: string;
  onSchedule: boolean;
  activeSkus: number;
  totalSkus: number;
  outOfStockSkus: number;
  available: number;
  matchedSkuCode: string;
};
export type SkuHit = { id: string; skuCode: string; productId: string; productName: string };
export type Brand = { id: string; name: string };
export type Category = { id: string; name: string; depth: number };
