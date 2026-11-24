import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");

test("console page is keyboard-first review surface", () => {
  const page = readFileSync(join(root, "app/page.tsx"), "utf8");
  assert.match(page, /keydown/);
  assert.match(page, /Batch approve/);
  assert.match(page, /attest/);
  assert.match(page, /review_seconds|timing/);
});

test("no lodge/pay/finalise in console sources", () => {
  const page = readFileSync(join(root, "app/page.tsx"), "utf8");
  assert.doesNotMatch(page, /Lodge|Finalise|Finalize|PayBill/);
});
