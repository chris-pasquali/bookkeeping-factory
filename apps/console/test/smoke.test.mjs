import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");

test("console page is keyboard-first review surface", () => {
  const page = readFileSync(join(root, "app/page.tsx"), "utf8");
  const layout = readFileSync(join(root, "app/layout.tsx"), "utf8");
  assert.match(page, /keydown/);
  assert.match(page, /Batch approve/);
  assert.match(page, /attest/);
  assert.match(page, /review_seconds|timing/);
  assert.match(page, /Select all clean/);
  assert.match(page, /Save & re-check/);
  assert.match(page, /Query client/);
  assert.match(page, /make demo/);
  assert.doesNotMatch(page, /make scorecard/);
  assert.match(layout, /x\/space select/);
  assert.match(layout, /e edit/);
  assert.match(layout, /r reject/);
  assert.match(layout, /Cmd\/Ctrl\+Enter approve/);
  assert.doesNotMatch(layout, /space open/);
  assert.match(page, /Australia\/Sydney/);
  const css = readFileSync(join(root, "app/globals.css"), "utf8");
  assert.match(css, /pre\.paper/);
  assert.match(page, /NEXT_PUBLIC_FACTORY_API_TOKEN/);
  assert.match(page, /Document says/);
  assert.match(page, /Draft only/);
  assert.match(page, /fraud-badge/);
  assert.match(page, /fraud-override/);
  assert.match(page, /CHK-FRAUD-BANK/);
  assert.match(page, /fraud-panel/);
  assert.match(page, /data-testid="derivations"/);
  assert.match(page, /Checked derivations/);
  assert.match(page, /\/derivations/);
  assert.doesNotMatch(page, /function expectedGST/);
  assert.doesNotMatch(page, /Math\.round\(value \/ 10\)/);
});

test("no lodge/pay/finalise in console sources", () => {
  const page = readFileSync(join(root, "app/page.tsx"), "utf8");
  const playbooks = readFileSync(join(root, "app/playbooks/page.tsx"), "utf8");
  assert.doesNotMatch(page, /Lodge|Finalise|Finalize|PayBill/);
  assert.doesNotMatch(playbooks, /Lodge|Finalise|Finalize|PayBill/);
  assert.match(playbooks, /playbook-version/);
  assert.match(playbooks, /registered agent/);
  assert.match(playbooks, /not a lodgement/);
  assert.match(playbooks, /Australia\/Sydney/);
});
