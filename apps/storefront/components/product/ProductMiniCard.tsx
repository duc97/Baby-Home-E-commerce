import { Link } from "@/i18n/navigation";
import { Badge } from "@/components/ui/Badge";
import { Price } from "@/components/ui/Price";
import { ProductImage } from "@/components/ui/ProductImage";

/**
 * Simpler card than ProductCard — no brand/rating/vietnam-badge/add-button,
 * just image + age + name + price. _prototype used this for cross-sell
 * lists (product detail's "related", and — known ahead, not speculative —
 * the same simplified shape reappears in article.html's product list and
 * account.html's wishlist). Takes plain props instead of a `Product`,
 * because these cross-sell items never had full catalog records in
 * _prototype either (no id/category/certification flags) — they're
 * display-only references, not real inventory.
 */
interface ProductMiniCardProps {
  /** Absent for the article/account mocks, which link to the catalog. */
  slug?: string;
  name: string;
  ageLabel: string;
  price: number;
  /** URL of the product's photo; the placeholder when absent. */
  image?: string | null;
}

export function ProductMiniCard({ slug, name, ageLabel, price, image }: ProductMiniCardProps) {
  return (
    <Link
      href={slug ? `/product/${slug}` : "/catalog"}
      className="flex flex-col overflow-hidden rounded-lg border border-border bg-white text-ink shadow-lg transition-[transform,box-shadow,border-color] duration-300 ease-[cubic-bezier(.34,1.56,.64,1)] hover:-translate-y-2 hover:border-coral hover:shadow-hover"
    >
      <div className="relative h-[200px] border-b border-border-4 bg-cream">
        <ProductImage src={image} alt={name} sizes="(min-width: 1024px) 25vw, 50vw" />
      </div>
      <div className="flex flex-1 flex-col gap-2 p-5">
        <Badge variant="age">{ageLabel}</Badge>
        <div className="text-[15.5px] leading-[1.4] font-bold text-ink">{name}</div>
        <div className="mt-auto">
          <Price amount={price} />
        </div>
      </div>
    </Link>
  );
}
