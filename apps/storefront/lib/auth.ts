// The browser side of the shopper's session (docs/frontend-steps.html bước 3.4b, backend B4.3–B4.4).
// Every call is same-origin: in dev next.config.ts rewrites /api/* to the gateway, in production
// Envoy routes it there. Tokens live in HttpOnly cookies; scripts only ever read the CSRF cookie.

const AUTH_PATH = "/api/v1/auth";
const CSRF_COOKIE = "__Host-csrf";

/** The terms text the sign-in screen shows; verify sends it. Bump together with the text. */
export const TERMS_VERSION = "2026-09-01";

export type SessionEvent = "signed-in" | "signed-out";
type Message = { type: "refreshed"; at: number } | { type: SessionEvent };

/** When this browser (any tab) last rotated the session. */
let refreshedAt = 0;
const listeners = new Set<(e: SessionEvent) => void>();
const channel = typeof BroadcastChannel === "undefined" ? null : new BroadcastChannel("nhabe-auth");
(channel as { unref?: () => void } | null)?.unref?.(); // Node only (tests): don't keep the process alive
channel?.addEventListener("message", (e: MessageEvent<Message>) => {
  if (e.data.type === "refreshed") refreshedAt = Math.max(refreshedAt, e.data.at);
  else listeners.forEach((l) => l(e.data.type as SessionEvent));
});

function announce(m: Message) {
  if (m.type !== "refreshed") listeners.forEach((l) => l(m.type as SessionEvent));
  channel?.postMessage(m);
}

/** Calls `listener` when this or another tab signs in or out. Returns the unsubscribe. */
export function onSessionChange(listener: (e: SessionEvent) => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** The CSRF cookie's value, which every mutation echoes in X-CSRF-Token. */
export function csrfToken(): string | undefined {
  if (typeof document === "undefined") return undefined;
  const prefix = `${CSRF_COOKIE}=`;
  return document.cookie
    .split("; ")
    .find((c) => c.startsWith(prefix))
    ?.slice(prefix.length);
}

/**
 * Whether this browser holds a session. The CSRF cookie lives exactly as long as the refresh
 * cookie and is cleared with it, while the access cookie is gone every 15 minutes.
 */
export function hasSession(): boolean {
  return Boolean(csrfToken());
}

let queue: Promise<unknown> = Promise.resolve();
async function withRefreshLock<T>(fn: () => Promise<T>): Promise<T> {
  if (typeof navigator !== "undefined" && navigator.locks) {
    return await navigator.locks.request("auth-refresh", fn);
  }
  // shortcut: without Web Locks only this tab is serialized; every browser we support has them.
  const run = queue.then(fn, fn);
  queue = run.catch(() => undefined);
  return run;
}

function postJSON(path: string, body: unknown): Promise<Response> {
  return fetch(path, {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
}

export type RefreshResult = "ok" | "signed-out" | "unavailable";

/** `refreshedAt` now: pass it to `refresh` for a request that goes out at this moment. */
export function refreshMark(): number {
  return refreshedAt;
}

/**
 * Rotates the session, one tab at a time. `since` is `refreshMark()` as it was when the caller's
 * request went out: if anyone rotated after that, the cookies are already new and nothing is sent.
 * Never retried: a lost answer after the server rotated would make a retry reuse the old token,
 * which the backend takes for theft and revokes the whole family (B4.3). Only a 401 from the
 * refresh endpoint itself means "sign in again"; anything else leaves the session as it is.
 */
export function refresh(since: number = refreshedAt): Promise<RefreshResult> {
  return withRefreshLock(async () => {
    if (refreshedAt > since) return "ok";
    let res: Response;
    try {
      res = await postJSON(`${AUTH_PATH}/refresh`, {});
    } catch {
      return "unavailable";
    }
    if (res.status === 401) {
      announce({ type: "signed-out" });
      return "signed-out";
    }
    if (!res.ok) return "unavailable";
    refreshedAt = Math.max(Date.now(), refreshedAt + 1);
    announce({ type: "refreshed", at: refreshedAt });
    return "ok";
  });
}

/** The answer of a REST auth endpoint: its data, or its error code (UNREACHABLE: no answer). */
export type AuthResult<T> =
  { ok: true; data: T } | { ok: false; code: string; retryAfter?: number };

type Envelope<T> = { success?: boolean; data?: T; error?: { code?: string } };

async function authCall<T>(path: string, body: unknown): Promise<AuthResult<T>> {
  let res: Response;
  try {
    res = await postJSON(`${AUTH_PATH}${path}`, body);
  } catch {
    return { ok: false, code: "UNREACHABLE" };
  }
  const env = (await res.json().catch(() => null)) as Envelope<T> | null;
  if (res.ok && env?.success) return { ok: true, data: env.data as T };
  return {
    ok: false,
    code: env?.error?.code ?? "UNAVAILABLE",
    retryAfter: Number(res.headers.get("Retry-After")) || undefined,
  };
}

/** What a code is for: "login" (password checked first), "signup" (creates the account) or "reset" (new password, no session). */
export type AuthMode = "login" | "signup" | "reset";

export const PASSWORD_MIN = 10;
export const PASSWORD_MAX = 128;
export const NAME_MAX = 100;

/** The server's whole password rule: length only. Checked first so a shopper never burns a code on it. */
export const validPassword = (p: string) => p.length >= PASSWORD_MIN && p.length <= PASSWORD_MAX;
export const validName = (n: string) => n.trim().length >= 1 && n.trim().length <= NAME_MAX;

/** Sends a code to `phone`. `captchaToken` is single-use: get a new one for every call. `password` is for "login" only. */
export function requestOtp(phone: string, captchaToken: string, mode: AuthMode, password?: string) {
  return authCall<{ requestId: string }>("/otp/request", {
    phone,
    captchaToken,
    mode,
    ...(mode === "login" && { password }),
  });
}

/**
 * Finishes the flow with the code. "login"/"signup" set the session cookies; "reset" sets none
 * (`extra.password` is then the new password). "signup" also needs `fullName` and `password`.
 */
export async function verifyOtp(
  requestId: string,
  phone: string,
  otp: string,
  mode: AuthMode,
  extra: { fullName?: string; password?: string } = {},
) {
  const r = await authCall<{ userId: string; isNew: boolean } | { reset: true }>("/otp/verify", {
    requestId,
    phone,
    otp,
    termsVersion: TERMS_VERSION,
    mode,
    ...(mode === "signup" && { fullName: extra.fullName?.trim() }),
    ...(mode !== "login" && { password: extra.password }),
  });
  if (r.ok && mode !== "reset") {
    refreshedAt = Math.max(Date.now(), refreshedAt + 1);
    announce({ type: "signed-in" });
  }
  return r;
}

/** Revokes the session. Not ok (e.g. UNAVAILABLE) means it was not revoked and the cookies remain. */
export async function signOut() {
  const r = await authCall<Record<string, never>>("/logout", {});
  if (r.ok) announce({ type: "signed-out" });
  return r;
}
