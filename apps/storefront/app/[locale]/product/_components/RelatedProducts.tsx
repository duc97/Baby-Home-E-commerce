import { unstable_rethrow } from "next/navigation";
import { getTranslations } from "next-intl/server";
import { getCatalog } from "@/lib/api/catalog";
import { ProductMiniCard } from "@/components/product/ProductMiniCard";

const GRID = "grid grid-cols-[repeat(auto-fill,minmax(250px,1fr))] gap-6";
const HEADING = "mb-6 text-[clamp(26px,3vw,34px)] font-bold text-ink";

/** Same footprint as the loaded section (a card is about 340px tall), so nothing jumps when it arrives. */
export async function RelatedSkeleton() {
  const t = await getTranslations("ProductPage");
  return (
    <section className="container-page pt-16" aria-busy>
      <h2 className={HEADING}>{t("relatedTitle")}</h2>
      <div className={GRID}>
        {[0, 1, 2, 3].map((i) => (
          <div
            key={i}
            className="h-[340px] animate-pulse rounded-lg bg-cream motion-reduce:animate-none"
          />
        ))}
      </div>
    </section>
  );
}

/**
 * Streamed after the page: the product itself is awaited before the first byte (so a missing
 * product is a 404 and a renamed one a 308), but this extra must never take the page down.
 */
export async function RelatedProducts({
  locale,
  productId,
  categoryId,
}: {
  locale: string;
  productId: string;
  categoryId: string;
}) {
  const [t, page] = await Promise.all([
    getTranslations("ProductPage"),
    getCatalog(locale, categoryId, null, 5).catch((e: unknown) => {
      unstable_rethrow(e);
      console.error(JSON.stringify({ msg: "related products failed", error: (e as Error).name }));
      return null;
    }),
  ]);
  const related = (page?.products ?? []).filter((p) => p.id !== productId).slice(0, 4);
  if (related.length === 0) return null;

  return (
    <section className="container-page pt-16">
      <h2 className={HEADING}>{t("relatedTitle")}</h2>
      <div className={GRID}>
        {related.map((p) => (
          <ProductMiniCard
            key={p.id}
            slug={p.slug}
            name={p.name}
            ageLabel={p.ageLabel}
            price={p.price}
            image={p.image}
          />
        ))}
      </div>
    </section>
  );
}
