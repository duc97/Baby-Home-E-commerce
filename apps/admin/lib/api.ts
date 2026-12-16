// The staff API (gateway staff-api listener), reached same-origin through /admin/api/*. Every answer
// is the envelope {success, data, error: {code, message}}; the session lives in HttpOnly cookies only.

import { bytesToB64url, getPasskey } from "./webauthn";

const BASE = "/admin/api/v1/";

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

type Method = "GET" | "POST" | "PATCH";

// `text` is the body as sent: a step-up is bound to its exact bytes, so it is serialized once.
function send(method: Method, path: string, text?: string, stepUp?: string): Promise<Response> {
  return fetch(BASE + path, {
    method,
    credentials: "same-origin",
    cache: "no-store",
    // Every POST/PATCH must say application/json, even an empty `{}` body (else 415).
    headers:
      method === "GET"
        ? undefined
        : { "Content-Type": "application/json", ...(stepUp && { "X-Step-Up": stepUp }) },
    body: text,
  });
}

const bodyText = (method: Method, body?: unknown) =>
  method === "GET" ? undefined : JSON.stringify(body ?? {});

async function parse<T>(res: Response): Promise<T> {
  let env: { success?: boolean; data?: T; error?: { code?: string; message?: string } | null };
  try {
    env = await res.json();
  } catch {
    throw new ApiError(res.status, "UNAVAILABLE", res.statusText || "Unavailable");
  }
  if (!res.ok || !env.success) {
    throw new ApiError(res.status, env.error?.code ?? "UNAVAILABLE", env.error?.message ?? "");
  }
  return env.data as T;
}

/** A call that never refreshes: the sign-in and enrollment ceremonies. */
export async function call<T>(method: Method, path: string, body?: unknown): Promise<T> {
  return parse<T>(await send(method, path, bodyText(method, body)));
}

let refreshing: Promise<string[] | null> | null = null;

/** Renews the 5-minute access cookie from the session cookie: the roles, or null when signed out. */
export function refreshSession(): Promise<string[] | null> {
  refreshing ??= call<{ roles: string[] }>("POST", "auth/refresh")
    .then((d) => d.roles ?? [])
    .catch((e) => {
      if (e instanceof ApiError && e.status === 401) return null;
      throw e;
    })
    .finally(() => {
      refreshing = null;
    });
  return refreshing;
}

export function goToSignIn() {
  const locale = window.location.pathname.split("/")[2] || "vi"; // /admin/<locale>/...
  // A full page load on purpose: called outside React (from api()), and it drops every page's state.
  // eslint-disable-next-line @next/next/no-location-assign-relative-destination
  window.location.assign(`/admin/${locale}/sign-in`);
}

/**
 * One passkey signature for one dangerous write (docs/admin-security-plan.html P2), bound to the method, the path and the
 * hash of the body bytes; the id goes back in X-Step-Up on that very request.
 */
async function stepUp(method: Method, path: string, text: string): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  const begun = await api<{ id: string; options: { publicKey: Record<string, unknown> } }>(
    "POST",
    "auth/step-up/begin",
    {
      method,
      path: BASE + path,
      bodyHash: bytesToB64url(digest),
    },
  );
  await api("POST", "auth/step-up/finish", {
    id: begun.id,
    credential: await getPasskey(begun.options),
  });
  return begun.id;
}

/**
 * A staff call. A 401 means the access token expired (or the session ended): refresh once and
 * retry — safe for writes too, since the 401 comes before anything is done — else go to sign-in.
 */
export async function api<T>(method: Method, path: string, body?: unknown): Promise<T> {
  const text = bodyText(method, body);
  let res = await send(method, path, text);
  if (res.status === 401) {
    const roles = await refreshSession().catch(() => null);
    if (roles) res = await send(method, path, text);
    if (res.status === 401) goToSignIn();
  }
  // A dangerous write is refused until it carries a passkey signature: ask for one and send the same bytes again.
  if (
    res.status === 403 &&
    text !== undefined &&
    (
      await res
        .clone()
        .json()
        .catch(() => null)
    )?.error?.code === "STEP_UP_REQUIRED"
  ) {
    res = await send(method, path, text, await stepUp(method, path, text));
  }
  return parse<T>(res);
}
