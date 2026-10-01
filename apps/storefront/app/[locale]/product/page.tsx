import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { Link, getLocaleAlternates } from "@/i18n/navigation";
import { Breadcrumb } from "@/components/ui/Breadcrumb";
import { Badge } from "@/components/ui/Badge";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";
import { ProductMiniCard } from "@/components/product/ProductMiniCard";
import { PurchaseBox } from "./_components/PurchaseBox";
import { ProductTabs } from "./_components/ProductTabs";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("ProductPage");
  return { title: t("pageTitle"), alternates: getLocaleAlternates("/product") };
}

const PERKS = [
  {
    textKey: "perk1",
    tint: "var(--color-green-bg)",
    stroke: "var(--color-green)",
    paths: ["M3 7h11v8H3z", "M14 10h4l3 3v2h-7z"],
    circles: [
      { cx: 7, cy: 18, r: 1.6 },
      { cx: 17.5, cy: 18, r: 1.6 },
    ],
  },
  {
    textKey: "perk2",
    tint: "var(--color-pink)",
    stroke: "var(--color-coral-text-2)",
    paths: ["M4 12a8 8 0 1 1 2.5 5.8", "M4 19v-5h5"],
  },
  {
    textKey: "perk3",
    tint: "var(--color-gold-bg)",
    stroke: "var(--color-gold)",
    paths: ["M12 3l7 3v5.5c0 4.3-3 8.1-7 9.5-4-1.4-7-5.2-7-9.5V6z", "M9 12l2 2 4-4"],
  },
  {
    textKey: "perk4",
    tint: "var(--color-purple-bg)",
    stroke: "var(--color-purple)",
    paths: ["M20 15a3 3 0 0 1-3 3H8l-4 3V6a3 3 0 0 1 3-3h10a3 3 0 0 1 3 3z"],
  },
];

const RELATED = [
  { name: "Tã dán siêu mềm size NB 60 miếng", ageLabel: "0–6 tháng", price: 245000 },
  { name: "Bình sữa cổ rộng silicone 240ml", ageLabel: "0–6 tháng", price: 289000 },
  { name: "Sữa tắm gội thảo mộc dịu nhẹ 500ml", ageLabel: "0–3 tuổi", price: 198000 },
  { name: "Máy tiệt trùng bình sữa hơi nước", ageLabel: "0–12 tháng", price: 1290000 },
];

export default async function ProductPage() {
  const t = await getTranslations("ProductPage");
  const tBadges = await getTranslations("Badges");

  return (
    <>
      <div className="container-page pt-5.5">
        <Breadcrumb
          items={[
            { label: t("breadcrumbHome"), href: "/" },
            { label: "Sữa & dinh dưỡng", href: "/catalog" },
            { label: "Sữa công thức số 1 hữu cơ 800g" },
          ]}
        />
      </div>

      <section className="container-page grid grid-cols-[repeat(auto-fit,minmax(380px,1fr))] items-start gap-11 pt-6">
        <div>
          <div className="relative h-[clamp(340px,42vw,520px)] overflow-hidden rounded-[28px] shadow-[0_14px_34px_rgba(196,150,120,.16)]">
            <PlaceholderImage
              label="Ảnh sản phẩm nền kem"
              className="absolute inset-0 rounded-none"
            />
            <span className="absolute top-4.5 left-4.5 rounded-pill bg-coral px-3.5 py-[7px] text-xs font-bold text-white">
              -13%
            </span>
          </div>
          <div className="mt-3.5 grid grid-cols-4 gap-3.5">
            {[1, 2, 3, 4].map((i) => (
              <PlaceholderImage key={i} label="Ảnh" className="h-24 border-2 border-border" />
            ))}
          </div>
        </div>

        <div>
          <div className="mb-4 flex flex-wrap gap-2">
            <Badge variant="safe" size="lg">
              {tBadges("safeForBaby")}
            </Badge>
            <Badge variant="vn" size="lg">
              {tBadges("vietnamQuality")}
            </Badge>
            <Badge variant="age" size="lg">
              0–6 tháng
            </Badge>
          </div>
          <h1 className="mb-2.5 text-pretty text-[clamp(28px,3.2vw,40px)] leading-[1.22] font-bold text-ink">
            Sữa công thức số 1 hữu cơ 800g
          </h1>
          <div className="mb-3.5 text-[15px] font-semibold text-muted-2">
            {t("brandLabel")} <Link href="/catalog">Vinamilk Organic</Link> · {t("skuLabel")}{" "}
            VNM-ORG-01
          </div>
          <div className="mb-5.5 flex items-center gap-2.5 text-sm font-semibold text-muted-2">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="var(--color-gold-star)">
              <path d="M12 3.5l2.6 5.3 5.9.9-4.3 4.1 1 5.8-5.2-2.7-5.2 2.7 1-5.8L3.5 9.7l5.9-.9z" />
            </svg>
            <span className="font-bold text-ink">4.9</span> · 312 {t("ratingSuffix")} ·{" "}
            {t("soldSuffix")} 2.1k
          </div>

          <PurchaseBox />

          <div className="grid grid-cols-[repeat(auto-fit,minmax(200px,1fr))] gap-3">
            {PERKS.map((perk) => (
              <div
                key={perk.textKey}
                className="flex items-center gap-2.5 rounded-2xl bg-white p-3.5 shadow-[0_6px_16px_rgba(196,150,120,.08)]"
              >
                <div
                  className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full"
                  style={{ background: perk.tint }}
                >
                  <svg
                    width="19"
                    height="19"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke={perk.stroke}
                    strokeWidth="1.7"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                  >
                    {perk.paths.map((d) => (
                      <path key={d} d={d} />
                    ))}
                    {perk.circles?.map((c) => (
                      <circle key={c.cx} cx={c.cx} cy={c.cy} r={c.r} />
                    ))}
                  </svg>
                </div>
                <div className="text-[13.5px] leading-[1.45] font-semibold text-label">
                  {t(perk.textKey)}
                </div>
              </div>
            ))}
          </div>
        </div>
      </section>

      <section className="container-page pt-16">
        <ProductTabs />
      </section>

      <section className="container-page pt-16">
        <h2 className="mb-6 text-[clamp(26px,3vw,34px)] font-bold text-ink">{t("relatedTitle")}</h2>
        <div className="grid grid-cols-[repeat(auto-fill,minmax(250px,1fr))] gap-6">
          {RELATED.map((p) => (
            <ProductMiniCard key={p.name} {...p} />
          ))}
        </div>
      </section>
    </>
  );
}
