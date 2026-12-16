import "server-only";
import { readFileSync } from "node:fs";
import { isIP } from "node:net";
import { headers } from "next/headers";
import { request, type TypedDocumentString } from "@nhabe/api-client";

// The gateway over the internal network, never through the CDN (docs/backend-plan.html §3).
// Server-only: the edge secret below must not reach the browser, which `server-only` enforces.
const URL = process.env.GATEWAY_URL ?? "http://127.0.0.1:8081/api/graphql";
// Longer than the gateway's own 800 ms per catalog call; an estimate until B11 measures it.
const TIMEOUT_MS = 1500;

let edgeSecret: string | undefined; // read once, like the gateway: restart after rotating it
function secret(): string {
  const file = process.env.STOREFRONT_EDGE_SECRET_FILE;
  return (edgeSecret ??= file ? readFileSync(file, "utf8").trim() : "");
}

/**
 * Runs a registered query for the request being rendered. It passes the shopper's IP on with the
 * shared X-Edge-Secret, which is what makes the gateway rate limit shoppers apart instead of
 * counting every page render as this container (docs/backend-plan.html §6.2). Never cached: a price
 * rendered at build time would be a stale price.
 */
export async function gateway<R, V>(document: TypedDocumentString<R, V>, variables: V): Promise<R> {
  // Only an address is passed on. The header must come from Envoy, which overwrites it on every
  // route to the storefront (docs/backend-plan.html §6.4): a storefront anyone can reach directly
  // would let a shopper pick their own rate-limit bucket.
  const ip = (await headers()).get("cf-connecting-ip");
  const edgeSecret = secret();
  return request(URL, document, variables, {
    cache: "no-store",
    signal: AbortSignal.timeout(TIMEOUT_MS),
    headers:
      ip && isIP(ip) && edgeSecret
        ? { "CF-Connecting-IP": ip, "X-Edge-Secret": edgeSecret }
        : undefined,
  });
}
