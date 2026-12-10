import test from "node:test";
import assert from "node:assert/strict";
import { preferredPeriodId } from "../app/playbooks/preferred-period.ts";

test("opens on the quarter that holds the most documents", () => {
  const id = preferredPeriodId([
    { id: "2026-27-Q2", start: "2026-10-01", item_count: 10 },
    { id: "2098-99-Q4", start: "2099-04-01", item_count: 1 },
  ]);
  assert.equal(id, "2026-27-Q2");
});

test("a tie keeps the later quarter", () => {
  const id = preferredPeriodId([
    { id: "2026-27-Q1", start: "2026-07-01", item_count: 3 },
    { id: "2026-27-Q2", start: "2026-10-01", item_count: 3 },
  ]);
  assert.equal(id, "2026-27-Q2");
});

test("a single quarter is that quarter", () => {
  assert.equal(
    preferredPeriodId([{ id: "2026-27-Q2", start: "2026-10-01", item_count: 8 }]),
    "2026-27-Q2",
  );
});

test("an empty list selects nothing", () => {
  assert.equal(preferredPeriodId([]), "");
  assert.equal(preferredPeriodId(undefined), "");
});
