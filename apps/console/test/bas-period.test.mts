import test from "node:test";
import assert from "node:assert/strict";
import { preferredBASPeriodId } from "../app/bas/preferred-period.ts";

test("BAS opens on the busiest quarter", () => {
  const id = preferredBASPeriodId([
    { id: "2026-27-Q2", kind: "quarter", start: "2026-10-01", item_count: 20 },
    { id: "2026-27-M11", kind: "month", start: "2026-11-01", item_count: 30 },
    { id: "2098-99-Q4", kind: "quarter", start: "2099-04-01", item_count: 1 },
  ]);
  assert.equal(id, "2026-27-Q2");
});
