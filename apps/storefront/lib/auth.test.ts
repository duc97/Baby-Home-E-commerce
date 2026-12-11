import assert from "node:assert/strict";
import { afterEach, describe, it, mock } from "node:test";
import {
  hasSession,
  onSessionChange,
  refresh,
  refreshMark,
  requestOtp,
  signOut,
  TERMS_VERSION,
  validName,
  validPassword,
  verifyOtp,
  type SessionEvent,
} from "./auth.ts";

const answer = (status: number, body: unknown = {}, headers: Record<string, string> = {}) =>
  mock.method(
    globalThis,
    "fetch",
    async () => new Response(JSON.stringify(body), { status, headers }),
  );

function events(): SessionEvent[] {
  const seen: SessionEvent[] = [];
  const off = onSessionChange((e) => seen.push(e));
  afterEach(off);
  return seen;
}

describe("refresh", () => {
  afterEach(() => mock.restoreAll());

  it("sends one request for callers that waited on the same expired token", async () => {
    const fetch = answer(200, { success: true, data: {} });
    const since = refreshMark();
    const results = await Promise.all([refresh(since), refresh(since), refresh(since)]);

    assert.deepEqual(results, ["ok", "ok", "ok"]);
    assert.equal(fetch.mock.callCount(), 1);
    const [url, init] = fetch.mock.calls[0].arguments as [string, RequestInit];
    assert.equal(url, "/api/v1/auth/refresh");
    assert.equal(init.body, "{}");
    assert.equal((init.headers as Record<string, string>)["Content-Type"], "application/json");
  });

  it("sends nothing when another tab rotated the session meanwhile", async () => {
    const fetch = answer(200, { success: true, data: {} });
    const since = refreshMark();
    const otherTab = new BroadcastChannel("nhabe-auth");
    otherTab.postMessage({ type: "refreshed", at: since + 1_000_000 });
    otherTab.close();
    // Wait for the message itself, not a fixed time: a busy machine delivers it late.
    for (const end = Date.now() + 5_000; refreshMark() < since + 1_000_000 && Date.now() < end;) {
      await new Promise((r) => setTimeout(r, 5));
    }

    assert.equal(await refresh(since), "ok");
    assert.equal(fetch.mock.callCount(), 0);
  });

  it("never retries a refresh that got no answer", async () => {
    const fetch = mock.method(globalThis, "fetch", async () => Promise.reject(new TypeError("x")));
    assert.equal(await refresh(refreshMark()), "unavailable");
    assert.equal(fetch.mock.callCount(), 1);
  });

  it("keeps the session on a 503", async () => {
    const seen = events();
    answer(503, { success: false, error: { code: "UNAVAILABLE" } });
    assert.equal(await refresh(refreshMark()), "unavailable");
    assert.deepEqual(seen, []);
  });

  it("signs out on a 401 from the refresh endpoint", async () => {
    const seen = events();
    answer(401, { success: false, error: { code: "UNAUTHENTICATED" } });
    assert.equal(await refresh(refreshMark()), "signed-out");
    assert.deepEqual(seen, ["signed-out"]);
  });
});

describe("sign-in and sign-out", () => {
  afterEach(() => mock.restoreAll());

  it("verify sends the terms version and the mode and announces the sign-in", async () => {
    const seen = events();
    const fetch = answer(200, { success: true, data: { userId: "u1", isNew: false } });
    const r = await verifyOtp("req", "0912345678", "123456", "signup");

    assert.deepEqual(r, { ok: true, data: { userId: "u1", isNew: false } });
    const body = JSON.parse((fetch.mock.calls[0].arguments[1] as RequestInit).body as string);
    assert.deepEqual(body, {
      requestId: "req",
      phone: "0912345678",
      otp: "123456",
      termsVersion: TERMS_VERSION,
      mode: "signup",
    });
    assert.deepEqual(seen, ["signed-in"]);
  });

  it("signup verify carries the trimmed name and the password; login carries neither", async () => {
    answer(200, { success: true, data: { userId: "u1", isNew: true } });
    const f = globalThis.fetch as unknown as ReturnType<typeof mock.method>;
    await verifyOtp("r", "09", "123456", "signup", { fullName: " Lan ", password: "0123456789" });
    const body = (i: number) =>
      JSON.parse((f.mock.calls[i].arguments[1] as RequestInit).body as string);
    assert.equal(body(0).fullName, "Lan");
    assert.equal(body(0).password, "0123456789");
    await verifyOtp("r", "09", "123456", "login");
    assert.equal("password" in body(1), false);
    assert.equal("fullName" in body(1), false);
  });

  it("reset sends the new password and does not announce a sign-in", async () => {
    const seen = events();
    const fetch = answer(200, { success: true, data: { reset: true } });
    const r = await verifyOtp("r", "09", "123456", "reset", { password: "0123456789" });
    assert.deepEqual(r, { ok: true, data: { reset: true } });
    const body = JSON.parse((fetch.mock.calls[0].arguments[1] as RequestInit).body as string);
    assert.equal(body.mode, "reset");
    assert.equal(body.password, "0123456789");
    assert.equal("fullName" in body, false);
    assert.deepEqual(seen, []);
  });

  it("passes the error code and Retry-After on", async () => {
    answer(429, { success: false, error: { code: "RATE_LIMITED" } }, { "Retry-After": "30" });
    assert.deepEqual(await verifyOtp("req", "0912345678", "000000", "login"), {
      ok: false,
      code: "RATE_LIMITED",
      retryAfter: 30,
    });
  });

  it("a logout that failed keeps the shopper signed in", async () => {
    const seen = events();
    answer(503, { success: false, error: { code: "UNAVAILABLE" } });
    assert.equal((await signOut()).ok, false);
    assert.deepEqual(seen, []);
  });

  it("a body that is not JSON is UNAVAILABLE", async () => {
    mock.method(globalThis, "fetch", async () => new Response("<html>", { status: 502 }));
    assert.deepEqual(await signOut(), { ok: false, code: "UNAVAILABLE", retryAfter: undefined });
  });
});

describe("hasSession", () => {
  afterEach(() => Reflect.deleteProperty(globalThis, "document"));

  it("is the CSRF cookie", () => {
    assert.equal(hasSession(), false); // no document: the server
    Object.assign(globalThis, { document: { cookie: "a=1; __Host-csrf=tok; b=2" } });
    assert.equal(hasSession(), true);
    Object.assign(globalThis, { document: { cookie: "x__Host-csrf=tok" } });
    assert.equal(hasSession(), false);
  });
});

describe("requestOtp", () => {
  afterEach(() => mock.restoreAll());
  const sent = async (mode: "login" | "signup" | "reset", password?: string) => {
    const fetch = answer(200, { success: true, data: { requestId: "r" } });
    await requestOtp("09", "tok", mode, password);
    return JSON.parse((fetch.mock.calls[0].arguments[1] as RequestInit).body as string);
  };

  it("login sends the password, signup and reset never do", async () => {
    assert.deepEqual(await sent("login", "0123456789"), {
      phone: "09",
      captchaToken: "tok",
      mode: "login",
      password: "0123456789",
    });
    assert.equal("password" in (await sent("signup", "0123456789")), false);
    assert.equal("password" in (await sent("reset", "0123456789")), false);
  });
});

describe("validators", () => {
  it("password is 10 to 128 characters, nothing else", () => {
    assert.equal(validPassword("123456789"), false);
    assert.equal(validPassword("1234567890"), true);
    assert.equal(validPassword("a".repeat(128)), true);
    assert.equal(validPassword("a".repeat(129)), false);
  });

  it("name is 1 to 100 characters after trim", () => {
    assert.equal(validName("   "), false);
    assert.equal(validName(" Lan "), true);
    assert.equal(validName("a".repeat(100)), true);
    assert.equal(validName("a".repeat(101)), false);
  });
});
