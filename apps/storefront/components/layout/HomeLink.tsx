"use client";

import type { ReactNode } from "react";
import { Link } from "@/i18n/navigation";

/** Link to the home page that also scrolls to the top: Next does not when the page is already home. */
export function HomeLink({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <Link href="/" className={className} onClick={() => window.scrollTo({ top: 0 })}>
      {children}
    </Link>
  );
}
