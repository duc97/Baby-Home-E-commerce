import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

function keys(o: Record<string, unknown>, prefix = ""): string[] {
  return Object.entries(o).flatMap(([k, v]) =>
    v && typeof v === "object"
      ? keys(v as Record<string, unknown>, `${prefix}${k}.`)
      : [`${prefix}${k}`],
  );
}

const load = (l: string) =>
  JSON.parse(readFileSync(new URL(`../messages/${l}.json`, import.meta.url), "utf8"));

test("vi and en have the same message keys", () => {
  assert.deepEqual(keys(load("vi")).sort(), keys(load("en")).sort());
});
