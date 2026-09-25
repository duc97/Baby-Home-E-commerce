/**
 * Shared domain types — the contract components depend on.
 * Field shapes are grounded in _prototype/assets/js/{catalog,cart-store}.js
 * and the hardcoded content of _prototype/article.html; see types/README.md
 * for why nothing outside this file should know where the data comes from.
 */

/** Filter/sort bucket used by the category page's age filter — not a display string. */
export type AgeRange = "0-6" | "6-12" | "1-3" | "3-6" | "bau";

export interface Category {
  id: string;
  name: string;
  productCount: number;
}

export interface Product {
  id: string;
  name: string;
  brand: string;
  /** Display string, e.g. "0–6 tháng" — for filtering, use ageRanges instead. */
  ageLabel: string;
  ageRanges: AgeRange[];
  categoryId: string;
  /** VND, integer. */
  price: number;
  oldPrice: number;
  rating: number;
  /** Shown on catalog cards ("Đã bán 2.1k") and used for "Bán chạy" sort. */
  soldCount?: number;
  /** Shown on home/product-detail cards ("312 đánh giá"). */
  reviewCount?: number;
  isVietnamese: boolean;
  isOrganic: boolean;
  isBpaFree: boolean;
}

export type ArticleBlock =
  | { type: "heading"; text: string }
  | { type: "text"; text: string }
  | { type: "quote"; text: string }
  | { type: "list"; items: { title: string; text: string }[] };

export interface Article {
  slug: string;
  tag: string;
  title: string;
  excerpt: string;
  author: {
    name: string;
    role: string;
  };
  /** ISO date string. */
  publishedAt: string;
  readMinutes: number;
  viewCount: number;
  blocks: ArticleBlock[];
}

export interface CartItem {
  id: string;
  name: string;
  brand: string;
  /** e.g. "Hộp 800g" — empty when the product has no variant selector. */
  variant: string;
  ageLabel: string;
  unitPrice: number;
  qty: number;
}
