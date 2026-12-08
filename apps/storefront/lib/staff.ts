"use client";

import { useEffect, useState } from "react";
import { useSession } from "@/lib/session-store";

/**
 * True when the signed-in shopper holds a staff role, so the menu can show the link to /admin. Only a hint:
 * /admin asks for its own passkey sign-in and the staff API re-checks the role on every call. Any failure reads
 * as "not staff" (the link is a convenience, never needed to sign in).
 */
export function useIsStaff(): boolean {
  const status = useSession((s) => s.status);
  const [staff, setStaff] = useState(false);

  useEffect(() => {
    if (status !== "signed-in") return;
    let live = true;
    fetch("/api/v1/me/staff", { credentials: "same-origin" })
      .then((r) => (r.ok ? r.json() : null))
      .then((b: { data?: { staff?: boolean } } | null) => live && setStaff(b?.data?.staff === true))
      .catch(() => live && setStaff(false));
    return () => {
      live = false;
    };
  }, [status]);

  return status === "signed-in" && staff; // signing out hides the link at once
}
