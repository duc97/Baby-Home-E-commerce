import type { HTMLAttributes } from "react";

interface CardProps extends HTMLAttributes<HTMLDivElement> {
  padded?: boolean;
}

export function Card({ padded = false, className = "", ...props }: CardProps) {
  return (
    <div
      className={`rounded-lg bg-white shadow-md ${padded ? "p-[clamp(20px,2.5vw,30px)]" : ""} ${className}`}
      {...props}
    />
  );
}
