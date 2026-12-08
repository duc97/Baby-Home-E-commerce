import assert from "node:assert/strict";
import test from "node:test";
import { searchQuery } from "./search-query.ts";

test("trims, and counts characters not bytes", () => {
  assert.equal(searchQuery("  sữa  "), "sữa");
  assert.equal(searchQuery("ứa"), "ứa");
  assert.equal(searchQuery("😀😀"), "😀😀");
});

test("bounds are 2 to 100", () => {
  assert.equal(searchQuery("a"), null);
  assert.equal(searchQuery("   "), null);
  assert.equal(searchQuery("ab"), "ab");
  assert.equal(searchQuery("ệ".repeat(100)), "ệ".repeat(100));
  assert.equal(searchQuery("ệ".repeat(101)), null);
});

test("control characters make a query invalid", () => {
  assert.equal(searchQuery("su\u0000a"), null);
  assert.equal(searchQuery("su\na"), null);
});

test("missing or repeated parameters are not queries", () => {
  assert.equal(searchQuery(undefined), null);
  assert.equal(searchQuery(["ab", "cd"]), null);
});
