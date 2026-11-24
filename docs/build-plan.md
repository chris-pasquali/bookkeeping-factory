# Build plan — Ezyiah-style bookkeeping automation (hybrid)

Status: v0.1 · Date: 2026-11-24 · For: Chris  
Decisions: [`project-context.md`](./project-context.md) · Review: [`ezyiah-vs-factory-review.md`](./ezyiah-vs-factory-review.md) · Design: [`bookkeeping-factory/`](./bookkeeping-factory/)

> No code in this document. Plan only. Effort is engineering shape (components, invasiveness), not calendar estimates.

---

## 1. Product scope — what “similar to Ezyiah” means under hybrid

**Locked shape (Chris, 2026-11-24):** hybrid. Phase 1 is **Xero-first automation** (AP extraction, GST review, BAS prep). Later phases add **our own ledger** and **bank reconciliation via live feeds / CDR**. Audience: own books first, schema multi-client from day one. Private tool first; productise later. All eleven Tier A locks. Inference: small local, heavy AU cloud.

| Outcome Chris wants (Ezyiah-like) | How hybrid delivers it | Not how |
|---|---|---|
| AI codes / clears backlog | Own ledger + feeds/CDR in later phases; Xero bank-rule assist as a bridge | Clone Ezyiah’s SaaS ledger in Phase 1; scrape Xero recon UI |
| Receipt / bill matching | Phase 1 AP extraction into Xero drafts | Client-facing billing product |
| BAS / tax-ready reports | Phase 1 `bas_prep` working papers; human lodges | Auto-lodge |
| AI Memory (learn corrections) | Per-client rules + exemplars from day one | Fine-tune on client data |
| Accountant review before anything leaves | Batch approval + registered-agent sign-off | “AI replaces accountant” |
| Multi-entity | `client_id` + entity files from day one; multi-entity UX hardens in Phase 2+ | Single-tenant rewrite later |

**Similar to Ezyiah** = same *outcomes and review posture*, not the same *architecture on day one*. Phase 1 is the factory control plane beside Xero (where the API is clean). Later phases converge toward Ezyiah’s “own books + recon” claim without abandoning the Checks Engine, Tier A locks, or provenance.

**In scope Phase 1:** Xero private app; `ap_extraction`, `gst_review`, `bas_prep`; TFN vault + gateway fail; consent artefacts; Operator Console review queue; obligation calendar for BAS; APP 1.7 disclosure generated from config.

**Out of scope forever (or until Chris unlocks):** lodge/pay/finalise; ATO portal automation; award interpretation; training on client data; holding agent credentials.

**Out of Phase 1:** own double-entry ledger, live bank recon, payroll/STP/Payday Super case types, Xero partner certification, multi-operator polish beyond one pilot operator + one agent reviewer.

---

## 2. Phased roadmap

Rough effort: **S** = thin spike / few components · **M** = one pack + connectors · **L** = new subsystem (ledger or CDR) · **XL** = product + payroll + scale.

### Phase 0 — Spike (prove extraction + review pay)
**Build:** read-only Xero + stage one draft bill + PDF; VLM/OCR on ~100 AU invoices; six Checks Engine checks; ABN Lookup mirror; TFN tokeniser + gateway detector; crude review queue timed.

**Exit:** measured field accuracy vs hand labels; seeded errors all caught; median human seconds/item **&lt; 10**; one draft bill in Xero with provenance; **zero** TFNs outside vault in the test corpus.

**Effort:** S–M.

### Phase 1 — MVP Xero-first (1–3 pilot entity files)
**Build (reuse factory design §18):** Temporal orchestration; case types `ap_extraction` / `gst_review` / `bas_prep`; Checks Engine (invoice, GST, duplicate, BAS cross-foot, TB); roles intaker/extractor/coder/preparer/explainer; router R→T3 with residency→consent→cost; Operator Console (batch approve + attestation + BAS pack “record lodgement”); learning loop (corrections → candidate rules); 7-year evidence store; consent + engagement templates; QMS pack export.

**Exit:**
1. Full month of AP for pilot files end-to-end.
2. One complete BAS pack reviewed and handed off — factory never able to lodge.
3. Median human seconds/item **&lt; 8**.
4. Rule hit rate **&gt; 60%** by month 3 on one pilot.
5. Conformance kit: **zero** Tier A methods/scopes.
6. Store scanner: **zero** TFNs outside vault.
7. Every item → source doc + named approver.
8. Named registered agent has signed off Tier A/B/C + consent wording (person still TBD — see §7).
9. Correction rate trending down; obligation calendar hits a real BAS deadline.

**Effort:** M–L (control plane + bookkeeping pack; no own ledger yet).

### Phase 2 — Bank assist + practice surfaces
**Build:** Xero **bank-rule generation** (safe bridge while Xero API still blocks recon); optional MYOB connector if clients need it; case types `expense_receipts`, `month_end`, `anomaly_scan`, `onboarding`; client portal for `AwaitingClient`; multi-user roles; self-hosted inference for personal-data paths as volume grows.

**Exit:** bank-rule proposals accepted in Xero with measured coding lift; two operators can run the queue with separation of duties; new-client lockdown + risk-weighted sampling live.

**Effort:** M.

### Phase 3 — Own ledger + live recon (Ezyiah convergence)
**Build:** factory-owned double-entry ledger (multi-entity charts); ingest via **CDR representative/OSP or aggregator** (not Xero unreconciled lines); AI coding + “no-rules” residual path with Checks Engine always authoritative on arithmetic; bank recon against own books; tax-ready report set (P&amp;L, BS, TB, GL, BAS worksheet, etc.) with one-click pack export; optional write-back of posted summaries to Xero for clients who keep Xero as reporting shell.

**Exit:** backlog of ≥1 month of feed lines coded + reconciled on own ledger with human sign-off; export pack accountant-ready; CDR/APP deletion lineage on derived rules; dual-run period where Xero drafts and own ledger agree within tolerance.

**Effort:** L–XL (new SoR + accreditation/contracting).

### Phase 4 — Payroll / scale (if productising)
**Build:** `payroll_prep` / `super_prep` (self-hosted only; no award interpretation); year-end papers; product certification path if Q3 moves to sell; 100+ clients, GPU economics.

**Exit:** Payday Super calendar correct on national holiday rule; registered-agent attestation on every pay-adjacent pack; still **no** STP lodge from the factory.

**Effort:** XL.

---

## 3. Architecture and stack (reuse factory design)

Keep the factory control plane; change **when** the system of record is “ours.”

| Layer | Choice | Why |
|---|---|---|
| Control plane / runners | Go | Carried; durable workers |
| Operator Console / Control Panel | TypeScript (Next.js) | Keyboard-first review is the economic case |
| Orchestration | Temporal | Approvals and statutory waits |
| LLM gateway | LiteLLM + our wrapper | TFN fail, residency, consent before cost |
| Checks Engine | Go, exact decimals | LLM never does maths |
| BAS / period math | Versioned containers per income year | Reproducible packs |
| DB / evidence | Postgres (+ pgvector); MinIO object lock 7y | Provenance + retention |
| Inference | Local small model (explainer/classify); AU cloud for heavy | Matches Q7 |
| Phase 1 SoR | Xero (draft bills / journals) | Only clean draft API |
| Phase 3 SoR | Own ledger; feeds via CDR/aggregator | Ezyiah-like recon without Xero API wall |

**Shared with Engineering Factory (if/when that pack exists):** gateway, orchestrator, router, config registry, audit, notifications, policy engine — domain-agnostic core; bookkeeping as a pack. **Separate deployment and database** (TFNs + bank details must not share process space with code-execution sandboxes).

**Hard invariants every phase:** Tier A capability absence; TFN tokenise-at-ingest; Checks Engine blocks on arithmetic failure (no “ask a bigger model”); human batch approval before any ledger write; no ATO portal automation.

---

## 4. Ezyiah headline features → phases

| Ezyiah claim | Phase | Factory mapping |
|---|---|---|
| **AI Memory** | 1 → 3 | Correction capture → versioned rules + per-client exemplars; Phase 3 adds firm-level opt-in aggregates only if Chris unlocks (default: per-client only) |
| **No-rules recon** | 3 (bridge in 2) | Phase 2: propose Xero bank rules. Phase 3: per-txn model on residual after rules; Checks Engine + human gate — marketing “no rules” ≠ no deterministic verification |
| **Backlog clearing** | 3 | Own ledger + historical feed import; Phase 1 clears **AP/doc** backlog into Xero drafts only |
| **Multi-entity** | Schema 1; UX 2–3 | `client_id` / entity files day one; company/trust/partnership/sole-trader packs when own ledger lands |
| **One-click reports** | 1 partial; 3 full | Phase 1: BAS working-paper pack. Phase 3: full tax-ready suite + export; human still lodges |

---

## 5. Compliance constraints that shape the build

| Constraint | Build consequence |
|---|---|
| **TFN never to a model** | Tokeniser at ingest; vault; gateway **fails** the call; periodic store scan |
| **Human sign-off / TASA** | Named registered supervisor on BAS-touching cases; approval records payload hash + TPB number; mandatory sampling (not optional) |
| **All eleven Tier A locks** | No lodge/pay/hold-client-money/change-bank-details/lock-period/tax-or-payroll-settings/award-interpret/alter-posted/ATO-browser/unapproved client send — enforced by **missing methods**, OAuth scope allowlist, policy engine, connector conformance kit |
| **Code item 6 (AI = third party)** | Per-client consent naming each provider + jurisdiction; router blocks before cost |
| **APP 8 / s 16C** | PI default AU or self-hosted |
| **APP 1.7 (from 10 Dec 2026)** | Privacy disclosure generated from case-type registry before first real PI |
| **Record-keeping / ESST** | Append-only provenance; 7-year retention default |
| **AML Tranche 2** | Never hold/disburse client money → stays clear of item 3 |
| **CDR (Phase 3)** | Prefer representative/OSP of an ADR; PS12 deletion must reach **derived** rules |
| **SBR2 / OSfA** | Prepare only; human lodges in DSP/OSfA |

Pilot is own books first, but design as if outputs are BAS-service work product: registered agent still signs the Tier A split and reviews packs when anything could be relied on.

---

## 6. Risks

| Risk | Mitigation |
|---|---|
| Confident wrong coding → lodged BAS | Checks block arithmetic; BAS 100% agent-reviewed; sampling; restatement workflow |
| Review theatre (approve without looking) | Rendered-payload hash; sampling requires view; per-reviewer accuracy |
| Xero never exposes unreconciled lines | Accepted; Phase 1 avoids; Phase 3 own ledger + feeds |
| Scope creep: “just lodge this once” | Capability absence + CI conformance fail |
| TFN / bank-detail leak or BEC via invoice | Three-layer TFN; `CHK-ANOM-BANKCHANGE` never auto-staged; no pay path |
| Prompt injection in PDFs | Constrained extract schema; amounts from Checks Engine; human write gate |
| CDR/APP cost & deletion lineage | Defer to Phase 3; lineage on rules from day of first CDR ingest |
| Unit economics at low volume | Measure human seconds/item from spike; no GPU until ~25 clients |
| Registered agent unnamed → pilot blocked for fee work | Own-books pilot can start; **name the agent before any third-party reliance** |
| Hybrid mid-flight (two SoRs) | Explicit dual-run exit criteria; Xero remains draft target until own ledger passes recon tolerance |

---

## 7. Open questions Chris must answer (ranked by Phase 1 block)

Defaults in [`open-questions.md`](./bookkeeping-factory/open-questions.md) are recommendations only. Locked already: hybrid shape, Q1-C, Q2-B (unnamed), Q3-C, Q4 all eleven, Q7-C.

### P0 — blocks meaningful Phase 1 pilot

**1. Name the registered BAS/tax agent (closes Q2).**  
Options: (A) Chris registers later · (B) named partner for pilot · (C) employer practice · (D) own-books only indefinitely.  
**Rec:** **B** — name them before BAS packs leave the building; have them countersign Tier A/B/C + consent wording. Own-books spike can start without the name; agent sign-off exit criterion cannot.

**2. Where does the pilot run — personal only, employer, or both? (Q17)**  
Options: A personal · B employer · C both separate instances.  
**Rec:** **A or C**. If B/C, start employer QMS conversation now — their TPB/PI insurance attaches.

**3. Document capture for Phase 1 (Q8)**  
Options: A own inbox+OCR · B Dext · C Hubdoc-via-Xero only · D read attachments already in Xero.  
**Rec:** **D for week 1–2, then A**. Don’t block spike on inbox hardening.

### P1 — shapes Phase 1 settings (decide before first real batch)

**4. Auto-stage confidence + who can change it (Q9)**  
Options: A operator-adjustable · B registered-agent-only + audit · C auto from acceptance rate later.  
**Rec:** **B now** (0.95 default; 0.99 new client 60d/500 items); C later.

**5. Mandatory sampling rate (Q10)**  
Options: A 5% flat · B risk-weighted · C statistical.  
**Rec:** **B** — 10% first month per client, then ~5% weighted.

**6. Who operates day to day (Q12)**  
Options: A Chris only · B + bookkeeper · C multi + agent.  
**Rec:** **Build UI for B** even if A at first — review queue is the product.

**7. APP 1.7 disclosure timing (Q13)** — obligation live **10 Dec 2026**.  
Options: A ignore until live PI · B draft now · C generate from config.  
**Rec:** **C before first real personal information**.

### P2 — blocks Phase 2/3 more than Phase 1

**8. Bank coding bridge before own ledger (Q6 subset)**  
Options: A MYOB-first · B CDR/aggregator into Xero writes · C Xero bank-rule generation · D browser automation (reject).  
**Rec:** **C in Phase 2**; **own ledger + CDR/OSP in Phase 3** per hybrid lock. Confirm client ledger mix (Xero vs MYOB).

**9. Cross-client learning (Q11)** — Rec: **per-client only** until productising.  
**10. Client comms drafting (Q15)** — Rec: template auto-send for missing-receipt only; everything else human-approve.  
**11. SMS for deadline/Payday Super (Q14)** — Rec: yes, those two signals only (matters more at Phase 4).

---

## 8. Suggested first two-week task list

**Week 1 — Spike foundations**
1. Confirm pilot entity file(s) and Xero demo/private-app credentials; request **only** Tier B/C scopes.
2. Hand-label ~50–100 AU invoices (or redact real ones); seed known GST/ABN/dup errors.
3. Implement TFN detect+tokenise + gateway fail test (red team a TFN into a PDF).
4. Stub Checks Engine: `CHK-INV-FIELDS`, `CHK-INV-1000`, `CHK-GST-ARITH`, `CHK-GST-ABN`, `CHK-DUP-PAYMENT`, `CHK-ACCT-VALID` with golden + broken fixtures.
5. ABN Lookup: register GUID; mirror bulk extract locally.
6. Xero: OAuth read org + attach PDF + create **one** draft bill.

**Week 2 — Loop closed**
7. Extraction pipeline (VLM + OCR fallback) → constrained schema → checks → provenance record.
8. Crude Operator Console: list items, show source + verdicts, batch approve with attestation stub.
9. Time 20–30 item review; record median seconds (target &lt;10).
10. Draft consent + engagement letter stubs naming provisional AU providers; generate APP 1.7 skeleton from a hard-coded case-type list.
11. Write Phase 0 exit scorecard; decide go/no-go on Temporal+full Console vs another spike week.
12. Chris: **name pilot registered agent** and confirm Q17 (personal vs work); book their review of Tier A list.

**Do not in the first two weeks:** own ledger, CDR accreditation, payroll, MYOB, Xero certification, multi-tenant UI polish, cross-client learning.

---

## Decision snapshot

| Topic | Status |
|---|---|
| Hybrid: Xero-first → own ledger + feeds/CDR | **Locked** |
| Own books first, multi-client schema | **Locked** |
| Private tool → product later | **Locked** |
| Eleven Tier A locks | **Locked** |
| Local small + AU cloud inference | **Locked** |
| Named registered agent | **Open (P0)** |
| Capture path, confidence, sampling, operator | **Open (P0–P1)** |
| Phase 3 CDR intermediary choice | **Open (P2)** |
