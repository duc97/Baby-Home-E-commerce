import { Link } from "@/i18n/navigation";

interface BreadcrumbItem {
  label: string;
  href?: string;
}

/**
 * `.breadcrumb` from _prototype — every remaining page (product, cart,
 * article, account) has one, so extracting now instead of duplicating on
 * each is not speculative.
 */
export function Breadcrumb({ items }: { items: BreadcrumbItem[] }) {
  return (
    <div className="mb-4.5 flex flex-wrap gap-2 text-[13px] font-semibold text-muted-3">
      {items.map((item, i) => (
        <span key={item.label} className="flex items-center gap-2">
          {i > 0 && <span>/</span>}
          {item.href ? (
            <Link href={item.href} className="text-muted-3">
              {item.label}
            </Link>
          ) : (
            <span className="text-label">{item.label}</span>
          )}
        </span>
      ))}
    </div>
  );
}
