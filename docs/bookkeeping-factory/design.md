# AI Agent Bookkeeping Factory (Australia) — Architecture & Design

Status: Draft v0.1 · Owner: Chris · Date: 2026-11-22
Companion docs: [`australian-compliance.md`](./australian-compliance.md) · [`open-questions.md`](./open-questions.md)
Adapted from: [`../factory-design.md`](../factory-design.md) v0.4 (Engineering Factory) · Locked preferences carried across from Project `preferences.md`

> **TL;DR.** A **self-hosted control plane** that turns bookkeeping obligations into **reviewed, evidenced, lodgement-ready work** — never into lodgements. Documents and ledger data flow in; a **router** picks the cheapest model tier likely to succeed; a **deterministic Checks Engine** (not the LLM) does every piece of arithmetic and every compliance assertion; an **orchestrator** (Temporal) runs one durable workflow per case; and a human — in many cases a **registered BAS or tax agent** — reviews and performs every irreversible act. **An agent may never lodge, never pay, never finalise, and never change a tax or payroll setting.** Tax file numbers never reach any model, cloud or self-hosted: they are tokenised at ingest. Personal information defaults to Australian-resident or self-hosted inference because APP 8 + s 16C makes you liable for an overseas model provider's breaches, and TASA Code item 6 names AI models as third parties requiring each client's consent. The operator is a bookkeeper, not an engineer, so the primary surface is a **keyboard-driven review queue**, not a dashboard; Chris keeps Claude Code CLI and Cursor MCP as the *builder* surface.

Opinionated choices are marked **[Decision]**; genuine uncertainty is marked **[Flag]** and lands in [`open-questions.md`](./open-questions.md). Preferences carried unchanged from the Engineering Factory are marked **[Carried]**.

> **The Facebook reel referenced in the brief could not be read.** Two fetch attempts timed out (Facebook blocks unauthenticated fetching) and a content search surfaced only unrelated AI-bookkeeping reels. **Nothing in this document is derived from it.** What would need to be confirmed from it is listed at the top of [`open-questions.md`](./open-questions.md).

---

## 1. Goals and non-goals

### Goals

1. **Nothing irreversible is ever done by a machine.** The factory prepares and stages. A human — and for BAS services, a registered agent — reviews and submits. This is a hard lock, not a configurable autonomy level (§4).
2. **The LLM never does the maths.** Deterministic code computes every amount, every balance, every GST figure, every BAS label. The model classifies, extracts and explains; it does not calculate (§9).
3. **Make the human's review meaningful, and prove it was.** Every item carries its source document, extraction confidence, the rule or model that decided it, the checks that passed, and who approved what they actually saw (§10). This is the evidence that satisfies TASA s 15 and survives an ATO audit.
4. **Cheap models for volume, strong models for judgement — but optimise for human minutes, not tokens.** At bookkeeping volumes the model cost is noise next to the reviewer's time. Spending more per item to raise the auto-accept rate is usually correct (§14).
5. **Compliance constrains routing before cost does.** TFNs never leave the boundary; personal information defaults to Australian or self-hosted inference; a client's consent determines which providers may see their data (§8.4).
6. **Ledger-agnostic.** Xero, MYOB and QuickBooks Online sit behind one **connector** interface with declared capabilities, the same pattern the Engineering Factory uses for agent harnesses (§7).
7. **Extendable per case type.** Declarative, versioned YAML workflows per case type, so a practice can encode its own process **[Carried]** (§6.2).
8. **Self-hosted first, secrets never in sandboxes, default-deny egress, no training on client data** **[Carried]**.

### Non-goals (for v1)

- **Lodging anything.** Not BAS, not IAS, not tax returns, not STP, not TPAR. Ever. SBR2/PLS access requires DSP whitelisting that a solo builder will not realistically obtain ([compliance §8.1](./australian-compliance.md#81-sbr2--pls--accredited-dsps-only)), and the design does not want it.
- **Moving money.** No payments, no ABA files, no batch payment approval, no direct debits. Also keeps the practice clear of AML/CTF Tranche 2 item 3 ([compliance §7](./australian-compliance.md#7-amlctf-tranche-2)).
- **Interpreting modern awards.** Not classification, not penalty rates, not allowances ([compliance §4.3](./australian-compliance.md#43-award-interpretation-why-the-factory-must-never-do-it)).
- **Giving tax advice.** The factory prepares work product and raises questions; a registered agent advises.
- **Browser automation against any ATO portal.** Expressly prohibited by the OSfA terms ([compliance §8.2](./australian-compliance.md#82-online-services-for-agents--human-only-scraping-expressly-banned)).
- **Replacing the ledger.** Xero/MYOB/QBO remain the system of record for the books; the factory stages into them and mirrors, it does not replace.
- **Training or fine-tuning on client data.** Learning happens through reviewed rules and retrieval, not weights (§11).
- **Being the client's accountant.** The factory produces working papers the client's accountant can review; it does not sign anything.

---

## 2. Core concepts

| Term | Meaning |
|---|---|
| **Client** | An entity whose books are kept (ABN, entity type, GST cycle, agent linkage, consent record, data classification). The bookkeeping analogue of a *repository*. |
| **Entity file** | One ledger file for a client (a Xero org, a MYOB company file, a QBO realm). A client may have several. |
| **Period** | A reporting period for an obligation (Q1 FY27 BAS, pay period ending 2026-11-20). Many case types are period-scoped. |
| **Case** | A unit of requested work ("code November bank transactions", "prepare Q2 BAS"). The analogue of a *task*. Has a case type, client, period, difficulty, budget, lifecycle. |
| **Run** | One attempt at a case step by one agent profile on one model. A case has 1..N runs. |
| **Item** | The atomic reviewable unit inside a case: one transaction coding, one extracted invoice, one reconciliation proposal, one exception. Cases contain hundreds of items; **approval happens at item and batch level, not case level**. This is the main structural difference from the Engineering Factory, where a task produced one PR. |
| **Ledger connector** | Plugin driving one accounting system (Xero, MYOB, QBO) with declared capabilities. The analogue of an *agent adapter*. |
| **Agent profile** | Versioned config: role + model (or tier) + prompt + tools + limits **[Carried]**. |
| **Model tier** | R (rules, no model) / T0 trivial / T1 standard / T2 complex / T3 frontier / specialist (§8.1). |
| **Gateway** | LLM proxy all model calls go through: metering, budgets, policy, **TFN detection**, residency and consent enforcement, traces. |
| **Checks Engine** | The deterministic verifier layer. Replaces the Engineering Factory's tests/linters/scanners. Named checks (`CHK-*`) with recomputed values. The agent cannot talk past it (§9). |
| **Confidence** | A calibrated per-item score combining extraction confidence, rule specificity, model self-report, and historical accuracy for that pattern. Drives auto-accept vs human review (§9.4). |
| **Gate** | A checkpoint requiring checks and/or human approval. `batch_approval` is always last and cannot be removed. |
| **Obligation** | A statutory due date for a client (BAS, IAS, super, STP). Drives time-based case creation (§6.4). |
| **Data classification** | Sensitivity label driving provider, residency and retention constraints (§3.5). |
| **Provenance record** | The immutable evidence trail attached to every staged or posted item (§10). |

---

## 3. High-level architecture

```mermaid
flowchart LR
  subgraph Intake["Intake"]
    LEDGER[Ledger sync<br/>Xero / MYOB / QBO]
    DOCS[Document capture<br/>email, upload, Dext, scan]
    BANK[Bank data<br/>ledger / CDR intermediary]
    CAL[Obligation calendar<br/>statutory due dates]
    OPUI[Operator Console / API / CLI]
  end

  subgraph CP["Control plane"]
    INGEST[Intake & normaliser<br/>+ TFN tokeniser]
    CLS[Case & difficulty classifier]
    RTR[Router<br/>consent · residency · budget]
    ORCH[Orchestrator<br/>durable workflows]
    POL[Policy engine<br/>Tier A/B/C action lock]
    GATES[Approval gates]
    CFG[Config registry<br/>profiles, rules, workflows, checks]
    RULES[Coding rule engine<br/>per-client, versioned]
  end

  subgraph EXEC["Execution plane"]
    RUNQ[(Run queue)]
    WRK[Runner workers]
    subgraph SBX["Sandbox per run"]
      AG[Agent role<br/>extractor / coder / reconciler /<br/>preparer / auditor / explainer]
      MCPS[Factory MCP server<br/>ask-human, get-context, record-decision]
    end
    OCR[OCR / VLM extraction]
    CHK[Checks Engine<br/>deterministic verifiers]
  end

  subgraph GW["LLM gateway"]
    PROXY[OpenAI/Anthropic-compatible proxy]
    GUARD[TFN detector · redaction ·<br/>residency + consent enforcement]
    METER[Metering & price book]
  end

  subgraph PROV["Model providers"]
    SELF[Self-hosted: vLLM / Ollama<br/>DEFAULT for personal info]
    CLOUDAU[Cloud, AU region,<br/>zero-retention, consented]
    CLOUD[Cloud, offshore<br/>business-data only, consented]
  end

  subgraph DATA["Data & evidence"]
    PG[(Postgres<br/>cases, items, config, audit)]
    CH[(ClickHouse<br/>usage ledger, spans)]
    OBJ[(Object store<br/>source documents, packs<br/>7-year retention)]
    VAULT[(TFN / credential vault<br/>encrypted, access-logged)]
    PROVEN[(Provenance chain<br/>append-only, hash-chained)]
  end

  OPCON[Operator Console<br/>review queue · approvals · packs]
  ADMIN[Control panel<br/>routing, providers, workflows, audit]
  HUMAN([Registered BAS / tax agent])
  EXT[/Lodgement: DSP software<br/>driven by the human/]

  LEDGER & DOCS & BANK & CAL & OPUI --> INGEST --> CLS --> RTR --> ORCH
  INGEST -.TFN, bank creds.-> VAULT
  ORCH <--> POL
  ORCH <--> RULES
  ORCH --> RUNQ --> WRK --> AG
  AG <--> MCPS
  WRK --> OCR
  AG -- model calls --> PROXY --> GUARD --> SELF & CLOUDAU & CLOUD
  GUARD --> METER --> CH
  WRK --> CHK --> ORCH
  ORCH <--> GATES
  GATES --> OPCON --> HUMAN
  HUMAN -- approves batch --> GATES
  ORCH -- staged drafts only --> LEDGER
  HUMAN -- lodges / pays --> EXT
  EXT -. receipt number recorded back .-> ORCH
  ORCH & CHK & GATES --> PROVEN --> OBJ
  ORCH & CFG & GATES --> PG
  ADMIN <--> PG & CH & OBJ & CFG & ORCH
  CFG --> RTR & RULES & CHK
```

### 3.1 Components

**Intake & normaliser.** Converts any source — a ledger sync, an emailed PDF, a bank feed line, a scheduled obligation — into a canonical `Case` plus `Item`s. **The TFN tokeniser runs here, before anything else**, so no downstream component ever holds a plaintext TFN (§5.2 of the compliance doc). Deduplicates documents by perceptual hash and by `(supplier ABN, invoice number, amount)`.

**Case & difficulty classifier.** Produces `{case_type, difficulty, risk, est_item_count, confidence}`. Cheap and fast. For items, a per-item classifier assigns the tier.

**Router.** Chooses workflow, agent profiles, tier and budget — but evaluates **data classification, client consent and residency first** (§8.4). A client who has not consented to a provider cannot be routed to it, regardless of cost.

**Orchestrator.** One durable Temporal workflow per case **[Carried]**. Executes the case-type workflow, sequences roles, owns the lifecycle state machine, handles retries and escalation, drives approval gates (which may wait days), runs watchdogs against **statutory deadlines**, and performs staged writes to the ledger after approval. **It is the only writer of case state, and the only component that calls a ledger write API.**

**Policy engine.** Evaluates the Tier A/B/C action lock (§4) at every decision point. A Tier A action has **no code path**; the policy engine is the second line of defence, not the first.

**Coding rule engine.** Deterministic, per-client, versioned rules mapping transaction patterns to account and tax codes. The target is for this to handle 80–90% of volume with **zero model calls** (§11, §14).

**Checks Engine.** The deterministic verifier layer — the replacement for CI. Named checks, recomputed values, structured verdicts (§9).

**LLM gateway.** All model calls. Adds, beyond the Engineering Factory's gateway: a **TFN/credential detector that fails the call** rather than redacting silently, **residency-aware routing**, and **per-client consent enforcement** keyed to the provider registry's `disclosure_name`.

**Operator Console.** The bookkeeper's surface. A review queue, not a dashboard (§12).

**Control panel.** Chris's surface. Routing, providers, workflows, checks, audit, kill switches (§12.3).

### 3.2 Hosting model **[Carried — self-hosted]**

Self-hosted / bring-your-own-infra control plane, same as the Engineering Factory, with one strengthening: **inference for anything carrying personal information runs on infrastructure the practitioner controls, in Australia.** That is not a preference here, it is the practical consequence of APP 8 + s 16C and TASA Code item 6 ([compliance §1.4, §5.3](./australian-compliance.md#14-confidentiality-code-item-6-an-ai-model-is-a-third-party)).

| Mode | Control plane | Inference | When |
|---|---|---|---|
| **A. Fully self-hosted (default / MVP)** | Practice infra or AU VPC | Self-hosted vLLM/Ollama + AU-region cloud for consented business data | Default |
| **B. AU-region managed** | AU VPC | AU-region zero-retention cloud providers, consented per client | Where self-hosted GPU is not yet justified |
| **C. Offshore cloud** | — | Offshore providers | **Business-classified data only**, with recorded per-client consent naming the provider and jurisdiction. Never for `personal` or `restricted`. |

Hardware note: the self-hosted path needs a GPU capable of running a competent 7–32B model for the T0/specialist pool and ideally a stronger model for T1. That is a real capital or rental cost and it belongs in the cost model (§14.4), not hidden in "self-hosted is free".

### 3.3 Data & privacy defaults

| Rule | Default | May relax? |
|---|---|---|
| **TFNs to any model** | **Never.** Tokenised at ingest; gateway detector fails the call; vault holds plaintext | **No** |
| **Bank account + BSB to any model** | **Never.** Tokenised with the TFN path | **No** |
| **Personal information offshore** | **No.** AU-resident or self-hosted only | Only with recorded, provider-specific client consent and an approved zero-retention provider |
| **Business data offshore** | Allowed with recorded client consent naming the provider | Yes, per client |
| **Training on client data** | **Never.** Contractual + technical | **No** |
| **Provider retention** | Zero-retention only | No for client data |
| **Credentials in sandboxes** | **Never.** Vault refs only; scoped connector tokens and gateway virtual keys only | **No** |
| **Agent (myID / machine credential) material** | **Never enters the factory** | **No** |
| **Evidence retention** | **7 years** (ATO 5-year minimum + ASIC 7-year company records) | Longer under legal hold |
| **Transcript retention** | 30 days **[Carried]** — note this is *separate* from evidence, which is 7 years | Yes |
| **Audit** | Everything, append-only, hash-chained | **No** |

The 30-day-transcripts / 7-year-evidence split is important and is a real divergence from the Engineering Factory. A model transcript is debugging material. A provenance record is a tax record.

### 3.4 Data flow for one case (AP invoice extraction)

1. A supplier PDF lands in the client's capture inbox → intake creates `Case(type=ap_extraction, status=received)` with one `Item` per document. TFN tokeniser runs; perceptual hash deduplicates against the last 90 days.
2. Classifier: `difficulty=1, risk=low, est_items=34`.
3. Router: client `acme-pty-ltd` is classification `business`, consented to providers `[self-hosted-vllm, au-cloud-sonnet]`. Rule `ap-standard` → workflow `ap-extraction` v3, extractor profile at T1, budget $0.40.
4. Orchestrator starts the workflow. `extractor` role runs per item: OCR/VLM → structured fields. `coder` role proposes account and tax code, consulting the client's coding rules first (28 of 34 items match a rule and never reach a model).
5. **Checks Engine** runs per item: `CHK-INV-FIELDS` (seven required fields), `CHK-GST-ABN` (ABN valid, supplier GST-registered at the invoice date), `CHK-GST-ARITH` (stated GST is exactly 1/11th of the taxable portion), `CHK-DUP-PAYMENT` (no matching bill in 180 days), `CHK-INV-1000` (buyer identity present where ≥ $1,000).
6. 29 items pass all checks above the auto-stage confidence threshold. 3 fail `CHK-GST-ABN` (supplier deregistered from GST in August). 2 are low-confidence extractions. All 34 go to the Operator Console with their verdicts; the 5 exceptions are sorted to the top.
7. `explainer` role writes a one-line rationale per exception and a batch summary ("3 bills from Nguyen Plumbing claim GST but the supplier's GST registration ended 2026-08-14 — credit not claimable").
8. Bookkeeper reviews. Accepts 29 in a batch, recodes 3 (reason code `gst-treatment`), raises a client query on 2 missing receipts. The approval records **who, when, and a hash of exactly what was rendered**.
9. Orchestrator writes the approved 32 to Xero as **draft bills** with the source PDF attached via the Files API. Nothing is approved in Xero by the factory.
10. The 3 recodes feed the learning loop: a proposed client rule "Nguyen Plumbing → no GST from 2026-08-14" is generated and queued for human acceptance (§11).

### 3.5 Data classification **[Decision — re-cast for bookkeeping]**

Four levels, evaluated per item, with the **strictest level in a payload winning**.

| Level | Contents | Allowed inference | Retention |
|---|---|---|---|
| `public` | ATO rates, award names, chart-of-accounts templates, ABN Lookup results, public company data | Any enabled provider | Indefinite |
| `business` | Supplier/customer names and ABNs, invoice amounts, GL accounts, non-personal transaction narratives | Self-hosted; AU cloud; offshore cloud **with recorded client consent** | 7 years |
| `personal` | Individual names, addresses, DOB, email, employee records, sole trader details, customer individuals, payroll amounts | **Self-hosted or AU-resident only.** Offshore only with recorded, provider-specific consent and an approved zero-retention provider | 7 years |
| `restricted` | **TFNs, bank account + BSB, super member numbers, myID/credential material, health information** | **No model, ever.** Tokenised at ingest; plaintext in vault only; deterministic processing only | 7 years, vault, access-logged |

The `restricted` level is **not** "route to self-hosted". It is "no model sees this". That distinction is the single most important line in this design, and §5.2 of the compliance doc explains why it is both legally safer and functionally free: no bookkeeping reasoning task needs a TFN.

---

## 4. The irreversible-action lock **[Decision — the hard lock]**

The Engineering Factory's hard lock was *never auto-merge*. The bookkeeping equivalent is broader, because there are more irreversible acts and they have statutory consequences.

> **The lock: an agent may never lodge, never pay, never finalise, and never change a tax or payroll setting. It prepares and stages; a human reviews and performs every irreversible act — and for BAS services, that human must be a registered BAS or tax agent.**

Three tiers. The distinction that makes this tractable:

> **Reversible inside the ledger before lodgement → the machine may execute it after a human approves the batch. Irreversible, or external to the ledger → a human performs it personally.**

### 4.1 Tier A — Fully blocked (no code path exists)

Not "requires approval". **There is no function in the codebase that does these things, no OAuth scope requested that permits them, and no credential held that would allow them.** The policy engine is a second line of defence behind that absence.

| Blocked action | Why |
|---|---|
| **Lodge or submit a BAS or IAS** | Requires SBR2/PLS and DSP whitelisting; the agent is the lodger of record ([compliance §8.1](./australian-compliance.md#81-sbr2--pls--accredited-dsps-only)) |
| **File any tax return** | Same, plus tax agent registration |
| **Submit an STP pay event** | Must come from STP-enabled DSP software under the employer's or registered agent's authority ([compliance §4.1](./australian-compliance.md#41-single-touch-payroll-phase-2)) |
| **Finalise STP end-of-year / issue income statements** | Irreversible employee-facing declaration |
| **Lodge TPAR, TFND, PAYGW annual report** | Same channel constraint |
| **Make any payment, bank transfer, ABA file, direct debit, or batch payment approval** | Irreversible money movement; also keeps the practice clear of AML/CTF Tranche 2 item 3 ([compliance §7](./australian-compliance.md#7-amlctf-tranche-2)) |
| **Receive, hold, control or disburse client money** | AML/CTF Tranche 2 item 3 designated service |
| **Change a supplier's or employee's bank account details** | The single highest-value fraud target in this domain (§19) |
| **Lock, close or finalise an accounting period; publish a locked report** | Irreversible in the ledger; the basis for lodged figures |
| **Change any tax setting** — GST registration or cycle, tax code definitions, PAYG instalment rate or variation, chart-of-accounts tax mapping | Determines what is lodged |
| **Change any payroll setting** — pay rate, award, classification, super fund, super rate, leave accrual, employment type | Award interpretation risk and criminal underpayment exposure ([compliance §4.3](./australian-compliance.md#43-award-interpretation-why-the-factory-must-never-do-it)) |
| **Interpret a modern award** — select an award, determine a classification, derive a penalty rate, overtime rate, allowance or loading | Capability limit, not just liability |
| **Delete or alter a posted transaction, or any historical record** | ATO record-keeping rule 2 and the ESST ban ([compliance §2.1, §2.3](./australian-compliance.md#21-the-five-rules)) |
| **Add, remove or modify a client in ATO systems; change agent linkage** | Portal-only, human-only |
| **Operate any browser session against an ATO portal, or hold agent credentials** | Expressly prohibited ([compliance §8.2](./australian-compliance.md#82-online-services-for-agents--human-only-scraping-expressly-banned)) |
| **Send anything to a client, supplier, employee or the ATO without human approval** | Communications are statements; TASA s 15 applies |
| **Give tax advice to a client** | Registered agent only |

### 4.2 Tier B — Prepare and stage (machine executes only after human batch approval)

The agent produces a draft; a human approves a batch in the Operator Console; the orchestrator then writes it to the ledger in a **non-posting or reversible form**.

| Staged action | Form | Who makes it real |
|---|---|---|
| Supplier bill from an extracted document | Xero **draft bill** + attached source PDF; MYOB purchase order or held transaction; QBO out-of-ledger staging | Human clicks Approve in the ledger |
| Sales invoice | Xero draft invoice | Human approves and sends |
| Bank transaction coding | Proposed code + evidence; written as the ledger permits (§7.2) | Human approves the batch, then reconciles in the ledger |
| General journal | Draft manual journal (Xero supports a DRAFT status) | Human posts |
| Bank reconciliation proposal | A matched-pairs report; the factory does **not** drive the ledger's reconciliation screen | Human reconciles in the ledger |
| BAS / IAS worksheet | A working-paper pack with every label computed, cross-footed and traced to the GL | Registered agent keys or imports it into their DSP software and lodges |
| Pay run | A draft pay run computed **against human-configured rates**, with variance analysis | Human reviews and finalises in the payroll product (which lodges STP) |
| Super contribution schedule | A per-payday schedule with the 7-business-day deadline computed | Human submits through the clearing house |
| Client query / document request | Drafted email or portal request | Human sends (or approves a template for auto-send) |
| Month-end close checklist | Completed checklist with evidence per item | Human signs off |
| Chart of accounts changes | Proposed additions as a reviewable diff | Human applies |

### 4.3 Tier C — Free (read, compute, annotate; no approval needed)

Reading the ledger; OCR and extraction into the factory's own store; running checks; computing balances, GST, variances; detecting duplicates and anomalies; ABN and GST-registration lookups; building working papers and evidence packs; writing to the factory's own stores; producing explanations and summaries; raising internal flags and tasks.

### 4.4 How the lock is enforced (four independent layers)

Following the Engineering Factory's kill-switch pattern of enforcing in several places so one failure is not fatal:

1. **Capability absence.** No Tier A function exists. The connector interface has no `lodge`, no `pay`, no `finalise`, no `updateTaxSettings` method. This is enforced by the connector conformance kit (§7.4), which asserts the absence of those methods and fails the build if one appears.
2. **Credential scoping.** The OAuth app requests the **narrowest scopes that permit Tier B and C only**. No payment scopes. No payroll settings scopes. Connector tokens are held by the orchestrator, never injected into a sandbox. Agent myID and machine credentials never exist in the system.
3. **Policy engine.** Every write is evaluated against the Tier table before execution, keyed on `(client, case_type, action, approval_record_id)`. A write without a matching, unexpired, hash-matched approval record is refused and alerted.
4. **Ledger-side controls.** Where the ledger supports it, the connector user is configured with a restricted role in the client's ledger. Verified at onboarding; onboarding **fails** if the granted scopes exceed the Tier B/C set.

### 4.5 Approval is per batch, with an attestation

The Engineering Factory reviewed one PR per task. Here, a case may contain 800 items, and requiring 800 individual clicks would make review theatre rather than review — which is exactly what TASA s 15 punishes.

**[Decision]** The approval model is:

- Items are **grouped by decision basis** (same rule, same supplier, same pattern), not presented as a flat list. A reviewer approves "these 214 items coded 6-1200 by rule `R-ACME-0031`" as one decision, having inspected a sample.
- Each batch approval records: the approver, their TPB registration number where applicable, the timestamp, the **hash of the exact rendered payload**, the sample they expanded, the checks that passed, and any reason codes.
- **Mandatory sampling.** A configurable percentage of auto-accepted items (default 5%, minimum 3 items) is surfaced for inspection in every batch and cannot be dismissed without being viewed. This is the "check" limb of TPB supervision ([compliance §1.2](./australian-compliance.md#12-supervision-the-registered-agent-owns-the-work-product)).
- **Value and risk escalation.** Items over a per-client value threshold, items touching a gated account (tax, loans, related parties, director accounts), and items with any failed check are **always individually reviewed**, never batched.
- **Separation of duties.** For BAS and payroll case types, the approver must hold the `registered_agent` role and must not be the configured author of the coding rule that produced the item, where the practice has more than one person.

---

## 5. Case types

Twelve case types, each with a default workflow, a default tier, the checks it must pass, and who may approve.

| # | Case type | Volume | Default tier | Key checks | Approver | Phase |
|---|---|---|---|---|---|---|
| 1 | `bank_coding` — bank transaction coding | **Very high** | R → T0 → T1 | `CHK-GST-ABN`, `CHK-GST-ARITH`, `CHK-DUP-TXN`, `CHK-ACCT-VALID` | Bookkeeper | **2** (see §7.2) |
| 2 | `bank_rec` — reconciliation to statement balance | High | R (deterministic) + T2 for discrepancies | `CHK-REC-BALANCE`, `CHK-REC-UNMATCHED`, `CHK-REC-DATE` | Bookkeeper | 2 |
| 3 | `ap_extraction` — invoice & bill data extraction | **Very high** | T0 (classify) → T1 (extract) | `CHK-INV-FIELDS`, `CHK-INV-1000`, `CHK-GST-ABN`, `CHK-GST-ARITH`, `CHK-DUP-PAYMENT` | Bookkeeper | **1** |
| 4 | `expense_receipts` — receipt & expense processing | High | T0 → T1 | `CHK-INV-FIELDS`, `CHK-EXP-SUBSTANTIATION`, `CHK-EXP-PRIVATE-USE` | Bookkeeper | 2 |
| 5 | `payroll_prep` — payroll preparation | Medium | **T2, self-hosted only** | `CHK-PAY-RECOMPUTE`, `CHK-PAY-VARIANCE`, `CHK-SG-AMOUNT`, `CHK-SG-DEADLINE`, `CHK-PAY-MINRATE` | **Registered agent** | 3 |
| 6 | `bas_prep` — BAS / IAS preparation | Medium | T2 → T3 | `CHK-BAS-CROSSFOOT`, `CHK-BAS-GL-TIE`, `CHK-BAS-VARIANCE`, `CHK-GST-RECON`, `CHK-BAS-PRIORPERIOD` | **Registered agent** | **1** |
| 7 | `super_prep` — superannuation preparation | **High (Payday Super)** | T1, self-hosted only | `CHK-SG-AMOUNT`, `CHK-SG-QE-BASE`, `CHK-SG-DEADLINE`, `CHK-SG-FUND` | **Registered agent** | 3 |
| 8 | `month_end` — month-end close checklist | Medium | T2 | `CHK-TB-BALANCE`, `CHK-CTRL-ACCOUNTS`, `CHK-SUSPENSE`, `CHK-ACCRUALS` | Bookkeeper → agent | 2 |
| 9 | `ar_followup` — aged receivables follow-up | Medium | T0 → T1 | `CHK-AR-AGEING`, `CHK-AR-ALREADY-PAID` | Bookkeeper | 2 |
| 10 | `gst_review` — GST coding review | Medium | T2 | `CHK-GST-ABN`, `CHK-GST-ARITH`, `CHK-GST-PATTERN`, `CHK-GST-RECON` | **Registered agent** | **1** |
| 11 | `anomaly_scan` — anomaly & fraud flagging | Continuous | R + T2 | `CHK-ANOM-*` suite (§9.3) | Bookkeeper → agent | 2 |
| 12 | `year_end` — year-end working papers | Low | T3 | `CHK-TB-BALANCE`, `CHK-YE-RECON`, `CHK-YE-SCHEDULES` | **Registered agent / accountant** | 3 |
| 13 | `onboarding` — new client & chart of accounts | Low | T3 | `CHK-ABN-VALID`, `CHK-CONSENT`, `CHK-OBLIGATIONS` | **Registered agent** | 2 |

Phase column refers to the roadmap in §18. Note that the highest-volume case type (`bank_coding`) is **not** in Phase 1 — see §7.2 for why.

### 5.1 Example workflow definition

Same shape as the Engineering Factory's `security-fix` workflow, re-pointed. Step types unchanged: `role`, `verifier`, `gate`, `notify`, `wait_for`, `branch`, `custom` (containers only **[Carried]**), plus one new type `fanout_items` (see §6.3).

```yaml
workflow: bas-prep-quarterly
version: 2
applies_to: { case_type: [bas_prep], cycle: [quarterly] }
classification: personal          # floor; items may raise it
roles:
  preparer:  { profile: bas-preparer, tier: T2, residency: au_or_self_hosted }
  reviewer:  { profile: bas-reviewer, tier: T3, model_family: different_from_preparer }
  explainer: { profile: explainer,    tier: T0, residency: self_hosted }
steps:
  - id: preflight
    verifier: bas_preflight        # reconciliations complete? suspense clear? prior BAS lodged?
    on_fail: block                 # do not start a BAS on an unreconciled file
  - id: compute
    custom:                        # DETERMINISTIC. No model. Computes every BAS label from the GL.
      container: "registry.internal/bookkeeping/bas-compute:2.1"
      timeout: 600
  - id: crossfoot
    verifier: bas_crossfoot        # G1..G20, 1A/1B, W1/W2, T1 — recomputed and tied to the GL
    on_fail: block                 # arithmetic failure is never escalated to a model
  - id: variance
    role: preparer                 # explains movements vs prior 4 quarters; proposes nothing
    input: [computed_bas, prior_periods, gl_extract]
    output: variance_analysis
  - id: review
    role: reviewer
    mode: review
    on_findings: { severity_gte: medium, action: flag_for_human }
  - id: pack
    custom: { container: "registry.internal/bookkeeping/working-papers:1.4" }
  - id: explain
    role: explainer
    output: review_brief           # the thing that cuts the agent's review time
  - id: agent-approval
    gate: batch_approval
    approvers: { role: registered_agent, min: 1 }
    requires: { sampling_pct: 100, attestation: true }   # BAS is always fully reviewed
  # No lodgement step type exists. The pack is handed to the agent, who lodges in their DSP software.
  - id: record-lodgement
    wait_for: { event: lodgement_receipt, timeout_days: 14, on_timeout: notify_escalate }
limits: { max_total_budget_usd: 15, max_wall_clock_h: 48 }
deadline_source: obligation_calendar
```

**Invariants a workflow cannot override:** the final `batch_approval` gate; the absence of any lodge/pay/finalise step type; the Tier A action lock; TFN tokenisation; residency and consent constraints; budget hard stops; deadline watchdogs.

---

## 6. Orchestrator, roles, gates and deadlines

### 6.1 Case lifecycle

```mermaid
stateDiagram-v2
  [*] --> Received
  Received --> Triaged: classify + select workflow
  Triaged --> Blocked: preflight failed (unreconciled, missing data)
  Blocked --> Queued: data supplied
  Blocked --> AwaitingClient: client query raised
  AwaitingClient --> Queued: client responded
  Triaged --> Queued: ready
  Queued --> Running
  Running --> Checking: roles complete
  Running --> NeedsInput: ask_human
  NeedsInput --> Running: answered
  Checking --> Escalating: checks fail & ladder remains
  Escalating --> Queued: next rung
  Checking --> AwaitingApproval: checks pass -> items staged for review
  Checking --> NeedsHuman: ladder exhausted / deterministic check failed
  Running --> NeedsHuman: stuck / budget hard stop / deadline at risk
  NeedsHuman --> Queued: human retries / re-routes
  NeedsHuman --> Closed: human closes (acknowledged, reason recorded)
  AwaitingApproval --> PartiallyApproved: some items approved, some recoded or queried
  PartiallyApproved --> AwaitingApproval: remainder re-reviewed
  AwaitingApproval --> Staged: approved -> written to ledger as drafts
  Staged --> HandedOff: pack delivered to the human for lodgement
  HandedOff --> Completed: lodgement receipt recorded
  HandedOff --> Overdue: statutory deadline passed without receipt
  Overdue --> Completed: late receipt recorded
  Staged --> Completed: no external lodgement required
  Completed --> [*]
  Closed --> [*]
```

**[Carried]** No terminal state is reachable without a human: success ends in human approval and a recorded disposition; every failure routes through `NeedsHuman` where a person acknowledges it.

Two states the Engineering Factory did not have: **`AwaitingClient`** (the single largest real-world cause of delay in bookkeeping — missing receipts and unanswered coding questions) and **`Overdue`** (a statutory deadline has passed; this never resolves silently).

### 6.2 Agent roles **[Decision — re-cast]**

| Role | Mode | Input | Output | Default tier | Residency |
|---|---|---|---|---|---|
| `intaker` | classify | raw document / email | document type, client, period, split points | T0 | self-hosted |
| `extractor` | extract | document image/PDF | structured fields + **per-field confidence** | T1 (VLM) | self-hosted or AU |
| `coder` | classify | transaction/bill + client context + rule misses | proposed account + tax code + rationale + confidence | T0/T1 | per classification |
| `reconciler` | match | statement lines, ledger transactions, documents | matched pairs, unmatched residual, discrepancy hypotheses | T1/T2 | per classification |
| `preparer` | assemble | GL extract, computed figures, prior periods | working papers, variance narrative | T2/T3 | AU or self-hosted |
| `reviewer` | review (read-only) | staged items + check results | findings, severity, verdict | T2, **different model family from the proposer** **[Carried]** | per classification |
| `auditor` | analyse | full period data | anomaly, duplicate and fraud flags with rationale | T2 | per classification |
| `querier` | draft | missing-information gaps | drafted client questions grouped by client | T0 | per classification |
| `explainer` | summarise | batch of items, check results | **the review brief that cuts human minutes** | T0, self-hosted | self-hosted |

`explainer` is economically the most important role in the system (§14.3) and the cheapest. That inversion is worth internalising: the thing that pays for the whole factory is a cheap model writing a good summary.

**There is no `calculator` role.** Arithmetic is a `custom` container step or a Checks Engine function. Always.

### 6.3 Item fan-out

Unlike the Engineering Factory (which deferred fan-out to Phase 2), **item-level fan-out is a day-one requirement** — a case *is* a batch of items. The `fanout_items` step type maps a role across items with:

- **Batching:** items are chunked to fit the ledger's rate limits and the model's context (default 20 items per model call for coding, 1 per call for extraction).
- **Rule-first short-circuit:** items matching a deterministic coding rule skip the model entirely. This is where the cost model lives.
- **Per-item budget**, summing to the case budget; a hard stop pauses the case and raises a `budget` gate **[Carried]**.
- **Partial failure is normal:** a failed item does not fail the case. It becomes an exception item in the review queue.
- **Idempotency** keyed on `(case_id, item_id, step_id)` so a retried step never double-stages a bill.

### 6.4 The Obligation Calendar **[Decision — new component]**

The Engineering Factory's work arrived from humans and webhooks. Bookkeeping work arrives from **the calendar**, and the deadlines are statutory. This is a genuinely new component with no Engineering Factory analogue.

Per client, per obligation, the calendar models: the obligation type, the cycle, the ATO-recorded due date, **whether the registered agent concession applies this period** (it is conditional and easily lost — [compliance §3.2](./australian-compliance.md#32-basias-cycles-and-the-registered-agent-concession)), the lead time, and the escalation ladder.

```yaml
obligation: bas_quarterly
client: acme-pty-ltd
cycle: quarterly
agent_concession:
  eligible: true
  basis: previous_statement_lodged_electronically
  revalidate: each_period        # never assume; degrade to the original due date if uncertain
  disqualifiers: [monthly_payg_instalment, consolidated_head_entity, monthly_gst_cycle, form_r_s_t]
lead_times:
  create_case:    T-25 business days
  work_complete:  T-10 business days
  pack_ready:     T-3  business days
  escalate:       T-2  business days
  overdue_alert:  T+1  business day
```

**Payday Super makes this near-real-time.** Contributions must be *received by the fund* within **7 business days** of each QE day, where a business day excludes any day that is a public holiday **for the whole of any** state or territory ([compliance §4.2](./australian-compliance.md#42-super-guarantee-and-payday-super--this-changed-on-1-july-2026)). Three design consequences:

1. The calendar needs a **national public-holiday table** with the whole-of-state rule encoded. Getting this wrong by one day creates a super guarantee charge.
2. The deadline is *receipt by the fund*, so **clearing-house lead time is a configured per-client parameter**, not an afterthought.
3. The `super_prep` case type runs **per pay cycle**, not quarterly — weekly or fortnightly for most clients. Its annual volume is 26–52× what quarterly super was.

### 6.5 Gates

`batch_approval` (always, final, cannot be removed) · `agent_signoff` (registered agent specifically, for BAS/payroll/year-end) · `ask_human` (agent question) · `client_query` (waiting on the client, with its own SLA and chase ladder) · `budget` (overrun) · `risky_item` (value or gated-account threshold breached) · `outcome_review` (acknowledge a failed case) **[Carried]**.

### 6.6 Watchdogs and SLAs

The Engineering Factory's watchdogs asked "is this run stuck?". Here they also ask **"will this client miss a statutory deadline?"**, which is the more consequential question.

| Signal | Default threshold | Automatic action | Then notify |
|---|---|---|---|
| **Obligation at risk** (work not complete at lead time) | Per calendar (§6.4) | Raise case priority, re-route to a stronger tier | Operator, then the registered agent |
| **Obligation overdue** | T+1 business day | — | Agent **and** a standing escalation; never auto-resolves |
| **Payday Super deadline** | QE day + 3 business days with no schedule approved | Raise to critical | Agent immediately |
| Client query unanswered | 3 business days | Auto-chase (approved template) ×2 | Operator, then agent at day 10 |
| Approval batch unreviewed | 2 business days, or 50% of remaining lead time | — | Reviewer, then escalation chain |
| Ledger connector auth expiring | **MYOB: day 5 of a 7-day refresh token** (§7.1) | Attempt refresh | Operator at day 5, critical at day 6 |
| Ledger rate limit exhausted | 80% of daily quota | Throttle and reschedule | Operator |
| No agent events (heartbeat lost) | 5 min **[Carried]** | Cancel sandbox, infra retry | After retries |
| Check failure rate spike | 3σ above norm for that client | Pause the case | Operator — usually means the ledger changed under you |
| Budget hard limit | — | Stop, open `budget` gate **[Carried]** | Chris |

**Notification channels [Carried]:** email always; Telegram for MVP if easy; Operator Console inbox; MCP `factory_inbox` for Chris. SMS is added for `Obligation overdue` and `Payday Super` only — these are the two signals where a missed email has a dollar cost. No on-call tool while solo **[Carried]**.

---

## 7. Integrations

### 7.1 Ledger connectors

Research current as at November 2026; all claims carry sources in the integration detail below.

| | **Xero** | **MYOB** (Business/AccountRight) | **QuickBooks Online AU** |
|---|---|---|---|
| OAuth | Auth code + PKCE; access 30 min; refresh 60 days, **rotates each refresh** | Access 20 min; **refresh token 1 week, then full interactive re-auth by an administrator** | Access 1 hour; refresh 100 days, rolling |
| Rate limits | 60/min, 5,000/day per tenant, 5 concurrent, 10,000/min per app | 8 req/sec, 1M/day per key | 500/min per realm, **10 concurrent per realm** |
| **Draft tier** | **Yes — best in class.** Invoices/bills `DRAFT`/`SUBMITTED`; draft manual journals | **No draft status.** Orders are the holding stage | **None.** Estimate/PurchaseOrder are the only non-posting stand-ins |
| Attach source document | **Files API** — attach to invoice/bank transaction | Per-bill `Attachment` | Attachable |
| **Uncoded bank feed lines** | **No, permanently.** Xero formally declined on 6 May 2026 — will not expose unreconciled statement lines nor accept reconciliation via API | **Yes** — `GET /Banking/Statement` returns lines with `Uncoded`/`Coded`/`Hidden`, **read-only** | **No** — the "For Review" queue is not in the API |
| Payroll / STP | Payroll AU v2 writes pay runs; **no STP lodgement endpoint** — Xero files STP itself | Payroll via `sme-payroll`; STP via MYOB's own SBR-registered channel | AU payroll is **Employment Hero (ex-KeyPay), a separate API** with its own key |
| Sandbox | Free Demo Company | **Shared** sandbox files, on request | Region-specific AU sandbox |
| Production gate | 9 certification checkpoints; requires the $245/mo Plus tier **plus 10 live customers**; annual recertification | Registration requires ABN + a case study of an existing MYOB integration; MYOB may decline | App Assessment Questionnaire (legal, technical, security) — **including private integrations** |

Sources: [Xero OAuth FAQ](https://developer.xero.com/faq/oauth2), [Xero limits](https://developer.xero.com/faq/limits), [Xero's bank reconciliation decision](https://xero.uservoice.com/forums/5528-accounting-api/suggestions/2884040-reconcile-via-the-api), [Xero commercial terms](https://developer.xero.com/xero-developer-platform-commercial-terms); [MYOB token lifetimes](https://apisupport.myob.com/hc/en-us/articles/360000478675-How-long-do-access-tokens-refresh-tokens-last), [MYOB bank feeds endpoints](https://apisupport.myob.com/hc/en-us/articles/5948932817935-Bank-Feeds-endpoints), [MYOB partner terms](https://developer.myob.com/program/terms-conditions/business-api-tandcs/); [Intuit rate limits](https://help.developer.intuit.com/s/article/API-call-limits-and-throttling), [Intuit production keys](https://blogs.intuit.com/2022/02/14/updated-process-to-get-production-keys/).

**Three findings that change the design:**

1. **Xero's May 2026 decision is architectural, not a backlog item.** You cannot do bank-line coding or reconciliation in Xero through the API, now or later. Any product promising "we code your bank feed in Xero" must get the transaction data elsewhere.
2. **MYOB's 7-day refresh token with administrator-only re-auth will break unattended operation.** It needs a dedicated watchdog (§6.6) and a documented re-auth runbook, and it is a genuine argument against MYOB-first.
3. **MYOB is the only ledger that hands you uncoded feed lines.** That inverts the usual Xero-first instinct for a bank-coding product and is the core of open question **Q6**.

### 7.2 Why bank transaction coding is Phase 2 **[Flag]**

`bank_coding` is the highest-volume, most obviously valuable case type and the one the brief lists first. It is nonetheless not in Phase 1, because in the dominant Australian ledger there is **no API path to it**.

Four possible routes, none clean:

| Route | Viability |
|---|---|
| **A. MYOB-first** | Works today — read `/Banking/Statement`, propose coding, write `SpendMoney`/`ReceiveMoney` on approval. Costs you the Xero market and inherits the 7-day token problem. |
| **B. CDR/aggregator feed + write reconciled transactions to Xero** | Get transaction data from an accredited intermediary (Basiq as CDR representative or OSP), code it in the factory, write the coded transaction into Xero. Does not touch Xero's reconciliation screen; the human still reconciles. Adds CDR accreditation obligations, which bring the full APPs regardless of turnover ([compliance §5.1, §6](./australian-compliance.md#51-does-the-privacy-act-even-apply-usually-yes-and-the-exceptions-matter)). |
| **C. Generate Xero bank rules** | The factory proposes bank rules; the human applies them; Xero does the coding. Lower fidelity but zero write risk and genuinely useful. A good Phase 2 starting point. |
| **D. Browser automation against Xero** | Not prohibited the way ATO portals are, but fragile, likely breaches Xero's terms, and would not survive certification. **Rejected.** |

**[Decision]** Phase 2 starts with **C** (bank rule generation, safe and immediately useful), evaluates **B** seriously, and treats **A** as the answer only if the client base is MYOB-heavy. Open question **Q6**.

### 7.3 Other integrations

| Integration | Status |
|---|---|
| **Document capture — Dext** | Two gated APIs: an OCR/extraction API with Bearer tokens and webhooks, and a read-only Data Health API at 60 req/min. Tokens are self-serve for Dext Prepare accounts, otherwise via an account manager ([Dext API docs](https://loom.dext.com/documentation/)). The only realistic partner path. |
| **Hubdoc** | **No public API at all** — no portal, OAuth, webhooks or sandbox. Documents surface as ordinary Xero bills. Treat as a data source only via Xero. |
| **AutoEntry** | No public API, no webhooks. Data exits only via built-in connectors. |
| **Own OCR/VLM** | **[Decision] Preferred.** Run extraction in-house and attach the source file through Xero Files or MYOB `Attachment`. Avoids a vendor dependency, keeps documents inside the practice boundary, and is the only route consistent with the self-hosted posture for `personal` data. |
| **Bank feeds** | Cannot be established programmatically in any ledger — always a human journey through the bank's portal. Xero's Bank Feeds API is closed to financial institutions with an established partnership. |
| **CDR / Basiq** | Realistic route is **CDR representative of, or OSP to**, an unrestricted ADR. Note PS12: a consumer's deletion election **extends to derived data**, which constrains the learning loop (§11.4). |
| **ABN Lookup** | **[Decision] Use it heavily.** Free GUID registration; returns GST registration status **with `effectiveFrom`/`effectiveTo` dates** ([ABR data dictionary](https://abr.business.gov.au/Documentation/DataDictionary)). Mirror the weekly bulk extract locally; hit the live API only for misses and date-sensitive checks. |
| **SBR2 / PLS** | **Not integrated. Ever.** DSP whitelisting and OSF Category A (IRAP or ISO 27001, onshore hosting, enforced MFA, annual review) are out of reach for a solo build, and the design does not want the capability. |
| **ATO Online Services for Agents** | **Not integrated. Ever.** No API; bots and scrapers expressly prohibited. |
| **Document storage** | Self-hosted S3-compatible (MinIO) with object lock, versioning, 7-year lifecycle, per-client encryption keys. |

### 7.4 Connector interface and conformance kit

```ts
interface LedgerCapabilities {
  draftInvoices: boolean;            // Xero true, MYOB false, QBO false
  draftBills: boolean;
  draftJournals: boolean;
  attachSourceDocument: boolean;
  readUncodedBankLines: boolean;     // MYOB true, Xero false, QBO false
  writeBankTransactions: boolean;
  readPayroll: boolean;
  writePayrollDraft: boolean;
  rateLimit: { perMinute: number; perDay: number; concurrent: number };
  tokenLifetime: { accessSec: number; refreshSec: number; reauthRequiresAdmin: boolean };
}

interface LedgerConnector {
  id: "xero" | "myob" | "qbo";
  capabilities(): LedgerCapabilities;
  // Tier C — read
  listAccounts(ctx): Promise<Account[]>;
  listTransactions(ctx, range): Promise<Transaction[]>;
  getTrialBalance(ctx, asAt): Promise<TrialBalance>;
  // Tier B — stage only. Each requires a valid ApprovalRecord.
  stageBill(ctx, draft: BillDraft, approval: ApprovalRecord): Promise<StagedRef>;
  stageJournal(ctx, draft: JournalDraft, approval: ApprovalRecord): Promise<StagedRef>;
  attachDocument(ctx, ref: StagedRef, doc: DocumentRef): Promise<void>;
  // Tier A methods DO NOT EXIST:
  //   no approve(), no post(), no pay(), no lodge(), no finalise(),
  //   no lockPeriod(), no updateTaxSettings(), no updatePayrollSettings(),
  //   no updateBankDetails(), no delete()
}
```

**[Decision]** The **conformance kit** does two jobs. The Engineering Factory's version checked that an adapter behaved correctly; this one additionally **asserts the absence of Tier A capability**. It reflects over the connector implementation and the compiled OAuth scope set and **fails the build** if a lodge/pay/finalise/delete method or scope appears. The hard lock is enforced by CI, not by discipline.

---

## 8. Router and model tiers

### 8.1 Tiers

| Tier | Intended for | Typical model class |
|---|---|---|
| **R — Rules** | Exact-match coding rules, all arithmetic, all validators, duplicate detection, ABN checks | **No model.** Deterministic code. **Target: 80–90% of all items.** |
| **T0 — Trivial** | Document type classification, field normalisation, description tidy-up, near-duplicate grouping, batch explanation | Small self-hosted model (7–32B) |
| **T1 — Standard** | Invoice/receipt field extraction, transaction coding on unmatched descriptions, supplier matching, reconciliation matching | Mid-tier (self-hosted 70B class or AU-region mid-tier cloud) |
| **T2 — Complex** | GST treatment judgement, reconciliation discrepancy diagnosis, BAS variance explanation, month-end review, payroll variance, anomaly narratives | Strong model, AU-region or self-hosted |
| **T3 — Frontier** | Year-end working papers, complex GST (mixed supplies, margin scheme, property, financial supplies), new client onboarding and COA design, second-opinion review of a BAS | Best available, high reasoning |
| **Specialist** | Embeddings, OCR/VLM, the `explainer` | Cheap, self-hosted |

### 8.2 Difficulty classification

Same three-layer approach as the Engineering Factory, re-pointed:

1. **Explicit overrides** — case type defaults, client configuration, gated accounts, value thresholds.
2. **Deterministic features (free)** — does a coding rule match? Is the supplier known? Is the amount within the historical band for this supplier? Is the account a gated one? Is the document a clean digital PDF or a phone photo of a crumpled receipt? How many prior corrections has this pattern attracted?
3. **Historical priors** — per `(client, supplier/pattern)`, what tier last succeeded and was accepted without correction. This is a strong signal very quickly in bookkeeping, because the same suppliers recur every month.

`final_tier = max(override, blend(deterministic, history))`. Low confidence escalates one tier **or** routes directly to a human — and in this domain, routing to a human is often cheaper than escalating (§14.3).

### 8.3 Model routing table **[Decision]**

| Work | Tier | Cloud allowed? | Reasoning |
|---|---|---|---|
| Coding rule match | **R** | n/a | No model. Deterministic, free, auditable, explains itself. |
| All arithmetic, cross-footing, balance checks | **R** | n/a | **Never a model, at any tier.** Non-negotiable (§9). |
| ABN / GST registration validation | **R** | n/a | API lookup against a local mirror. |
| Duplicate detection | **R** | n/a | Hashing and fuzzy matching, not inference. |
| Document type classification | T0 | AU only | Cheap, high volume; document may contain personal info. |
| Invoice/receipt extraction | T1 | **AU or self-hosted only** | Documents routinely carry names, addresses, sometimes employee details. |
| Bank transaction coding (rule miss) | T0→T1 | AU or self-hosted | Narratives contain counterparty names and, for sole traders, personal data. |
| Supplier matching, AR follow-up drafting | T1 | AU or self-hosted | Contact details are personal information. |
| GST treatment judgement | T2 | AU or self-hosted | Judgement call; cheap models are confidently wrong here. |
| Reconciliation discrepancy diagnosis | T2 | AU or self-hosted | Needs real reasoning over many candidates. |
| BAS variance explanation | T2 | AU or self-hosted | Consequential. Figures come from R; the model only explains. |
| BAS second-opinion review | T3 | AU or self-hosted | Highest-stakes recurring output. Different model family from the preparer. |
| Year-end working papers, complex GST | T3 | AU or self-hosted | Genuine difficulty; low volume, so cost is irrelevant. |
| Client onboarding / COA design | T3 | AU or self-hosted | One-off, high leverage, sets up every later decision. |
| Batch explanation (`explainer`) | T0 | **Self-hosted** | Highest-ROI role in the system (§14.3); runs on every batch, so it must be free. |
| **Payroll preparation and review** | T2 | **NEVER cloud — self-hosted only** | Employee names, addresses, DOB, pay rates, bank details, super funds. Dense personal information with no business justification for egress. |
| **Superannuation preparation** | T1 | **NEVER cloud — self-hosted only** | Same, plus super member numbers. |
| **STP data review** | T2 | **NEVER cloud — self-hosted only** | Payroll data at its most complete. |
| **Employee onboarding / TFN declarations** | — | **NEVER any model** | `restricted`. Deterministic validation only (§3.5). |
| **Anything containing a TFN, bank account + BSB, or credential material** | — | **NEVER any model, cloud or self-hosted** | Tokenised at ingest; the gateway fails the call if one is detected. |

### 8.4 Routing order **[Decision]**

The router evaluates in this order, and **cost is last**:

1. **Classification floor** — does the payload contain `restricted` data? If so, no model call is made at all.
2. **Residency** — is the payload `personal`? Restrict to self-hosted and AU-resident providers.
3. **Consent** — is this client's consent record current and does it name this provider's `disclosure_name` and jurisdiction? If not, the provider is unavailable for this client ([compliance §1.4](./australian-compliance.md#14-confidentiality-code-item-6-an-ai-model-is-a-third-party)).
4. **Capability** — can the provider do what this role needs (vision, tool use, context length)?
5. **Budget and kill switches.**
6. **Cost and historical success rate.**

Steps 1–3 are the bookkeeping-specific addition to the Engineering Factory's router, and they are the reason the gateway needs features the Engineering Factory did not (§17).

```yaml
routing:
  version: 3
  defaults: { tier: T1, budget_usd: 0.50 }
  rules:
    - name: restricted-never-models
      when: { classification: restricted }
      use: { tier: R }                      # deterministic only; no model call is constructed
    - name: payroll-self-hosted-only
      when: { case_type: [payroll_prep, super_prep], }
      use: { tier: T2, providers: [self-hosted-vllm] }
      never: { cloud: true }
    - name: rule-match-free
      when: { coding_rule_matched: true, confidence: { gte: 0.95 } }
      use: { tier: R, budget_usd: 0 }
    - name: bas-high-stakes
      when: { case_type: [bas_prep] }
      use: { workflow: bas-prep-quarterly, tier: T2, budget_usd: 15 }
      ladder: [T3, human]
      gates: [agent_signoff]
    - name: high-value-item
      when: { amount_aud: { gte: 5000 } }
      use: { tier: T2 }
      gates: [risky_item]                   # never batch-approved
    - name: gated-account
      when: { account_in: [tax, loan, related_party, director, suspense] }
      use: { tier: T2 }
      gates: [risky_item]
```

---

## 9. Verification — the Checks Engine

This replaces CI. The Engineering Factory had tests, linters and scanners; bookkeeping needs a deterministic layer that produces a number and compares it, and that **the model cannot argue with**.

### 9.1 The principle

> **The LLM classifies. Deterministic code computes. The Checks Engine recomputes independently and compares.**

Three separations enforce this:

1. **No model output is ever an amount.** A model may output an account code, a tax code, a match hypothesis, a flag, or prose. If a workflow step needs a number, it is a `custom` container or a Checks Engine function.
2. **The computation and the check are separate code paths** written against the source data independently, so a bug in one does not silently validate itself.
3. **A failed deterministic check is never escalated to a stronger model.** The Engineering Factory escalated a failed test to a better model. Here, a cross-footing failure means the data or the code is wrong, and a cleverer model will only produce a more persuasive wrong answer. **A failed `CHK-*-ARITH` or `CHK-*-CROSSFOOT` blocks and goes to a human.**

### 9.2 Check catalogue

| ID | Check | Method |
|---|---|---|
| `CHK-DE-BALANCE` | Double-entry balance | Every proposed journal's debits equal credits, to the cent. |
| `CHK-TB-BALANCE` | Trial balance balances | Sum of debits equals sum of credits across the GL. |
| `CHK-REC-BALANCE` | Bank reconciliation | Ledger balance + unpresented − undeposited **= statement closing balance**, recomputed from the statement, not from the ledger's own reconciliation report. |
| `CHK-REC-UNMATCHED` | Unmatched residual | Count and value of unmatched lines both sides; threshold per client. |
| `CHK-GST-ARITH` | GST recomputation | GST equals exactly 1/11th of the taxable portion; mixed supplies apportioned; rounding within tolerance. |
| `CHK-GST-ABN` | Supplier ABN and GST status | ABN checksum, ABN active, **GST-registered at the invoice date** per ABN Lookup `effectiveFrom`/`effectiveTo` ([ABR](https://abr.business.gov.au/Documentation/DataDictionary)). |
| `CHK-GST-RECON` | GST control reconciliation | GST collected and paid per the GL ties to the GST control accounts and to the BAS labels. |
| `CHK-GST-PATTERN` | Treatment consistency | This supplier/account combination has been coded differently in prior periods — flag. |
| `CHK-INV-FIELDS` | Valid tax invoice | The seven required fields present and well-formed ([compliance §2.4](./australian-compliance.md#24-valid-tax-invoices)). |
| `CHK-INV-1000` | $1,000 threshold | Buyer identity or ABN present where the sale is ≥ $1,000. |
| `CHK-BAS-CROSSFOOT` | BAS cross-footing | Every BAS label recomputed from the GL; G1–G20, 1A/1B, W1/W2, T1 internally consistent; 1A − 1B equals the net amount. |
| `CHK-BAS-GL-TIE` | BAS ties to the GL | Each label traces to a GL account range with a full drill-down list. |
| `CHK-BAS-VARIANCE` | Prior-period variance | Each label vs prior 4 periods; flags outside the configured band go to a human with the drill-down attached. |
| `CHK-BAS-PRIORPERIOD` | Prior period adjustments | Transactions dated in a lodged period detected and listed separately. |
| `CHK-DUP-PAYMENT` | Duplicate payment | Same supplier ABN + amount + (invoice number OR date within 5 days) within 180 days. Fuzzy on invoice number to catch `INV-001` vs `INV001`. |
| `CHK-DUP-TXN` | Duplicate transaction | Same date, amount and narrative already in the ledger. |
| `CHK-SG-AMOUNT` | Super guarantee recomputation | **12% of qualifying earnings** per QE day, recomputed from the pay run ([compliance §4.2](./australian-compliance.md#42-super-guarantee-and-payday-super--this-changed-on-1-july-2026)). |
| `CHK-SG-QE-BASE` | QE base correctness | Commissions and relevant salary-sacrifice amounts included in the base — the Payday Super change most likely to be missed. |
| `CHK-SG-DEADLINE` | Super deadline | **7 business days from the QE day**, with the whole-of-any-state public holiday rule, less clearing-house lead time. 20 business days for first contributions. |
| `CHK-SG-FUND` | Fund and choice | Fund is complying; choice of fund rules followed (choice loading otherwise). |
| `CHK-PAY-RECOMPUTE` | Pay recomputation | Gross, tax, net, super and leave recomputed **against human-configured rates** — never against an interpreted award. |
| `CHK-PAY-MINRATE` | Minimum rate floor | Computed hourly rate below the **configured** minimum for that employee → block and escalate to a human. The factory does not determine what the minimum is; it checks against what a human recorded. |
| `CHK-PAY-VARIANCE` | Pay variance | Per employee vs prior periods: hours, rate, gross, allowances, new pay items. |
| `CHK-EXP-SUBSTANTIATION` | Expense substantiation | Receipt present and legible where required; amount matches. |
| `CHK-EXP-PRIVATE-USE` | Private use | Known personal-use patterns flagged for apportionment. |
| `CHK-ACCT-VALID` | Account validity | Account exists, is active, is not a system or gated account, and tax code is permitted for it. |
| `CHK-ANOM-*` | Anomaly suite | §9.3. |
| `CHK-CONSENT` | Consent currency | This client's consent record is current and covers every provider this case will route to. Blocks the case if not. |

### 9.3 Anomaly and fraud suite

Deterministic first, model second. The model narrates; the detector decides.

| Check | Signal |
|---|---|
| `CHK-ANOM-BANKCHANGE` | A supplier's bank details differ from the last payment to that supplier. **The classic business email compromise vector.** Always a human review, never batched, never auto-staged. |
| `CHK-ANOM-NEWSUPPLIER` | First-ever transaction with a supplier, above a value threshold. |
| `CHK-ANOM-ROUNDAMT` | Suspiciously round amounts, or amounts just under an approval threshold. |
| `CHK-ANOM-WEEKEND` | Transactions outside the client's normal operating pattern. |
| `CHK-ANOM-BENFORD` | Benford's law deviation across a period's transaction set. |
| `CHK-ANOM-DUPSUPPLIER` | Two supplier records with similar names or the same bank account. |
| `CHK-ANOM-ABNMISMATCH` | Supplier trading name does not match the ABN's registered entity name. |
| `CHK-ANOM-VELOCITY` | Transaction volume or value for a supplier far outside its historical band. |
| `CHK-ANOM-GHOSTEMP` | A payroll employee with no leave taken, no super fund change and a bank account shared with another employee. |

### 9.4 Confidence and the auto-accept threshold

Confidence is **calibrated**, not a raw model self-report. Per `(client, case_type, pattern)`:

```
confidence = calibrate(
    rule_specificity,          # exact supplier+amount rule > supplier rule > keyword rule
    extraction_field_confidence,
    model_self_report,
    historical_acceptance_rate # what fraction of this pattern's items were accepted unchanged
)
```

Calibration is measured against actual human acceptance and recalculated weekly. A pattern whose items are corrected 20% of the time has its confidence reduced regardless of what the model reports.

Four bands, all per-client configurable:

| Band | Default | Behaviour |
|---|---|---|
| **Auto-stage** | ≥ 0.95 **and** all checks pass **and** amount below threshold **and** not a gated account | Staged, presented grouped for batch approval, included in the mandatory sample |
| **Review** | 0.70 – 0.95 | Individually presented with the proposal pre-filled and its rationale |
| **Exception** | < 0.70, **or** any check failed | Top of the queue with the failure explained; no proposal pre-filled where the failure is arithmetic |
| **Block** | Arithmetic/cross-footing failure, `restricted` data issue, `CHK-ANOM-BANKCHANGE`, missing consent | Case cannot proceed; human must resolve |

**[Decision]** New clients start at a **0.99 threshold for the first 60 days or 500 items**, whichever is later, and the threshold relaxes only as measured acceptance justifies it. The failure mode this prevents — a confident model systematically miscoding a new client's unfamiliar chart of accounts, discovered at BAS time — is the one that loses the client.

---

## 10. Evidence, provenance and audit

### 10.1 The provenance record

Every staged or posted item carries one, immutable, hash-chained, 7-year retention:

```yaml
item_id: 01HQ8F...
client: acme-pty-ltd
period: 2026-11
source:
  kind: document
  object_ref: s3://evidence/acme/2026/11/01HQ8F.pdf
  sha256: 9f2a...
  received_at: 2026-11-14T02:11:09Z
  received_via: capture_email
  original_filename: "INV-4471 Nguyen Plumbing.pdf"
extraction:
  engine: factory-vlm
  engine_version: 2.3.1
  model: self-hosted/qwen-vl-32b
  fields:
    supplier_abn:  { value: "51824753556", confidence: 0.99, bbox: [...] }
    invoice_date:  { value: "2026-11-02",  confidence: 0.97, bbox: [...] }
    total:         { value: 1430.00,       confidence: 0.99, bbox: [...] }
    gst:           { value: 130.00,        confidence: 0.98, bbox: [...] }
decision:
  basis: model                 # or: rule
  rule_id: null
  profile_rev: coder@v7
  prompt_rev: coder-prompt@v4
  model: self-hosted/llama-70b
  proposed: { account: "6-1200", tax_code: "GST on Expenses" }
  rationale: "Plumbing maintenance at the Richmond site; matches 14 prior bills from this supplier."
  alternatives: [{ account: "6-1400", score: 0.11 }]
  confidence: 0.93
checks:
  - { id: CHK-INV-FIELDS,  verdict: pass }
  - { id: CHK-GST-ARITH,   verdict: pass, computed_gst: 130.00, stated_gst: 130.00 }
  - { id: CHK-GST-ABN,     verdict: FAIL, detail: "supplier GST registration ended 2026-08-14",
      source: "abnlookup", looked_up_at: "2026-11-14T02:11:44Z" }
  - { id: CHK-DUP-PAYMENT, verdict: pass }
approval:
  approver: chris@practice.com.au
  approver_role: registered_bas_agent
  tpb_registration: "25xxxxxx"
  decision: recoded
  from: { account: "6-1200", tax_code: "GST on Expenses" }
  to:   { account: "6-1200", tax_code: "GST Free Expenses" }
  reason_code: gst-treatment
  note: "Supplier deregistered from GST in August — no credit claimable."
  rendered_payload_sha256: 7c41...     # exactly what the approver saw
  approved_at: 2026-11-14T09:22:31Z
posting:
  ledger: xero
  tenant: 9f8e...
  staged_as: draft_bill
  ledger_doc_id: "a1b2c3..."
  api_request_id: "req_01HQ..."
  posted_at: 2026-11-14T09:22:40Z
chain:
  prev_hash: 3d9f...
  hash: 8b2c...
```

### 10.2 What this is for

| Audience | What they need | Where it comes from |
|---|---|---|
| **ATO auditor** | Source document, why it was coded this way, who approved it, that the record has not been altered | `source`, `decision`, `approval`, `chain` |
| **Client's accountant at year end** | Drill-down from any balance to the underlying documents | Working-paper pack generated from the chain |
| **TPB (s 15 / s 40)** | That the registered agent's review was meaningful, and that a quality management system exists | `approval.rendered_payload_sha256`, sampling records, configuration history |
| **OAIC (breach assessment)** | Whose personal information was in scope for a given run | Run-level subject index (§10.4) |
| **The practice** | Why the factory got something wrong, and whether it is systemic | `decision`, reason codes, the learning loop |

### 10.3 Supervision evidence

The TPB's supervision test is "direct, oversee and check" ([compliance §1.2](./australian-compliance.md#12-supervision-the-registered-agent-owns-the-work-product)). The factory produces evidence for each limb:

- **Direct** — coding rules, workflows, check configuration and thresholds are human-authored, versioned, and attributed.
- **Oversee** — the Operator Console presents evidence and confidence, and the approval record captures what was rendered.
- **Check** — mandatory sampling of auto-accepted items (§4.5) with per-reviewer, per-client, per-period sampling reports; and a **quarterly accuracy report** comparing what the factory proposed against what was ultimately correct.

These three are exportable as a **QMS pack** for s 40.

### 10.4 Audit log and the subject index

Append-only, hash-chained **[Carried]**, covering: configuration changes, rule promotions, approvals, consent changes, provider additions, TFN vault access, kill switches, connector authorisations, and every ledger write.

**New requirement with no Engineering Factory analogue:** a **subject index** per run recording *which client, which entity, and which individuals' records* were in scope — even after the prompt payload has expired at 30 days. Without it, the 30-day NDB assessment clock ([compliance §5.4](./australian-compliance.md#54-notifiable-data-breaches)) forces you to assume every client was affected.

---

## 11. The learning loop

When a human recodes an item, that correction is the most valuable signal the system produces. **Four channels, none of which involves training on client data.**

### 11.1 Rule promotion (primary)

A correction generates a **candidate rule**:

```yaml
candidate_rule:
  id: R-ACME-0217
  client: acme-pty-ltd
  derived_from: [item 01HQ8F, item 01HQ9K, item 01HQA2]   # 3 corrections, same pattern
  match:
    supplier_abn: "51824753556"
    date_from: "2026-08-14"
  set:
    tax_code: "GST Free Expenses"
  rationale: "Supplier GST registration ended 2026-08-14 (ABN Lookup)."
  evidence: { corrections: 3, would_have_affected: 14, confidence: 0.97 }
  status: pending_human_acceptance
```

**[Decision]** Rules are **proposed, never auto-promoted.** Promotion thresholds: ≥ 3 corrections of the same pattern, or 1 correction where the basis is an external fact (an ABN Lookup result, a client instruction). A proposed rule shows **what it would have changed historically** before acceptance. Accepted rules are versioned config, reviewable, and reversible — and a rule that starts producing corrections is automatically demoted to proposed.

This channel is the economic engine of the whole system: every promoted rule permanently moves items from a model call to a free deterministic match (§14).

### 11.2 Exemplar retrieval (not training)

Corrected items become **retrieval exemplars** scoped to that client: at inference, the coder role retrieves the k most similar prior decisions for this client and includes them as few-shot examples. Exemplars live in the client's own data boundary, carry the same classification, and are deleted with the client's data. **No weights are updated anywhere.**

### 11.3 Routing and confidence calibration

Per `(client, case_type, pattern, tier)`: acceptance rate, correction rate, cost, latency. Feeds §9.4's calibration and the router's tier choice. A pattern with a high correction rate is **escalated** to a stronger tier, not demoted — the opposite of the Engineering Factory's cost-saving bandit, because here an error costs far more than a token (§14.3).

### 11.4 Cross-client learning — tightly constrained **[Decision]**

Genuinely useful cross-client signal exists ("ABN 51824753556 is coded to a repairs-and-maintenance account in most practices"). It is also the easiest way to create a confidentiality breach.

The constraints:

- **Opt-in per client**, recorded in the consent artefact. Default off.
- **ABN-level only** — business entities, never individuals, never sole traders whose ABN identifies a person.
- **Aggregate only** — the exported unit is `(supplier_abn, account_category, count)` where count ≥ a k-anonymity floor (default 5 clients). Never an amount, a narrative, a date, or a client identifier.
- **Account *category*, not account code** — chart of accounts codes differ per client, so the shared artefact maps to a standard category and the client's own mapping resolves it locally.
- **Suggestion only** — a cross-client prior can raise a proposal's rank; it can never auto-apply.
- **CDR lineage.** Where a derived artefact traces to CDR data, Privacy Safeguard 12's deletion-extends-to-derived-data rule applies ([compliance §6](./australian-compliance.md#6-consumer-data-right--open-banking)). Derived artefacts therefore carry **source consent lineage** and are deletable by consent, which is why §11.1's rules record `derived_from`.

**Never:** fine-tuning on client data; embedding client transactions in a shared vector store; using one client's narratives as exemplars for another.

---

## 12. Entry points and the operator surface

Chris works from Claude Code CLI and Cursor via MCP. **A bookkeeping operator will not.** The design therefore has two distinct surfaces with different users, and conflating them is the most likely product mistake.

### 12.1 The Operator Console — a review queue, not a dashboard

The bookkeeper's entire day is: look at a proposed thing, decide, move on. The console is optimised for **seconds per item**, because that is the unit the economics turn on (§14.3).

**Review Queue (the main screen).**

- One item at a time, or one **group** at a time where items share a decision basis.
- **Split view:** the source document rendered on the left with extracted fields highlighted in place; the proposal on the right.
- **One-line rationale** from the `explainer`, plus the checks that passed, collapsed by default.
- **Keyboard-first:** `A` accept · `R` recode (type-ahead account search) · `Q` query the client · `E` escalate to the agent · `S` split · `J`/`K` navigate. The mouse is optional. A trained operator should clear a simple item in **under 3 seconds**.
- **Exceptions first,** then grouped auto-staged batches, then the mandatory sample.
- **Recode requires a reason code** from a small taxonomy — `wrong-account`, `gst-treatment`, `wrong-supplier`, `duplicate`, `personal-use`, `wrong-period`, `extraction-error`, `needs-client-info`, `other` — which drives the learning loop (§11) and the quality metrics. **[Carried]** from the Engineering Factory's feedback taxonomy, re-pointed.
- **Undo** on everything, until the batch is submitted.

**Batch approval.** Group summary, mandatory sample, the attestation, and the rendered-payload hash (§4.5).

**Client workspace.** Per client: obligation calendar with a traffic-light status, open queries, exception register, period close status, and a "what is blocking this BAS" view.

**Client query inbox.** Outbound requests for missing information, grouped per client so a client gets one email with eight questions rather than eight emails. Client-facing magic-link upload page; responses attach back to the originating items automatically.

**BAS pack.** Read-only working papers, every label traced to the GL, variance analysis, and the registered agent's sign-off. Ends with **"Record lodgement"** — the agent lodges in their own DSP software and pastes the ATO receipt number back. The factory tracks the obligation to completion without ever touching the lodgement channel.

**Exception register.** Anomalies, duplicates, variance flags, with disposition and age.

### 12.2 Client surface (Phase 2)

A narrow, high-value surface: a magic-link page to upload a requested receipt, answer a coding question, and see what the bookkeeper is waiting on. No ledger access. This is where the `AwaitingClient` state gets resolved, and resolving it faster is worth more than most model improvements.

### 12.3 Chris's surfaces **[Carried]**

Unchanged from the Engineering Factory: the **Control Panel** (routing rules, providers, workflows, checks, agent profiles, usage and cost, audit, kill switches), the **`factory` CLI**, and the **Factory MCP server** registered in Claude Code and Cursor, exposing `factory_case_status`, `factory_inbox`, `factory_answer_gate`, `factory_client_status`, `factory_check_run`, `factory_cancel`.

Chris's MCP surface is for **building and operating** the factory. It is deliberately **not** a way to approve bookkeeping work — approvals belong in the Operator Console where the evidence is rendered and the payload hash is captured. An MCP "approve" tool would quietly destroy the s 15 evidence trail by letting someone approve without seeing anything.

---

## 13. Data model

Postgres unless noted. ULIDs. All tables carry `tenant_id`.

| Entity | Key fields |
|---|---|
| `tenant` | id, name, practice_abn, tpb_registration, settings |
| `client` | id, tenant_id, name, abn, acn, entity_type, gst_registered, gst_cycle, payg_cycle, classification, consent_rev_id, agent_linkage, onboarded_at, status |
| `consent` + `consent_rev` | client_id, scope (providers[], jurisdictions[], cross_client_opt_in), signed_by, signed_at, document_ref, expires_at; revs immutable |
| `entity_file` | id, client_id, ledger (xero/myob/qbo), tenant_ref, connector_auth_ref, capabilities_snapshot, last_sync_at |
| `obligation` | id, client_id, type, cycle, due_date, concession_eligible, concession_basis, lead_times (jsonb), status, lodgement_receipt, lodged_at, lodged_by |
| `period` | id, client_id, type, start, end, status (open/working/review/handed_off/closed) |
| `case` | id, client_id, period_id, obligation_id?, case_type, workflow_rev_id, status, difficulty, classification_snapshot, budget_usd, spent_usd, item_count, deadline_at, priority |
| `case_event` | case_id, ts, from_status, to_status, actor_type, actor_id, reason, payload |
| `item` | id, case_id, kind, source_ref, extraction (jsonb), decision (jsonb), confidence, check_results (jsonb), status, amount_aud, account, tax_code, staged_ref, classification |
| `run` | id, case_id, step_id, role, attempt, tier, profile_rev_id, provider_id, model, status, tokens, cost_usd, cost_source, item_range, transcript_ref, **subject_index_ref** |
| `check_result` | run_id?, item_id?, check_id, verdict, computed (jsonb), expected (jsonb), detail |
| `coding_rule` + `coding_rule_rev` | client_id, match (jsonb), set (jsonb), rationale, derived_from[], status (proposed/active/demoted), accepted_by, accepted_at, hit_count, correction_count |
| `approval` | id, case_id, item_ids[], batch_group, approver_id, approver_role, tpb_registration, decision, reason_codes[], note, **rendered_payload_sha256**, sample_item_ids[], attested, approved_at |
| `provenance` | item_id, record (jsonb), prev_hash, hash, created_at — **append-only, 7 years** |
| `gate` | id, case_id, type, status, assignees, sla_at, decided_by, decision |
| `client_query` | id, client_id, item_ids[], question, sent_at, chased_at[], answered_at, response_ref |
| `anomaly` | id, client_id, item_id?, check_id, severity, status, disposition, disposed_by |
| `document` | id, client_id, object_ref, sha256, perceptual_hash, mime, received_via, received_at, retention_until |
| `tfn_vault` | subject_ref, token, ciphertext, key_id, created_at — **separate store, separate key, access-logged** |
| `tfn_access_log` | token, accessor, purpose, at |
| `provider` | id, kind, base_url, **disclosure_name**, **jurisdiction**, data_policy tags, auth_secret_ref, enabled |
| `workflow` + `workflow_rev`, `agent_profile` + `_rev`, `prompt_template` + `_rev`, `routing_ruleset_rev`, `check_definition_rev` | **[Carried]** — immutable revs; every run pins the revisions it used |
| `budget`, `kill_switch`, `notification`, `notification_policy`, `audit_log` | **[Carried]** |
| ClickHouse `usage_ledger`, `spans` | **[Carried]** |

**Key invariants.** (1) **[Carried]** A run references immutable revisions of everything it used. (2) **New:** no ledger write exists without a matching `approval` row whose `rendered_payload_sha256` covers that item. (3) **New:** no row anywhere outside `tfn_vault` contains a plaintext TFN or full bank account number.

---

## 14. Cost model and unit economics

This domain is high-volume and low-value-per-item, so the unit economics decide whether the thing is a business. The conclusion is counter-intuitive and it should drive the build.

### 14.1 Where the money actually goes

> **At bookkeeping volumes, model cost is noise. Human review time is the entire cost structure. Therefore: spend more per item on models when doing so reduces human review minutes.**

That inverts the Engineering Factory's cheapest-tier-first instinct, and it is the most important economic statement in this document.

### 14.2 The model

```
cost_per_item =
      rule_hit_rate        × $0
  + (1 − rule_hit_rate)    × (model_tokens × token_rate)
  +  ocr_cost_per_page     × pages
  +  human_review_rate     × review_seconds × (loaded_hourly_rate / 3600)
  +  amortised_infra_per_item
```

**Rates are illustrative and must be re-checked at build time. Token prices change frequently and are not asserted as current fact here.** The structure, not the numbers, is the point. Loaded bookkeeper cost is taken as **A$60/hour = A$1.00/minute = A$0.0167/second** — adjust for your own labour cost.

### 14.3 Worked examples

**Per bank transaction coded** — client with 1,000 transactions/month, steady state after 3 months of rule accumulation.

| Component | Assumption | Cost |
|---|---|---|
| Rule hits | 85% → 850 items, no model | $0 |
| Model calls | 150 items at T1, ~800 in / 100 out tokens | ~$0.60 total (illustrative) |
| Auto-staged | 120 of the 150 clear the confidence threshold | — |
| Human: exceptions | 30 items × 10 s | 5.0 min |
| Human: mandatory sample | 5% of 970 auto items = 49 × 5 s | 4.1 min |
| Human: batch approvals | 6 groups × 20 s | 2.0 min |
| **Human total** | **11.1 min × $1.00** | **$11.10** |
| **Total** | | **≈ $11.70/month → $0.0117 per transaction** |

**The model is 5% of the cost. The human is 95%.** A manual bookkeeper coding 1,000 transactions at 15 seconds each spends 4.2 hours ≈ $250. The factory's value is the ~$238 of human time it removes, not the token efficiency.

**Sensitivity — the number that matters.** Raise the rule hit rate from 85% to 92% and exceptions fall from 30 to ~16, saving ~2.3 min ≈ $2.30/month/client — a 20% cost reduction, from better *rules*, at zero model cost. Alternatively, moving the 150 model calls from T1 to T2 costs perhaps $2.40 more but, if it lifts the auto-stage rate from 80% to 92% of those items, removes 18 exceptions ≈ 3 min ≈ $3.00. **Net positive. Routing up pays.**

**Per invoice extracted (AP).**

| Component | Assumption | Cost |
|---|---|---|
| OCR/VLM extraction | Self-hosted VLM, 1–2 pages | ~$0 marginal (GPU amortised below) |
| Coding | 30% rule miss at T1 | ~$0.004 |
| Checks | Deterministic | $0 |
| Human: 20% exception rate | 0.2 × 20 s | 4 s |
| Human: batch share | — | 2 s |
| **Human total** | **6 s × $0.0167** | **$0.10** |
| **Total** | | **≈ $0.11 per invoice** |

Against a manual 90 seconds per bill ($1.50), that is a ~93% reduction. Commercial capture tools typically price per document in the A$0.20–0.60 range, so self-hosted extraction is competitive **provided the GPU is already paid for** (§14.4).

**Per BAS prepared.**

| Component | Assumption | Cost |
|---|---|---|
| Preflight + compute + cross-foot | Deterministic containers | $0 |
| Variance explanation | T2, large GL context | $1–4 |
| Second-opinion review | T3 | $2–6 |
| Working papers + explainer | Containers + T0 | ~$0.20 |
| Registered agent review | 30 min (BAS is always 100% reviewed) | $30 |
| **Total** | | **≈ $33–40, of which model is $3–10** |

A manual BAS prep for a small client is commonly 2–4 hours ($120–240). Even at a 30-minute review the factory is a 3–6× reduction, and the agent's 30 minutes are spent on judgement rather than on adding up columns.

**Per payday super schedule** (new, and newly frequent under Payday Super). Deterministic computation, T1 variance check, ~3 min of agent review per pay cycle ≈ $3. For a fortnightly client that is ~$78/year — modest, but it recurs 26 times instead of 4, which is the point: Payday Super multiplies the *task count*, which is exactly the kind of work the factory absorbs well.

### 14.4 Infrastructure and the honest self-hosted figure

**[Decision]** The Engineering Factory shows self-hosted usage as **free (tokens only, no $)** **[Carried]** in the usage dashboard, and that is retained for comparability. But the business case must not pretend the GPU is free.

A single GPU capable of serving a 32B-class model and a VLM concurrently, whether rented or owned, is a real monthly cost. At an indicative **A$400–1,200/month** (depends entirely on the card, hosting and utilisation — **[Flag]**, price it properly before committing), amortised across clients:

| Clients | Infra per client/month | As a share of a $12/month bank-coding client |
|---|---|---|
| 5 | $80–240 | **Prohibitive** |
| 25 | $16–48 | Still dominant |
| 100 | $4–12 | Comparable to the work itself |
| 300 | $1.33–4 | Negligible |

**The implication is a staged inference strategy, and it is a real recommendation, not a hedge:**

- **Phase 1 (under ~25 clients):** AU-region zero-retention cloud providers with per-client consent for `business` and `personal` data. Keep a small local model for the `explainer` and document classification only (those run on everything, so even a modest local model pays for itself). Do not buy a GPU.
- **Phase 2 (25–100 clients):** add self-hosted inference for the `personal` and payroll paths, where the compliance argument is strongest and the AU-cloud alternative requires the most consent papering.
- **Phase 3 (100+):** self-hosted becomes cheaper than cloud for the T0/T1 volume tiers, and the compliance posture becomes a selling point rather than a cost.

This sequencing also matches the compliance reality: payroll is where self-hosting is close to mandatory (§8.3), and payroll is a Phase 3 case type.

### 14.5 Metrics to track from day one

Cost per item by case type · **human seconds per item** (the headline) · rule hit rate by client · auto-stage rate · **correction rate** by pattern and tier · exception rate · cost per BAS prepared · model cost as a share of total · time from document receipt to staged · time from case creation to approval · obligations met on time (the metric the client actually cares about).

---

## 15. Security

**[Carried] in full** from the Engineering Factory §12: sandbox isolation (one per run, non-root, default-deny egress, auto-destroy), secrets in Vault with only scoped tokens and gateway virtual keys reaching sandboxes, hash-chained audit, kill switches enforced at orchestrator + gateway + runner, supply-chain pinning and image signing, RBAC (simple roles while solo), backups at **RPO ≤ 15 min / RTO ≤ 4 h**.

Additions specific to this domain:

| Control | Detail |
|---|---|
| **TFN vault** | Separate store, separate key, per-access audit log, no bulk export path, no rendering by default. |
| **Three-layer TFN defence** | Ingest tokeniser; gateway detector that **fails the call**; periodic scanner across all stores. Each assumes the others fail. |
| **Bank detail change detection** | `CHK-ANOM-BANKCHANGE` is a security control, not a bookkeeping one. Business email compromise targeting supplier bank details is the highest-value attack against a bookkeeping practice, and an AI that processes emailed invoices is a new path to it. Never batched, never auto-staged, always human-reviewed against an out-of-band confirmation. |
| **Prompt injection via source documents** | A supplier invoice is **untrusted input**. An attacker who can email the capture inbox can put text in a PDF. Mitigations: the extractor's output is a **constrained schema**, not free text; no tool use in the extractor role; amounts come from the Checks Engine, not the model; the model never selects which ledger to write to; and every write requires a human-approved record. The Engineering Factory's "no secrets in the sandbox to steal" principle applies equally here. |
| **Capture inbox hardening** | SPF/DKIM/DMARC verification, sender allowlist per client, attachment type and size limits, malware scanning, and a quarantine queue for unverified senders. |
| **Connector token hygiene** | Tokens held by the orchestrator only, never in a sandbox; MYOB's 7-day refresh watchdog (§6.6); scope drift detection at every refresh — if the granted scopes exceed the Tier B/C set, the connector is disabled and alerted. |
| **Kill switch — "freeze writes"** | A dedicated switch that stops all ledger writes while leaving reads and analysis running. A different blast radius from the global stop, and the one you want at 2am. |
| **No agent credentials, ever** | myID, machine credentials and RAM authorisations never exist in the system (§4.1). |

---

## 16. Tech stack

**[Carried] where there is no reason to diverge.**

| Layer | Choice | Note |
|---|---|---|
| Control plane / runners | **Go** **[Carried]** | |
| Operator Console, Control Panel, MCP | **TypeScript** (Next.js) **[Carried]** | The Operator Console is the more demanding UI — keyboard-first, document rendering, fast. |
| Workflows | **Temporal** **[Carried]** | Durable waits for approvals, client queries and statutory deadlines. |
| LLM gateway | **LiteLLM behind our interface** **[Carried]** | **Diverges:** needs TFN detection, residency routing and per-client consent enforcement in our wrapper, not in LiteLLM. |
| **Checks Engine** | **Go, with exact decimal arithmetic** | **New.** Never floating point for money. `shopspring/decimal` or equivalent. Checks are pure functions over typed inputs with golden-file tests, and every check has a deliberately-broken fixture proving it fails. |
| **BAS / payroll computation** | **Containerised, versioned per income year** | **New.** A BAS computed for FY26 must stay reproducible after FY27 rules land. Container tag per income year; the provenance record pins it. |
| OCR / VLM | Self-hosted VLM + a traditional OCR fallback (Tesseract/PaddleOCR) | Two engines disagreeing is a useful confidence signal. |
| Transactional DB | **Postgres** **[Carried]** | pgvector for exemplar retrieval. |
| Analytics / ledger | **ClickHouse** (Postgres until volume hurts) **[Carried]** | |
| Object store | **MinIO with object lock** | **Diverges:** object lock and a 7-year lifecycle, not 30 days. |
| Tracing | OTel + **Langfuse** **[Carried]** | |
| Sandboxes | Docker Compose → Kubernetes + gVisor **[Carried]** | |
| Secrets | Vault / cloud KMS **[Carried]** | Plus a separately-keyed TFN vault. |
| Notifications | Email always; Telegram if easy **[Carried]** | Plus SMS for overdue obligations and Payday Super only. |
| Self-hosted inference | vLLM | |

---

## 17. Shared code with the Engineering Factory — and the recommendation

**[Decision] One platform, two domain packs. Share the control plane; do not share the domain. Extract the shared core when the second pack ships — not before.**

### 17.1 What genuinely shares

| Component | Shared? | Notes |
|---|---|---|
| **LLM gateway** | **Yes, with core changes** | Virtual keys, metering, budgets, price book, fallback, traces are identical. Bookkeeping **adds to the core**: residency-aware routing, per-subject consent enforcement, and a detector that fails a call on a forbidden pattern. These are generally useful — the Engineering Factory would benefit from them for regulated repos — so they belong in the core, not the pack. |
| **Orchestrator** | **Yes** | Temporal, durable workflows, the YAML workflow engine, step types (`role`/`verifier`/`gate`/`notify`/`wait_for`/`branch`/`custom`), retries, watchdogs, single-writer discipline. Bookkeeping adds `fanout_items` — which is just the Engineering Factory's deferred Phase 2 fan-out, generalised. |
| **Router** | **Yes** | Tiers, rules DSL, ladders, classification-before-cost. The *constraint sources* differ (repo classification vs client consent and residency), but the evaluation order and the engine are the same. |
| **Config registry** | **Yes** | Immutable revisions, config-as-code in git, PR-style review for changes **[Carried]**. |
| **Audit log** | **Yes** | Append-only, hash-chained. |
| **Notifications** | **Yes** | Routing, escalation chains, dedup, quiet hours, acknowledgement tracking. |
| **Policy engine** | **Yes** | Same engine; different policy sets. |
| **Observability** | **Yes** | OTel, Langfuse, usage ledger, cost attribution. |
| **Secrets, sandboxing, kill switches** | **Yes** | Identical. |
| **Dashboard shell** | **Yes** | Auth, nav, config editors, usage views, audit viewer, kill switches. |
| **Task/run/gate data model** | **Mostly** | Needs one generalisation: the Engineering Factory's task → one artefact (a PR); bookkeeping's case → many items. Adding an **`item`** layer to the core is a real change but a clean one, and the Engineering Factory can ignore it. |

### 17.2 What must diverge

| Component | Why |
|---|---|
| **Adapters vs connectors** | Driving Claude Code has nothing in common with driving the Xero API. Same *pattern* (capability-declaring plugins, conformance kit), zero shared code. |
| **Verifier** | Tests/linters/scanners vs the Checks Engine. Completely different. |
| **Domain data model** | repo/branch/PR/diff vs client/entity/period/item/provenance. |
| **Review surface** | A diff viewer vs a document-and-proposal review queue. Different users, different interaction model, different performance requirements. |
| **The hard lock** | "Never merge" is one boolean. The Tier A/B/C table is a domain-specific policy set with regulatory citations. |
| **Intake** | Webhooks and issues vs ledger sync, document capture and a **statutory obligation calendar**. |
| **Retention** | 30 days vs 7 years with object lock. |
| **Artefacts** | Diffs and transcripts vs provenance chains and working papers. |

### 17.3 The recommendation, with the caveat

**Build it as one platform with two packs.** The shared surface is genuinely large — roughly the whole control plane — and the operational burden of running two Temporal clusters, two gateways, two audit logs and two sets of kill switches as a solo operator is a strong independent argument for one system.

**But do not abstract first.** Three concrete risks: premature abstraction of a domain you have only designed, not built; coupling that makes a bookkeeping deadline block an engineering fix; and the gateway becoming a bottleneck for both. The sequence that manages them:

1. **Build the Engineering Factory's Phase 1 as planned**, but with one change: write the gateway, orchestrator, router, config registry, audit and notifications as **domain-agnostic packages from the start** (`internal/core/...`), with the engineering specifics in `internal/packs/engineering/...`. That costs very little at the time and is the whole ballgame later.
2. **Build the Bookkeeping Factory's Phase 1 as `internal/packs/bookkeeping/...`** against that core, fixing core gaps as they appear (the `item` layer, residency routing, consent enforcement, retention policy).
3. **Only then** decide whether the core is worth publishing as a separate artefact.

**Deployment [Decision]: separate instances, shared code.** One binary, two deployments, two databases. The data sensitivity profiles are different enough — a bookkeeping instance holds TFNs and bank details for other people's businesses — that co-tenanting them with a code-execution system that runs arbitrary agent-written commands in sandboxes is a blast-radius decision you would regret. Share the source; do not share the process or the database.

---

## 18. Phased roadmap

Same shape as [`../phase-1-build-plan.md`](../phase-1-build-plan.md).

### Phase 0 — Spike (prove the thesis)

Prove the two things that are genuinely uncertain: **that extraction plus checks beats a human on accuracy for a real document set**, and **that the review loop is fast enough to pay**.

- Xero connector: read-only + stage one draft bill with an attached PDF.
- Self-hosted VLM extraction on **100 real (or realistic) Australian supplier invoices**.
- Checks Engine with 6 checks: `CHK-INV-FIELDS`, `CHK-INV-1000`, `CHK-GST-ARITH`, `CHK-GST-ABN`, `CHK-DUP-PAYMENT`, `CHK-ACCT-VALID`.
- ABN Lookup integration with a local bulk-extract mirror.
- TFN tokeniser + gateway detector, with a test that proves a TFN in a document never reaches a model.
- A crude review queue — just enough to time it.

**Exit:** field-level extraction accuracy measured against a hand-labelled set; checks catch every seeded error; **measured median human seconds per item under 10**; one draft bill lands in Xero with its PDF attached and a complete provenance record.

### Phase 1 — MVP (Chris solo, 1–3 pilot clients)

Three case types, chosen because their API story is clean and their value is immediate: **`ap_extraction`**, **`gst_review`**, **`bas_prep`**.

- **Ledger:** Xero only. **[Decision]** — Xero has the only real draft tier, the best sandbox, and the largest AU share. MYOB in Phase 2 (see **Q6**).
- **Intake:** capture email inbox, manual upload, ledger sync, obligation calendar.
- **Case types:** `ap_extraction` (stage draft bills), `gst_review` (read-only exception report), `bas_prep` (working-paper pack, handed off for lodgement).
- **Checks Engine:** the invoice, GST, duplicate, BAS cross-footing and trial-balance checks (§9.2).
- **Roles:** `intaker`, `extractor`, `coder`, `preparer`, `explainer`; `reviewer` on BAS only.
- **Router:** tiers R/T0/T1/T2/T3; classification → residency → consent → cost; AU-region cloud providers plus a small local model for `explainer` and classification.
- **Orchestrator:** Temporal; the workflows above; `fanout_items`; `batch_approval` and `agent_signoff` gates; obligation-deadline watchdogs.
- **Operator Console:** review queue, batch approval with attestation, client workspace, client query inbox, BAS pack with "record lodgement".
- **Learning loop:** correction capture, candidate rule generation, human acceptance.
- **Provenance:** full chain, 7-year MinIO with object lock.
- **TFN handling:** tokeniser, vault, gateway detector, store scanner.
- **Consent:** per-client consent artefact naming each provider and jurisdiction; `CHK-CONSENT` blocks a case without one.
- **Compliance artefacts:** engagement-letter template with s 45 disclosures; the **APP 1.7 automated-decision disclosure generated from configuration** (due **10 December 2026**); a QMS pack export.
- **Chris's surfaces:** Control Panel, `factory` CLI, Factory MCP in Claude Code and Cursor.
- **Ops [Carried]:** Postgres PITR RPO ≤ 15 min / RTO ≤ 4 h; health alerts to email/Telegram.

**Exit criteria:**
1. Three pilot clients' AP processed end to end for a full month.
2. A complete BAS prepared, reviewed and handed off — **with the factory having had no lodgement capability at any point**.
3. Median human seconds per AP item **< 8**.
4. Rule hit rate **> 60%** by month 3 on a pilot client.
5. **Zero** Tier A capability present — proven by the conformance kit, not by inspection.
6. **Zero** TFNs in any store outside the vault — proven by the scanner.
7. Every item traceable to a source document and an approver.
8. A registered BAS agent has reviewed the Tier A/B/C split and the consent wording.
9. Correction rate measured and trending down.
10. Obligation calendar fires correctly for a real BAS deadline.

### Phase 2 — Practice-ready

- **MYOB connector** (and the refresh-token watchdog); QBO assessed.
- **`bank_coding`** via the route chosen in **Q6** — starting with bank-rule generation (§7.2 route C).
- `bank_rec`, `expense_receipts`, `month_end`, `ar_followup`, `anomaly_scan`, `onboarding`.
- Client portal (§12.2) — resolving `AwaitingClient` faster is worth more than most model improvements.
- Cross-client learning, opt-in, with k-anonymity (§11.4).
- Self-hosted inference for the `personal` path.
- Dext connector if the client base already uses it.
- Multi-user: operator / reviewer / registered agent roles, separation of duties.

### Phase 3 — Payroll and scale

- **`payroll_prep`, `super_prep`** — self-hosted inference mandatory; `CHK-PAY-*` and `CHK-SG-*` suites; Payday Super per-payday cadence.
- `year_end` working papers.
- CDR data access via a representative or OSP arrangement, if **Q6** went that way.
- Accuracy benchmarking, calibrated confidence, bandit tier tuning (**upward**, not downward — §11.3).
- Practice-scale: 100+ clients, capacity planning, GPU economics (§14.4).

### Explicitly never

Lodgement of anything · payment of anything · award interpretation · browser automation against ATO portals · holding agent credentials · training on client data · auto-approval of any item without a recorded human decision.

---

## 19. Key risks

| Risk | Mitigation |
|---|---|
| **A confidently wrong coding survives review and lands in a lodged BAS** | Mandatory sampling; calibrated confidence with new-client lockdown; deterministic checks that cannot be argued with; BAS always 100% reviewed; a restatement workflow for discovered errors. |
| **Review theatre — the human clicks approve without looking** | The approval records a hash of what was rendered; sampling cannot be dismissed without viewing; per-reviewer accuracy is measured; grouping by decision basis makes review genuinely tractable rather than nominally so. |
| **Xero's API will never support bank coding** | Accepted as permanent (§7.2); Phase 1 avoids it entirely; **Q6** decides the route. |
| **MYOB's 7-day refresh token breaks unattended runs** | Dedicated watchdog from day 5; documented admin re-auth runbook; a factor in the MYOB-vs-Xero decision. |
| **Prompt injection via a supplier invoice** | Constrained output schema; no tool use in the extractor; amounts from the Checks Engine only; human approval on every write; capture inbox hardening (§15). |
| **Supplier bank-detail fraud, amplified by automation** | `CHK-ANOM-BANKCHANGE` always human-reviewed, never batched; out-of-band confirmation required; no payment capability exists at all. |
| **A TFN reaches a model** | Three independent layers (§15); a leak is a loud failure, not a silent one; periodic store scanning. |
| **Consent drift — a provider is added and clients' consents no longer cover it** | Provider registry drives the consent artefact; `CHK-CONSENT` blocks any case whose routing exceeds consent; adding a provider raises a re-papering task per client. |
| **Statutory deadline missed** | Obligation calendar with lead times; escalation that never auto-resolves; SMS for overdue and Payday Super. |
| **Unit economics do not work at low client counts** | Staged inference strategy (§14.4) — do not buy a GPU at 5 clients; measure human seconds per item from day one, because that is the number that decides it. |
| **Scope creep into lodgement** | The capability does not exist and the conformance kit fails the build if it appears. This is the one thing that must never be "just this once". |
| **TASA exposure if the factory is held out as providing BAS services** | A registered agent is behind every case type that touches a BAS provision; supervision evidence is produced automatically; the s 45 disclosures are generated. |
| **Regulatory change (TFN Rule sunsets 1 April 2027; ADM transparency 10 December 2026; CDR screen-scraping ban pending)** | Compliance doc is versioned with per-item sources; a standing quarterly review task; rate and threshold tables are configuration, not code. |

---

## 20. Decisions summary

| # | Topic | Decision |
|---|---|---|
| 1 | **Irreversible-action lock** | Never lodge, never pay, never finalise, never change tax or payroll settings. Tier A/B/C in §4; enforced by capability absence, credential scoping, policy engine and ledger controls. |
| 2 | **Arithmetic** | Deterministic code only. The LLM never calculates. A failed arithmetic check blocks; it is never escalated to a stronger model. |
| 3 | **TFNs** | Never reach any model, cloud or self-hosted. Tokenised at ingest; vaulted; gateway fails the call; store scanner. |
| 4 | **Residency** | Personal information: AU-resident or self-hosted only. Business data offshore only with recorded per-client, per-provider consent. |
| 5 | **Consent** | Per-client consent artefact naming every provider and jurisdiction; router enforces it before cost; `CHK-CONSENT` blocks. |
| 6 | **Approval unit** | Per batch, grouped by decision basis, with mandatory sampling, a rendered-payload hash and an attestation. |
| 7 | **Payroll** | Self-hosted inference only. Never interprets an award. Registered agent approves. Phase 3. |
| 8 | **Phase 1 scope** | Xero only; `ap_extraction`, `gst_review`, `bas_prep`. Bank coding deferred — Xero has no API path. |
| 9 | **Operator surface** | A keyboard-first review queue, not a dashboard. Chris's MCP surface cannot approve bookkeeping work. |
| 10 | **Learning** | Rule promotion (human-accepted) + per-client exemplar retrieval + routing calibration. No training on client data. Cross-client only as opt-in, ABN-level, k-anonymous aggregates. |
| 11 | **Retention** | Evidence 7 years with object lock; transcripts 30 days **[Carried]**. |
| 12 | **Platform** | One platform, two packs, shared source, **separate deployments and databases**. Write the core domain-agnostic from the start; extract only when the second pack ships. |
| 13 | **Cost strategy** | Optimise human minutes, not tokens. Routing *up* usually pays. Do not buy a GPU before ~25 clients. |
| 14 | **Carried from the Engineering Factory** | Self-hosted control plane; no training on client data; secrets never in sandboxes; default-deny egress; Temporal; LiteLLM behind our interface; Go + TypeScript; Langfuse; email + Telegram; budget hard stop asks Chris; container-only custom steps; operator-authored YAML with PR-style review; RPO ≤ 15 min / RTO ≤ 4 h. |

Open items requiring Chris's input: [`open-questions.md`](./open-questions.md).
