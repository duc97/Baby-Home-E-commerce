/**
 * Shared domain types — the contract components depend on.
 * Field shapes are grounded in _prototype/assets/js/{catalog,cart-store}.js
 * and the hardcoded content of _prototype/article.html; see types/README.md
 * for why nothing outside this file should know where the data comes from.
 */

export interface Category {
  id: string;
  name: string;
  slug: string;
}

/** What a product card shows, mapped from the gateway's `ProductCard` fragment. */
export interface Product {
  id: string;
  slug: string;
  name: string;
  brand: string;
  /** Display string for the locale, e.g. "0–6 tháng". */
  ageLabel: string;
  /** VND, integer: the lowest SKU price — the price charged is checked again at checkout. */
  price: number;
  isVietnamese: boolean;
  /** URL of the first photo; null while the product has none. */
  image: string | null;
  /** The one SKU a card can add to the cart, with its own price; null when there are several (or none, or no readable price) to choose from. */
  sku: { id: string; price: number } | null;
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
  /** The SKU id. */
  id: string;
  /** For the link back to the product page. */
  slug: string;
  name: string;
  brand: string;
  /** e.g. "Hộp 800g" — empty when the product has no variant selector. */
  variant: string;
  ageLabel: string;
  unitPrice: number;
  qty: number;
}
