import { test } from "node:test";
import assert from "node:assert/strict";
import { b64urlToBytes, bytesToB64url, creationOptions } from "./webauthn.ts";

test("base64url round-trips every padding length and the url-safe characters", () => {
  for (const bytes of [[], [0xfb], [0xfb, 0xff], [0xfb, 0xff, 0x3e], [0, 1, 2, 3, 250, 251, 252]]) {
    const s = bytesToB64url(new Uint8Array(bytes));
    assert.doesNotMatch(s, /[+/=]/);
    assert.deepEqual([...b64urlToBytes(s)], bytes);
  }
  assert.equal(bytesToB64url(new Uint8Array([0xfb, 0xff])), "-_8");
});

test("creationOptions decodes challenge, user id and excluded ids, and keeps the rest", () => {
  const o = creationOptions({
    publicKey: {
      challenge: "AQID",
      rp: { id: "localhost", name: "x" },
      user: { id: "BAU", name: "n", displayName: "d" },
      excludeCredentials: [{ type: "public-key", id: "Bg" }],
    },
  });
  assert.deepEqual([...new Uint8Array(o.challenge as ArrayBuffer)], [1, 2, 3]);
  assert.deepEqual([...new Uint8Array(o.user.id as ArrayBuffer)], [4, 5]);
  assert.deepEqual([...new Uint8Array(o.excludeCredentials![0].id as ArrayBuffer)], [6]);
  assert.equal(o.rp.id, "localhost");
});
