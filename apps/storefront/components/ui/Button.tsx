import type { ButtonHTMLAttributes, ComponentProps, ReactNode } from "react";
import { Link } from "@/i18n/navigation";

export type ButtonVariant = "primary" | "outline" | "soft" | "dashed" | "plain";
export type ButtonSize = "md" | "sm";

const VARIANT_CLASSES: Record<ButtonVariant, string> = {
  primary: "bg-coral text-white shadow-coral hover:text-white",
  outline: "border-2 border-coral bg-white text-coral",
  soft: "border border-border bg-cream text-label hover:bg-pink",
  dashed: "border border-dashed border-add-accent bg-white text-coral",
  plain: "bg-transparent px-3.5 text-muted-4 hover:text-coral-dark",
};

/**
 * Shared by both variants below — `_prototype` applied the exact same
 * `.btn`/`.btn-*` classes to both `<a>` (navigation) and `<button>` (form
 * submit / JS action) tags. Rendering the wrong element for the job
 * (a `<button>` wrapping a `<Link>`, or vice versa) is a real nested-
 * interactive-element bug, same class as the one fixed in ProductCard — so
 * this is two thin components over one class builder, not one polymorphic
 * component with an `asChild` escape hatch.
 */
export function buttonClasses(
  variant: ButtonVariant = "primary",
  size: ButtonSize = "md",
  block = false,
  className = "",
) {
  const sizeClasses = size === "sm" ? "px-5 py-2.5 text-sm" : "px-7 py-3.5 text-[15px]";
  return `inline-flex items-center justify-center gap-2 rounded-pill font-body font-bold transition-transform duration-200 hover:-translate-y-0.5 ${sizeClasses} ${VARIANT_CLASSES[variant]} ${block ? "w-full" : ""} ${className}`;
}

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  block?: boolean;
}

/** Real `<button>` — form submit or a JS action, never navigation. */
export function Button({
  variant = "primary",
  size = "md",
  block = false,
  className = "",
  ...props
}: ButtonProps) {
  return <button className={buttonClasses(variant, size, block, className)} {...props} />;
}

interface LinkButtonProps extends ComponentProps<typeof Link> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  block?: boolean;
  className?: string;
  children?: ReactNode;
}

/** Styled like `Button` but renders a real `<Link>` — for CTAs that navigate. */
export function LinkButton({
  variant = "primary",
  size = "md",
  block = false,
  className = "",
  ...props
}: LinkButtonProps) {
  return <Link className={buttonClasses(variant, size, block, className)} {...props} />;
}
