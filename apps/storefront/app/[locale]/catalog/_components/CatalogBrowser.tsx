import { getTranslations } from "next-intl/server";
import { Link } from "@/i18n/navigation";
import type { Category, Product } from "@/types/product";
import { PendingHint } from "@/components/ui/PendingHint";
import { Card } from "@/components/ui/Card";
import { AGE_BANDS } from "@/lib/age-bands";
import { ProductGrid } from "@/components/product/ProductGrid";

interface CatalogBrowserProps {
  products: Product[];
  categories: Category[];
  /** The slug of the category being browsed, or null for all. */
  active: string | null;
  /** The AGE_BANDS id being browsed, or null for every age. */
  age: string | null;
  /** Pass as `after` for the next page; null on the last one. */
  nextCursor: string | null;
}

const LINK =
  "rounded-pill px-3.5 py-2 text-sm font-bold has-[[data-pending]]:animate-pulse motion-reduce:animate-none";

export async function CatalogBrowser({
  products,
  categories,
  active,
  age,
  nextCursor,
}: CatalogBrowserProps) {
  const t = await getTranslations("CatalogBrowser");
  const tAge = await getTranslations("Header");
  // each filter keeps the other one
  const href = (category: string | null, band: string | null) =>
    category || band
      ? {
          pathname: "/catalog" as const,
          query: { ...(category && { category }), ...(band && { age: band }) },
        }
      : "/catalog";

  return (
    <section className="container-page flex flex-wrap items-start gap-7 pt-8">
      <aside className="flex w-full max-w-[320px] flex-1 basis-[260px] flex-col gap-4.5">
        <Card padded>
          <div className="mb-3.5 font-heading text-[19px] font-bold text-ink">
            {t("categoryFilterTitle")}
          </div>
          <nav className="flex flex-col gap-1.5">
            {[{ id: "", name: t("allCategories"), slug: null }, ...categories].map((c) => (
              <Link
                key={c.id}
                href={href(c.slug, age)}
                aria-current={c.slug === active ? "page" : undefined}
                className={`${LINK} ${c.slug === active ? "bg-coral text-white" : "text-label hover:bg-cream"}`}
              >
                {c.name}
                <PendingHint />
              </Link>
            ))}
          </nav>
        </Card>

        <Card padded>
          <div className="mb-3.5 font-heading text-[19px] font-bold text-ink">{tAge("byAge")}</div>
          <nav className="flex flex-col gap-1.5">
            {[{ id: null, label: null }, ...AGE_BANDS].map((b) => (
              <Link
                key={b.id ?? "all"}
                href={href(active, b.id)}
                aria-current={b.id === age ? "page" : undefined}
                className={`${LINK} ${b.id === age ? "bg-coral text-white" : "text-label hover:bg-cream"}`}
              >
                {b.label ? tAge(b.label) : t("allAges")}
                <PendingHint />
              </Link>
            ))}
          </nav>
        </Card>

        <div className="rounded-lg bg-green-bg p-6">
          <div className="mb-2 font-heading text-lg font-bold text-green-dark">
            {t("adviceTitle")}
          </div>
          <p className="mb-3.5 text-sm leading-[1.65] text-green-text">{t("adviceDesc")}</p>
          <Link
            href="/article"
            className="inline-block rounded-pill bg-white px-5 py-2.5 text-sm font-bold text-green-text"
          >
            {t("adviceCta")}
          </Link>
        </div>
      </aside>

      <div className="min-w-[320px] flex-[999_1_560px]">
        {products.length > 0 ? (
          <ProductGrid products={products} />
        ) : (
          <p className="font-semibold text-muted-2">{t("noResults")}</p>
        )}

        {nextCursor && (
          <div className="mt-10 flex justify-center">
            <Link
              href={{
                pathname: "/catalog",
                query: {
                  ...(active && { category: active }),
                  ...(age && { age }),
                  after: nextCursor,
                },
              }}
              className="rounded-pill border border-border bg-white px-[18px] py-2.5 text-sm font-bold text-label has-[[data-pending]]:animate-pulse motion-reduce:animate-none"
            >
              {t("nextPage")}
              <PendingHint />
            </Link>
          </div>
        )}
      </div>
    </section>
  );
}
