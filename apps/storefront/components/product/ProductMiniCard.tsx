import { Link } from "@/i18n/navigation";
import { Badge } from "@/components/ui/Badge";
import { Price } from "@/components/ui/Price";
import { PlaceholderImage } from "@/components/ui/PlaceholderImage";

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
}

export function ProductMiniCard({ slug, name, ageLabel, price }: ProductMiniCardProps) {
  return (
    <Link
      href={slug ? `/product/${slug}` : "/catalog"}
      className="flex flex-col overflow-hidden rounded-lg bg-white text-ink shadow-md transition-[transform,box-shadow] duration-300 ease-[cubic-bezier(.34,1.56,.64,1)] hover:-translate-y-2 hover:shadow-hover"
    >
      <PlaceholderImage label="Ảnh sản phẩm" className="h-[200px] w-full rounded-none" />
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
