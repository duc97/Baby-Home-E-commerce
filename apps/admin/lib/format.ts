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

/** A CSV file's text. A cell a spreadsheet would run as a formula (= + - @) is made text first. */
export const toCsv = (rows: string[][]) =>
  rows
    .map((r) =>
      r.map((c) => `"${(/^[=+\-@\t\r]/.test(c) ? `'${c}` : c).replaceAll('"', '""')}"`).join(","),
    )
    .join("\r\n");

/** Hands the browser a text file to save (BOM first, so Excel reads the Vietnamese as UTF-8). */
export function download(name: string, text: string) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob(["\ufeff", text], { type: "text/csv;charset=utf-8" }));
  a.download = name;
  a.click();
  URL.revokeObjectURL(a.href);
}
