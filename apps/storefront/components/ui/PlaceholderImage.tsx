/**
 * Stand-in for real product/lifestyle photography — none exists yet (see
 * docs/frontend-plan.html §9). `label` should describe what real asset
 * belongs here, e.g. "Ảnh sản phẩm nền kem", matching the prototype's `.ph`
 * convention so it's easy to grep for every remaining placeholder later.
 */
interface PlaceholderImageProps {
  label: string;
  shape?: "rect" | "circle";
  /** Ignored when shape="circle". */
  radius?: "lg" | "md";
  /** Sizing, e.g. "h-14 w-14" or "h-[220px] w-full" — placeholders have no intrinsic size. */
  className?: string;
}

export function PlaceholderImage({
  label,
  shape = "rect",
  radius = "lg",
  className = "",
}: PlaceholderImageProps) {
  const shapeClass =
    shape === "circle" ? "rounded-full" : radius === "md" ? "rounded-md" : "rounded-lg";

  return (
    <div className={`relative overflow-hidden bg-cream ${shapeClass} ${className}`}>
      <div className="flex h-full w-full items-center justify-center bg-[repeating-linear-gradient(45deg,var(--color-cream),var(--color-cream)_10px,var(--color-ph-stripe)_10px,var(--color-ph-stripe)_20px)] p-2 text-center font-mono text-[11px] tracking-[.2px] text-muted-3">
        {label}
      </div>
    </div>
  );
}
