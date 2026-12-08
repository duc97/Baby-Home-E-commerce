"use client";

import { useLinkStatus } from "next/link";

/**
 * Put inside a `<Link>`: while the page behind it loads (the data routes stream no loading.js)
 * it renders a marker, and the element to dim styles itself with
 * `has-[[data-pending]]:animate-pulse motion-reduce:animate-none`.
 */
export function PendingHint() {
  const { pending } = useLinkStatus();
  return pending ? <span hidden data-pending /> : null;
}
