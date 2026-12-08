// Prices are int64 in the API, so protojson sends them as strings.
export const vnd = (v: string | number | undefined, locale: string) =>
  `${Number(v ?? 0).toLocaleString(locale === "vi" ? "vi-VN" : "en-US")} ₫`;

export const when = (iso: string | null | undefined, locale: string) =>
  iso ? new Date(iso).toLocaleString(locale === "vi" ? "vi-VN" : "en-US") : "—";

/** A <input type="datetime-local"> value (local time) as RFC 3339 for a protobuf Timestamp. */
export const toTimestamp = (local: string) => new Date(local).toISOString();

/** Ids the client makes so a retried create or stock booking is a no-op, not a duplicate. */
export const newId = () => crypto.randomUUID();

export const lines = (text: string) =>
  text
    .split(/[\n,]/)
    .map((s) => s.trim())
    .filter(Boolean);
