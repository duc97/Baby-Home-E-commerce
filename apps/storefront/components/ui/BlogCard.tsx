import { Link } from "@/i18n/navigation";
import { PlaceholderImage } from "./PlaceholderImage";

/**
 * `.blog-card` from _prototype — used on the home page's guides preview
 * (with excerpt) and article page's "related articles" (without excerpt,
 * hence optional). No `Product`/domain typing involved, so this lives in
 * `ui/` rather than `product/` per components/README.md's split.
 */
interface BlogCardProps {
  href: string;
  tag?: string;
  title: string;
  excerpt?: string;
  meta: string;
}

export function BlogCard({ href, tag, title, excerpt, meta }: BlogCardProps) {
  return (
    <Link
      href={href}
      className="block overflow-hidden rounded-lg bg-white text-ink shadow-md transition-[transform,box-shadow] duration-300 ease-[cubic-bezier(.34,1.56,.64,1)] hover:-translate-y-2 hover:shadow-hover"
    >
      <PlaceholderImage label="Ảnh bài viết" className="h-[180px] w-full rounded-none" />
      <div className="p-[22px]">
        {tag && (
          <span className="mb-3 inline-block rounded-pill bg-cream px-3 py-[5px] text-xs font-bold text-muted-2">
            {tag}
          </span>
        )}
        <div className="mb-2 font-heading text-xl leading-[1.35] font-semibold text-ink">
          {title}
        </div>
        {excerpt && <div className="text-sm leading-[1.65] text-muted">{excerpt}</div>}
        <div className={`text-[13px] font-semibold text-muted-3 ${excerpt ? "mt-3.5" : ""}`}>
          {meta}
        </div>
      </div>
    </Link>
  );
}
