import { getTranslations } from "next-intl/server";
import { Link } from "@/i18n/navigation";
import { SectionHeading } from "@/components/ui/SectionHeading";

const CATEGORIES = [
  {
    name: "Sữa & dinh dưỡng",
    count: 148,
    tint: "#FDEBC8",
    stroke: "#C89A4B",
    path: "M9 3h6l-1 3v2.5l3.2 8.2A3 3 0 0 1 14.4 21H9.6a3 3 0 0 1-2.8-4.3L10 8.5V6z",
  },
  {
    name: "Tã & vệ sinh",
    count: 96,
    tint: "#DDEFE8",
    stroke: "#5C9E86",
    paths: ["M4 7h16l-1.5 7a6.5 6.5 0 0 1-13 0z", "M8 11h8"],
  },
  {
    name: "Đồ chơi",
    count: 132,
    tint: "#FADCD9",
    stroke: "#D97B6C",
    paths: ["M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16z", "M12 4v16", "M4 12h16"],
  },
  {
    name: "Quần áo",
    count: 210,
    tint: "#EDE4F5",
    stroke: "#8B72AE",
    path: "M8 4l4 2 4-2 4 3-2.5 3H18v10H6V10H4.5L2 7z",
  },
  {
    name: "Ăn dặm",
    count: 74,
    tint: "#FDEBC8",
    stroke: "#C89A4B",
    paths: ["M8 3v8a3 3 0 0 0 6 0V3", "M11 11v10", "M18 3v18"],
  },
  {
    name: "Mẹ bầu & sau sinh",
    count: 88,
    tint: "#FADCD9",
    stroke: "#D97B6C",
    path: "M12 20s-7-4.3-7-9a4 4 0 0 1 7-2.6A4 4 0 0 1 19 11c0 4.7-7 9-7 9z",
  },
];

export async function CategoryGrid() {
  const t = await getTranslations("CategoryGrid");

  return (
    <section id="categories" className="container-page section-pad">
      <SectionHeading eyebrow={t("eyebrow")} title={t("title")} />
      <div className="grid grid-cols-[repeat(auto-fit,minmax(165px,1fr))] gap-5">
        {CATEGORIES.map((cat) => (
          <Link
            key={cat.name}
            href="/catalog"
            className="flex flex-col items-center gap-3.5 rounded-lg bg-white px-3 py-[26px] text-ink shadow-md transition-transform duration-300 ease-[cubic-bezier(.34,1.56,.64,1)] hover:-translate-y-2 hover:shadow-hover"
          >
            <div
              className="flex h-[74px] w-[74px] items-center justify-center rounded-full"
              style={{ background: cat.tint }}
            >
              <svg
                width="32"
                height="32"
                viewBox="0 0 24 24"
                fill="none"
                stroke={cat.stroke}
                strokeWidth="1.6"
                strokeLinecap="round"
                strokeLinejoin="round"
              >
                {(cat.paths ?? [cat.path]).map((d) => (
                  <path key={d} d={d} />
                ))}
              </svg>
            </div>
            <span className="text-center text-[15px] font-bold text-ink">{cat.name}</span>
            <span className="-mt-2 text-xs font-semibold text-muted-3">
              {t("productCount", { count: cat.count })}
            </span>
          </Link>
        ))}
      </div>
    </section>
  );
}
