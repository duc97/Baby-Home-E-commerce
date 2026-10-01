import type { ReactNode } from "react";

export type BadgeVariant = "safe" | "vn" | "age";

const VARIANT_CLASSES: Record<BadgeVariant, string> = {
  safe: "bg-green-bg text-green-text",
  vn: "bg-gold-bg text-gold-text",
  age: "bg-pink text-coral-text",
};

interface BadgeProps {
  variant: BadgeVariant;
  size?: "sm" | "lg";
  children: ReactNode;
}

export function Badge({ variant, size = "sm", children }: BadgeProps) {
  const sizeClasses = size === "lg" ? "px-3.5 py-[7px] text-[12.5px]" : "px-3 py-1.5 text-[11px]";

  return (
    <span
      className={`inline-block rounded-pill font-bold ${sizeClasses} ${VARIANT_CLASSES[variant]}`}
    >
      {children}
    </span>
  );
}
