/** The age buttons of the header and the catalog: `id` goes in the URL (`/catalog?age=6-12`), the window is in months, end excluded. */
export const AGE_BANDS = [
  { id: "0-6", from: 0, to: 6, label: "age0to6" },
  { id: "6-12", from: 6, to: 12, label: "age6to12" },
  { id: "12-36", from: 12, to: 36, label: "age1to3" },
  { id: "36-72", from: 36, to: 72, label: "age3to6" },
] as const;

export const ageBand = (id: string | null) => AGE_BANDS.find((b) => b.id === id);
