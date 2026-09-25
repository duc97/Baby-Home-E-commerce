import { getTranslations } from "next-intl/server";

const TRUST_ITEMS = [
  {
    titleKey: "item1Title",
    descKey: "item1Desc",
    tint: "var(--color-green-bg)",
    stroke: "var(--color-green)",
    paths: ["M12 3l7 3v5.5c0 4.3-3 8.1-7 9.5-4-1.4-7-5.2-7-9.5V6z", "M9 12l2 2 4-4"],
  },
  {
    titleKey: "item2Title",
    descKey: "item2Desc",
    tint: "var(--color-gold-bg)",
    stroke: "var(--color-gold)",
    paths: ["M12 21c5-3 8-6.5 8-11a4 4 0 0 0-8-1 4 4 0 0 0-8 1c0 4.5 3 8 8 11z"],
  },
  {
    titleKey: "item3Title",
    descKey: "item3Desc",
    tint: "var(--color-pink)",
    stroke: "var(--color-coral-text-2)",
    paths: ["M4 12a8 8 0 1 1 2.5 5.8", "M4 19v-5h5"],
  },
  {
    titleKey: "item4Title",
    descKey: "item4Desc",
    tint: "var(--color-purple-bg)",
    stroke: "var(--color-purple)",
    paths: ["M20 15a3 3 0 0 1-3 3H8l-4 3V6a3 3 0 0 1 3-3h10a3 3 0 0 1 3 3z"],
  },
] as const;

export async function TrustGrid() {
  const t = await getTranslations("TrustGrid");

  return (
    <div className="mb-14 grid grid-cols-[repeat(auto-fit,minmax(240px,1fr))] gap-5">
      {TRUST_ITEMS.map((item) => (
        <div
          key={item.titleKey}
          className="rounded-lg bg-white p-7 shadow-md transition-transform duration-300 ease-[cubic-bezier(.34,1.56,.64,1)] hover:-translate-y-1.5"
        >
          <div
            className="mb-4 flex h-[52px] w-[52px] items-center justify-center rounded-full"
            style={{ background: item.tint }}
          >
            <svg
              width="26"
              height="26"
              viewBox="0 0 24 24"
              fill="none"
              stroke={item.stroke}
              strokeWidth="1.6"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              {item.paths.map((d) => (
                <path key={d} d={d} />
              ))}
            </svg>
          </div>
          <div className="mb-2 font-heading text-[19px] font-bold text-ink">{t(item.titleKey)}</div>
          <div className="text-sm leading-[1.65] text-muted">{t(item.descKey)}</div>
        </div>
      ))}
    </div>
  );
}
