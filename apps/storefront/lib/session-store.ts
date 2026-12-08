import { create } from "zustand";
import { ViewerQuery } from "@/lib/api/queries";
import { hasSession, onSessionChange, refresh, refreshMark } from "@/lib/auth";
import { gql } from "@/lib/gql";

// "unknown" until the first check after mount: the server cannot see the session (the refresh
// cookie never reaches it), so the first client render must match its anonymous-looking one.
export type SessionStatus = "unknown" | "anonymous" | "signed-in";

interface SessionState {
  status: SessionStatus;
  /** Asks the gateway who is signed in, refreshing once if the access cookie has expired. */
  check: () => Promise<void>;
}

export const useSession = create<SessionState>()((set) => ({
  status: "unknown",
  check: async () => {
    if (!hasSession()) return set({ status: "anonymous" });
    const since = refreshMark();
    try {
      let viewer = (await gql(ViewerQuery, {})).viewer;
      // The access cookie expires with its token, so an expired one reads as anonymous, not an error.
      if (!viewer) {
        const r = await refresh(since);
        if (r === "unavailable") return set({ status: "signed-in" }); // keep what the cookie says
        if (r === "ok") viewer = (await gql(ViewerQuery, {})).viewer;
      }
      set({ status: viewer ? "signed-in" : "anonymous" });
    } catch {
      set({ status: hasSession() ? "signed-in" : "anonymous" }); // gateway down: trust the cookie
    }
  },
}));

if (typeof window !== "undefined") {
  onSessionChange((e) =>
    useSession.setState({ status: e === "signed-in" ? "signed-in" : "anonymous" }),
  );
}
