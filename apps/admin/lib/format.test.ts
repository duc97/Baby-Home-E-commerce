import { test } from "node:test";
import assert from "node:assert/strict";
import { toCsv } from "./format.ts";

test("a CSV cell is quoted, and a formula becomes text", () => {
  assert.equal(
    toCsv([
      ['Sữa, "Hipp"', "=1+1"],
      ["-2", "@x", "ok"],
    ]),
    `"Sữa, ""Hipp""","'=1+1"\r\n"'-2","'@x","ok"`,
  );
});
