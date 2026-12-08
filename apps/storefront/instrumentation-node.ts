import { readFileSync } from "node:fs";

const MIN_EDGE_SECRET_BYTES = 32; // the gateway ignores a shorter one (ratelimit.Secrets)

export function checkSettings() {
  for (const name of ["GATEWAY_URL", "STOREFRONT_EDGE_SECRET_FILE"]) {
    if (!process.env[name]) throw new Error(`${name} is not set`);
  }
  const file = process.env.STOREFRONT_EDGE_SECRET_FILE!;
  if (Buffer.byteLength(readFileSync(file, "utf8").trim()) < MIN_EDGE_SECRET_BYTES) {
    throw new Error(`STOREFRONT_EDGE_SECRET_FILE holds fewer than ${MIN_EDGE_SECRET_BYTES} bytes`);
  }
}
