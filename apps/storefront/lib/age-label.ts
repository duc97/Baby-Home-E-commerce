type Translate = (key: string, values?: Record<string, number>) => string;

/** "0–6 months", "From 12 months" or "All ages", in the language of `t` (the `Age` messages). */
export function ageLabel(t: Translate, min: number, max: number | null) {
  if (max !== null) return t("range", { min, max });
  return min > 0 ? t("from", { min }) : t("any");
}
