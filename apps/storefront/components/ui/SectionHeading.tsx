/**
 * `.eyebrow` + `.section-title` pair from _prototype — repeated on every
 * content section of the home page (categories, featured products,
 * why-us, guides), so it earns a shared component rather than 4 copies of
 * the same two lines of markup.
 */
interface SectionHeadingProps {
  eyebrow: string;
  title: string;
  align?: "center" | "left";
}

export function SectionHeading({ eyebrow, title, align = "center" }: SectionHeadingProps) {
  return (
    <div className={align === "center" ? "mb-10 text-center" : ""}>
      <p className="mb-1 font-script text-2xl text-coral">{eyebrow}</p>
      <h2 className="font-heading text-[clamp(26px,3vw,38px)] font-bold text-ink">{title}</h2>
    </div>
  );
}
