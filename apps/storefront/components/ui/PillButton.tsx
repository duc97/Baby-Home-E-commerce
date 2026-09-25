import type { ButtonHTMLAttributes } from "react";

interface PillButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  active?: boolean;
}

/**
 * `.pill-btn`/`.pill-btn.active` from _prototype — age filters here, and
 * (known ahead of time, not speculative) sort/filter toggles on the
 * catalog page next in bước 1.6.
 */
export function PillButton({ active = false, className = "", ...props }: PillButtonProps) {
  return (
    <button
      type="button"
      className={`rounded-pill border px-[18px] py-2.5 text-sm font-bold transition-transform duration-200 hover:-translate-y-0.5 ${
        active ? "border-coral bg-coral text-white" : "border-border bg-white text-label"
      } ${className}`}
      {...props}
    />
  );
}
