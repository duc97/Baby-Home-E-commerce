import assert from "node:assert/strict";
import test from "node:test";
import { ageLabel } from "./age-label.ts";

const t = (key: string, values?: Record<string, number>) =>
  `${key}:${JSON.stringify(values ?? {})}`;

test("a bounded age is a range", () => {
  assert.equal(ageLabel(t, 0, 6), 'range:{"min":0,"max":6}');
});

test("no upper limit reads 'from' the lower one, or any age when that is 0 too", () => {
  assert.equal(ageLabel(t, 12, null), 'from:{"min":12}');
  assert.equal(ageLabel(t, 0, null), "any:{}");
});
