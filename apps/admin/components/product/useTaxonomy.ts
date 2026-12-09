"use client";

import { api } from "@/lib/api";
import type { Brand, Category } from "@/lib/catalog";
import { useLoad } from "@/components/ui";

/** Every brand and category, for the pickers and filters; empty until loaded. */
export function useTaxonomy() {
  const d = useLoad(
    () => api<{ brands: Brand[]; categories: Category[] }>("GET", "catalog/taxonomy"),
    "taxonomy",
  ).data;
  return { brands: d?.brands ?? [], categories: d?.categories ?? [] };
}

/** A category's name, indented by its depth. */
export const categoryLabel = (c: Category) => `${" ".repeat(c.depth - 1)}${c.name}`;
