import { Suspense } from "react";
import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { getTranslations } from "next-intl/server";
import { getPathname, permanentRedirect } from "@/i18n/navigation";
import { ageLabel } from "@/lib/age-label";
import { getProduct } from "@/lib/api/catalog";
import { absoluteUrl } from "@/lib/site";
import { JsonLd } from "@/components/seo/JsonLd";
import { Breadcrumb } from "@/components/ui/Breadcrumb";
import { Badge } from "@/components/ui/Badge";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";
import { ProductImage } from "@/components/ui/ProductImage";
import { PurchaseBox } from "../_components/PurchaseBox";
import { RelatedProducts, RelatedSkeleton } from "../_components/RelatedProducts";

export async function generateMetadata({
  params,
}: PageProps<"/[locale]/product/[slug]">): Promise<Metadata> {
  const { locale, slug } = await params;
  const product = await getProduct(locale, slug);
  if (!product) return {};
  const description = product.description.slice(0, 160) || undefined;
  return {
    title: `${product.name} — Nhà Bé`,
    description,
    openGraph: { type: "website", siteName: "Nhà Bé", title: product.name, description, locale },
    // One entry per language, each at that language's own slug.
    alternates: {
      canonical: getPathname({ href: `/product/${product.slug}`, locale }),
      languages: Object.fromEntries(
        product.slugs.map(({ locale: l, slug: s }) => [
          l.toLowerCase(),
          getPathname({ href: `/product/${s}`, locale: l.toLowerCase() }),
        ]),
      ),
    },
  };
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

export default async function ProductPage({ params }: PageProps<"/[locale]/product/[slug]">) {
  const { locale, slug } = await params;
  const product = await getProduct(locale, slug);
  if (!product) notFound();
  // A renamed product or the other language's slug: one URL per page, for search engines.
  if (product.slug !== slug) permanentRedirect({ href: `/product/${product.slug}`, locale });

  const [t, tBadges, tAge] = await Promise.all([
    getTranslations("ProductPage"),
    getTranslations("Badges"),
    getTranslations("Age"),
  ]);
  const age = ageLabel(tAge, product.ageMinMonths, product.ageMaxMonths);
  const prices = product.skus.flatMap((s) => (s.isActive && s.price != null ? [s.price] : []));
  const url = (href: string) => absoluteUrl(getPathname({ href, locale }));

  return (
    <>
      <JsonLd
        data={{
          "@context": "https://schema.org",
          "@graph": [
            {
              "@type": "Product",
              name: product.name,
              description: product.description || undefined,
              brand: { "@type": "Brand", name: product.brand.name },
              sku: product.skus.length === 1 ? product.skus[0].code : undefined,
              url: url(`/product/${product.slug}`),
              offers:
                prices.length > 0
                  ? {
                      "@type": "AggregateOffer",
                      priceCurrency: "VND",
                      lowPrice: Math.min(...prices),
                      highPrice: Math.max(...prices),
                      offerCount: prices.length,
                    }
                  : undefined,
            },
            {
              "@type": "BreadcrumbList",
              itemListElement: [
                { name: t("breadcrumbHome"), item: url("/") },
                ...(product.category
                  ? [
                      {
                        name: product.category.name,
                        item: url(`/catalog?category=${product.category.slug}`),
                      },
                    ]
                  : []),
                { name: product.name, item: url(`/product/${product.slug}`) },
              ].map((crumb, i) => ({ "@type": "ListItem", position: i + 1, ...crumb })),
            },
          ],
        }}
      />
      <div className="container-page pt-5.5">
        <Breadcrumb
          items={[
            { label: t("breadcrumbHome"), href: "/" },
            ...(product.category
              ? [
                  {
                    label: product.category.name,
                    href: `/catalog?category=${product.category.slug}`,
                  },
                ]
              : []),
            { label: product.name },
          ]}
        />
      </div>

      <section className="container-page grid grid-cols-[repeat(auto-fit,minmax(380px,1fr))] items-start gap-11 pt-6">
        <div>
          <div
            data-fly-source
            className="relative h-[clamp(340px,42vw,520px)] overflow-hidden rounded-[28px] shadow-[0_14px_34px_rgba(196,150,120,.16)]"
          >
            <ProductImage
              src={product.images[0]}
              alt={product.name}
              sizes="(min-width: 1024px) 50vw, 100vw"
              priority
            />
          </div>
          {product.images.length !== 1 && (
            <div className="mt-3.5 grid grid-cols-4 gap-3.5">
              {product.images.length === 0
                ? [1, 2, 3, 4].map((i) => (
                    <PlaceholderImage key={i} label="Ảnh" className="h-24 border-2 border-border" />
                  ))
                : product.images.slice(0, 4).map((src) => (
                    <div
                      key={src}
                      className="relative h-24 overflow-hidden rounded-lg border-2 border-border"
                    >
                      <ProductImage src={src} alt="" sizes="12vw" />
                    </div>
                  ))}
            </div>
          )}
        </div>

        <div>
          <div className="mb-4 flex flex-wrap gap-2">
            <Badge variant="safe" size="lg">
              {tBadges("safeForBaby")}
            </Badge>
            {product.isVietnamese && (
              <Badge variant="vn" size="lg">
                {tBadges("vietnamQuality")}
              </Badge>
            )}
            <Badge variant="age" size="lg">
              {age}
            </Badge>
          </div>
          <h1 className="mb-2.5 text-pretty text-[clamp(28px,3.2vw,40px)] leading-[1.22] font-bold text-ink">
            {product.name}
          </h1>
          <div className="mb-5.5 text-[15px] font-semibold text-muted-2">
            {t("brandLabel")} {product.brand.name}
          </div>

          <PurchaseBox
            key={product.slug}
            product={{
              id: product.id,
              slug: product.slug,
              name: product.name,
              brand: product.brand.name,
              ageLabel: age,
            }}
            skus={product.skus.flatMap((s) =>
              // no readable price (null): not offered, rather than shown as 0
              s.isActive && s.price != null
                ? [{ id: s.id, label: s.variantLabel || s.code, price: s.price }]
                : [],
            )}
          />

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

      {product.description && (
        <section className="container-page pt-16">
          <h2 className="mb-4 text-[clamp(26px,3vw,34px)] font-bold text-ink">
            {t("descriptionTitle")}
          </h2>
          <p className="max-w-[760px] text-base leading-[1.8] whitespace-pre-line text-label">
            {product.description}
          </p>
        </section>
      )}

      {product.category && (
        <Suspense fallback={<RelatedSkeleton />}>
          <RelatedProducts
            locale={locale}
            productId={product.id}
            categoryId={product.category.id}
          />
        </Suspense>
      )}
    </>
  );
}
