# Open questions — Bookkeeping Factory

Status: v0.1 · Owner: Chris · Date: 2026-11-22
Design: [`design.md`](./design.md) · Compliance: [`australian-compliance.md`](./australian-compliance.md)

Each question has options, a recommendation, and what the answer changes. Questions **Q1–Q4** are blocking: they change the shape of the system, not just its settings.

---

## 0. The Facebook reel could not be read

**What happened.** The link `https://www.facebook.com/share/r/1E3dZyvHVk/?mibextid=wwXIfr` was attempted twice with WebFetch; both attempts timed out, which is the expected behaviour for Facebook content without an authenticated session. A web search for the reel's content returned only unrelated AI-bookkeeping promotional reels (Uplinq, Hibooks, Banana Accounting, a Xero webinar clip) with no way to confirm any of them is the one shared.

**Nothing in the design is derived from the reel.** [`design.md`](./design.md) was written from first principles plus the verified research in [`australian-compliance.md`](./australian-compliance.md). If the reel describes a materially different flow, the design should be revisited rather than retrofitted.

**What I would need from it.** The fastest path is for you to watch it and answer these eight; a rough paraphrase is plenty. Alternatively, paste a transcript, or screenshot any diagram it shows.

| # | Question | Why it matters |
|---|---|---|
| R1 | **Which specific bookkeeping steps does it automate?** Bank coding? Invoice/bill capture? Reconciliation? BAS? Payroll? All of it? | Decides whether the Phase 1 scope in [`design.md`](./design.md) §18 is aimed at the right case types. I chose AP extraction + GST review + BAS prep for API reasons; if the reel's value is in bank coding, **Q6** becomes urgent rather than Phase 2. |
| R2 | **Is it for a bookkeeping practice serving many clients, or one business's own books?** | Changes everything: multi-tenancy, the consent model, the TASA analysis (a practice charges a fee, so registration applies; your own books do not), and whether an in-house ATO DSP path is even conceivable ([compliance §8.1](./australian-compliance.md#81-sbr2--pls--accredited-dsps-only)). |
| R3 | **Which accounting software does it use?** | [`design.md`](./design.md) §7.1 is built on what Xero, MYOB and QBO actually permit in November 2026. If the reel uses something else (Reckon, Sage, Zoho, QuickBooks Desktop, a US-only tool), the connector analysis needs redoing. |
| R4 | **Where does the human sit in the loop?** Reviewing every item, reviewing exceptions only, or reviewing nothing? | If the reel implies "nothing", that is the central disagreement and worth having explicitly — [`design.md`](./design.md) §4 is built on the opposite assumption, for reasons set out in [compliance §1.3](./australian-compliance.md#13-the-code-of-professional-conduct-and-the-2024-determination). |
| R5 | **Is it Australian, or US/UK?** | Most AI-bookkeeping content is US. If so, essentially none of the compliance layer transfers — no BAS, no TPB, no TFN Rule, no STP, no Payday Super — and the workflow it shows may assume capabilities that do not exist here. |
| R6 | **Does it show a specific tool or stack?** (n8n, Make, Zapier, a named product, a custom build?) | Tells us whether it is a product demo or a build pattern, and whether there is a shortcut worth taking. |
| R7 | **What is the claimed outcome?** Time saved, cost per client, clients per bookkeeper? | Gives a benchmark to test the unit economics in [`design.md`](./design.md) §14 against. |
| R8 | **Does it handle document capture, or assume documents already exist in the ledger?** | Capture is the hardest and most valuable part. If the reel skips it, its claimed savings are overstated for a real practice. |

---

## Q1 — Is this a practice serving clients, or your own books? **[Blocking]**

Everything downstream turns on this, and I could not infer it from the brief.

| Option | Consequence |
|---|---|
| **A. A bookkeeping practice serving many clients** | Multi-tenant from day one. Full TASA registration analysis applies — BAS services for a fee require a registered BAS agent ([compliance §1.1](./australian-compliance.md#11-you-cannot-do-this-work-for-a-fee-unless-a-registered-human-is-behind-it)). Per-client consent artefacts under Code item 6. Supervision evidence required. This is what [`design.md`](./design.md) assumes. |
| **B. One business's own books (yours or your employer's)** | Single tenant. TASA largely falls away (no fee or reward). The TFN Rule and record-keeping rules still apply in full. A narrow in-house DSP registration path becomes conceivable for STP ([compliance §8.1](./australian-compliance.md#81-sbr2--pls--accredited-dsps-only)), though still not recommended. Roughly 40% of the design's complexity disappears. |
| **C. Your own books first, a practice later** | Build single-tenant but keep the `client` entity and the consent model in the schema from day one. |

**Recommendation: C.** Prove the Checks Engine and the review loop on books you control and can be wrong about cheaply, but do not paint yourself into a single-tenant schema. The cost of carrying `client_id` and a consent table from the start is near zero; retrofitting multi-tenancy later is weeks of work.

---

## Q2 — Who is the registered BAS or tax agent? **[Blocking]**

[`design.md`](./design.md) names a `registered_agent` approver role for BAS, payroll, super, year-end and onboarding. That role needs a real person with a real TPB registration before any of those case types can run against a paying client.

| Option | Consequence |
|---|---|
| **A. You are, or will become, a registered BAS agent** | Cleanest. Requires qualifications, 1,400 hours of relevant experience (or 1,000 with a recognised association), and professional indemnity insurance. |
| **B. You partner with a registered agent who reviews and lodges** | Works immediately. Their registration is on the line, so they must be comfortable with the design — have them review [`design.md`](./design.md) §4 before you build. |
| **C. Your employer's practice is already registered and this is a work tool** | Easiest technically, but the practice's TPB obligations attach to the tool. Their quality management system (s 40) has to account for it ([compliance §1.3](./australian-compliance.md#13-the-code-of-professional-conduct-and-the-2024-determination)). |
| **D. Own books only (Q1-B)** | Not applicable. |

**Recommendation: B for the pilot, A if this becomes the business.** Get a registered agent's sign-off on the Tier A/B/C split in §4 *before* writing the connector, not after. If they disagree with where a line sits, that is much cheaper to find out now.

---

## Q3 — How much do you want this to be a product versus a tool for yourself? **[Blocking]**

| Option | Consequence |
|---|---|
| **A. A personal/practice tool** | No Xero certification needed (private app), no Intuit App Assessment, no partner program. Much faster. Scope and rate limits are per-tenant and generous enough. |
| **B. A product sold to other bookkeepers** | Xero certification requires the **$245/month Plus tier plus 10 live customer connections**, with nine checkpoints and annual recertification; MYOB wants an ABN plus a case study of an existing MYOB integration and may decline; Intuit requires the App Assessment Questionnaire ([`design.md`](./design.md) §7.1). Add 3–6 months and real money. |
| **C. Internal tool now, product later** | Build against the private-app path; design the connector so certification is a later step, not a rewrite. |

**Recommendation: C.** Nothing in the Phase 1 design forecloses productisation, and the certification cost is pure overhead until the thing demonstrably works. One thing to do early regardless: **request only the scopes Tier B/C needs** — a certification reviewer will ask why you requested anything broader, and the narrow scope set is the hard lock anyway (§4.4).

---

## Q4 — Confirm the irreversible-action lock **[Blocking]**

[`design.md`](./design.md) §4 defines Tier A (no code path), Tier B (stage, human approves) and Tier C (free). This is the bookkeeping equivalent of your "never auto-merge" decision and I have written it as locked, but you should actively confirm it rather than inherit it.

Specifically, confirm each of these is **Tier A — no code path, ever**:

1. Lodge or submit a BAS, IAS, tax return, STP pay event, STP finalisation, TPAR
2. Make any payment, transfer, ABA file, direct debit, or batch payment approval
3. Receive, hold, control or disburse client money
4. Change a supplier's or employee's bank account details
5. Lock, close or finalise a period
6. Change any tax setting (GST registration or cycle, tax codes, PAYG instalment rate)
7. Change any payroll setting (pay rate, award, classification, super fund, leave accrual)
8. Interpret a modern award
9. Delete or alter a posted transaction
10. Operate a browser session against an ATO portal, or hold agent credentials
11. Send anything to a client, supplier, employee or the ATO without human approval

**Recommendation: lock all eleven.** Items 1, 10 and 11 are compliance requirements with named prohibitions behind them. Items 2, 3 and 4 are fraud and AML controls. Items 5–9 are correctness controls. The only one I can imagine you wanting to relax is **11** for routine client queries — and §4.2 already handles that by letting a human pre-approve a query template, with the send still logged per instance.

---

## Q5 — Which ledger first?

| Option | Argument |
|---|---|
| **A. Xero** | Largest AU share; the only ledger with a real **draft tier** for bills and invoices; Files API for attaching source documents; free demo company; best docs. **But no bank coding or reconciliation via API, permanently** ([Xero's 6 May 2026 decision](https://xero.uservoice.com/forums/5528-accounting-api/suggestions/2884040-reconcile-via-the-api)). |
| **B. MYOB** | **The only ledger that exposes uncoded bank feed lines** (`GET /Banking/Statement`). Broad write surface. **But no draft status at all**, and a **7-day refresh token requiring administrator re-authorisation**, which is genuinely hostile to unattended operation. |
| **C. QuickBooks Online AU** | Smallest AU share; no drafts; no bank feed queue; payroll is a wholly separate Employment Hero API. Little reason to go first. |

**Recommendation: A (Xero), with the Phase 1 scope chosen to suit it.** This is exactly why [`design.md`](./design.md) §18 puts AP extraction, GST review and BAS prep in Phase 1 and bank coding in Phase 2: those three work beautifully on Xero's draft tier and need nothing Xero refuses to provide. Going MYOB-first to chase bank coding means accepting both the no-draft problem and the token problem at the same time as everything else.

---

## Q6 — How will bank transaction coding work? (Phase 2, but decide the direction now)

The highest-volume case type and the one with the worst API story ([`design.md`](./design.md) §7.2).

| Option | Pros | Cons |
|---|---|---|
| **A. MYOB-first** | Works today; uncoded lines are readable; write `SpendMoney`/`ReceiveMoney` on approval | Forfeits the Xero market; inherits the 7-day token problem; no draft tier |
| **B. CDR/aggregator feed + write coded transactions into Xero** | Works for Xero clients; you own the transaction data; aggregators are mature (Basiq) | **CDR accreditation (even as a representative or OSP) brings the full APPs regardless of turnover** ([compliance §5.1](./australian-compliance.md#51-does-the-privacy-act-even-apply-usually-yes-and-the-exceptions-matter)); Privacy Safeguard 12 makes derived data deletable, which constrains the learning loop; cost and contracting overhead |
| **C. Generate Xero bank rules** | Zero write risk; genuinely useful; no new accreditation; ships fast | Lower fidelity — rules are coarser than per-transaction coding; the human still clicks reconcile |
| **D. Browser automation against Xero** | — | Fragile, likely breaches Xero's terms, would not survive certification. **Rejected.** |

**Recommendation: C first, then evaluate B.** Bank rule generation is a surprisingly strong product on its own: the factory watches a client's coding history, proposes rules, shows what each rule would have done historically, and the human accepts them in Xero. It delivers most of the value of bank coding with none of the write risk or accreditation cost, and it directly feeds the rule engine that the whole cost model depends on ([`design.md`](./design.md) §14.3). Reconsider **B** only once you have enough clients for the CDR overhead to amortise, or **A** if your actual client base turns out to be MYOB-heavy.

**What I need from you:** what do your (or your target) clients actually use — Xero, MYOB, or a mix? That single fact decides this.

---

## Q7 — Cloud inference in Australia, or self-hosted from the start?

[`design.md`](./design.md) §14.4 recommends a staged approach, but the first step is a real decision.

| Option | Cost | Compliance |
|---|---|---|
| **A. AU-region cloud only, with per-client consent** | No capital cost; pay per token | Workable: APP 8 is satisfied if the data stays onshore, and Code item 6 consent names the provider. Requires consent papering per provider ([compliance §1.4](./australian-compliance.md#14-confidentiality-code-item-6-an-ai-model-is-a-third-party)) |
| **B. Self-hosted from day one** | A$400–1,200/month for a capable GPU — **prohibitive below ~25 clients** | Strongest: a model running inside your own legal entity is arguably not a third-party disclosure at all |
| **C. Hybrid — local small model for high-frequency roles, AU cloud for the rest** | Modest; a consumer GPU handles a 7–14B model | Good: the `explainer` and document classification run on everything, so even a modest local model pays for itself |

**Recommendation: C.** Run the `explainer` and `intaker` locally from day one — they execute on every batch and every document, so their marginal cost dominates, and they are the roles where a small model is entirely adequate. Use AU-region cloud for extraction, coding and the T2/T3 judgement work until client count justifies a real GPU. **Payroll is the exception**: when `payroll_prep` arrives in Phase 3 it needs self-hosted inference, so plan the GPU purchase around that milestone rather than around cost.

---

## Q8 — Where does document capture come from?

| Option | Notes |
|---|---|
| **A. Your own capture inbox + OCR/VLM** | Full control, documents never leave your boundary, no vendor dependency. More to build and to harden ([`design.md`](./design.md) §15). |
| **B. Dext** | The only document-capture vendor with a realistic partner API. Tokens are self-serve for Dext Prepare accounts. Adds a per-document cost and a third party to the consent artefact. |
| **C. Hubdoc** | **No public API at all.** Only usable indirectly — documents arrive in Xero as ordinary bills. |
| **D. Read what is already in Xero** | Zero capture build; works only for clients who already use Hubdoc or email-to-Xero. Good for a pilot. |

**Recommendation: D for the pilot, A for Phase 1.** Start by reading documents already attached in Xero so you can test extraction and checks without building an inbox. Then build your own capture — it is the piece that makes the self-hosted compliance posture coherent, and it is where the client experience lives. Add **B** only if your target clients are already on Dext and would resist changing.

---

## Q9 — What is the auto-stage confidence threshold, and who sets it?

[`design.md`](./design.md) §9.4 proposes 0.95, with new clients locked to 0.99 for 60 days or 500 items.

| Option | Trade-off |
|---|---|
| **A. Global default, operator-adjustable per client** | Simple; risks an operator loosening it under deadline pressure |
| **B. Global default, adjustable only by the registered agent, with an audit entry** | Slower; makes threshold changes a supervised decision — which is what they are |
| **C. Automatically derived from measured acceptance rate per client** | Principled, but needs data you will not have for months |

**Recommendation: B now, C later.** The threshold is the single dial that trades accuracy for speed, so it belongs with the person whose registration is at risk. Once you have 3–6 months of measured acceptance rates per client, move to **C** with **B** as the override. Keep the new-client lockdown in all cases — the failure mode it prevents (a confident model systematically miscoding an unfamiliar chart of accounts, discovered at BAS time) is the one that loses a client.

---

## Q10 — Mandatory sampling rate

[`design.md`](./design.md) §4.5 proposes 5% of auto-accepted items, minimum 3 per batch.

| Option | Trade-off |
|---|---|
| **A. 5% flat** | Simple; at 1,000 transactions that is 50 items ≈ 4 minutes |
| **B. Risk-weighted** — higher for new clients, new suppliers, gated accounts, patterns with a correction history | More defensible to the TPB; more to build |
| **C. Statistically derived** from the measured error rate to hit a target confidence | Most rigorous; needs a baseline error rate |

**Recommendation: B.** It is the version a TPB reviewer would recognise as genuine supervision rather than a token percentage, and the inputs (client age, supplier novelty, account sensitivity, correction history) are already in the data model. Start at 10% for the first month of any new client, settling to 5% weighted toward risk.

---

## Q11 — Do you want cross-client learning at all?

[`design.md`](./design.md) §11.4 allows it under tight constraints: opt-in, ABN-level only, k-anonymous aggregates (k ≥ 5), account *category* not code, suggestion only, with CDR deletion lineage.

| Option | |
|---|---|
| **A. Yes, as designed** | Real cold-start benefit for new clients; genuine confidentiality risk if any constraint is implemented loosely |
| **B. No — per-client learning only** | Simpler, safer, no consent complication; new clients start cold and need more review for their first few months |
| **C. Defer the decision** | Build per-client learning now; keep the schema able to support aggregation later |

**Recommendation: C, leaning B.** The cold-start benefit is real but modest — most of the value comes from the first 50 corrections for a given client, which arrive within weeks. The confidentiality downside is a conversation with a client you would rather never have, and explaining it in an engagement letter is awkward out of proportion to the gain. If you later build it, the k-anonymity floor and the ABN-only restriction are the two constraints that must not be negotiable.

---

## Q12 — Who operates it day to day?

[`design.md`](./design.md) §12 designs a keyboard-first review queue for a bookkeeper who is not you.

| Option | |
|---|---|
| **A. Just you, for now** | The console can be rougher; prioritise the Control Panel |
| **B. You plus a bookkeeper** | The console is the primary surface and needs real polish — it is where all the time is spent |
| **C. Multiple operators plus a registered agent reviewer** | Needs roles, separation of duties and per-reviewer metrics from day one |

**Recommendation: build for B even if you start at A.** The review queue is where the entire economic case lives ([`design.md`](./design.md) §14.3): every second you shave off an item multiplies by tens of thousands of items. Treating it as "the UI I'll polish later" would be the single most expensive mistake available in this project. Build it keyboard-first from the first week and time yourself using it.

---

## Q13 — The APP 1.7 automated-decision disclosure is due 10 December 2026

This is **18 days away** as at the date of this document. From that date, where a computer program makes — or does something substantially and directly related to making — a decision that could significantly affect an individual's rights or interests, using their personal information, the APP privacy policy must disclose the kinds of personal information used and the kinds of decisions involved ([compliance §5.5](./australian-compliance.md#55-automated-decision-making-transparency--commences-10-december-2026)).

| Option | |
|---|---|
| **A. Not yet applicable — nothing is live** | Correct today. The obligation attaches when you process real personal information. |
| **B. Draft the disclosure now, as part of Phase 1** | Forces you to enumerate exactly which decisions are automated and which are human-approved — which is useful design discipline regardless |
| **C. Generate it from configuration** | What [`design.md`](./design.md) §18 specifies: the disclosure is produced from the case type registry so it cannot drift from what the system actually does |

**Recommendation: C, scheduled before the first real client.** Payroll decisions are the ones most likely to "significantly affect the rights or interests of an individual", which is a further reason payroll stays human-decided and arrives in Phase 3. Note that the design's human-approval-everywhere posture puts most of the factory in the *"substantially and directly supports"* category rather than *"made solely by"* — a materially better place to be, but still disclosable.

---

## Q14 — Notifications: add SMS?

[`design.md`](./design.md) §6.6 proposes email always and Telegram if easy **[carried from your preferences]**, plus **SMS for overdue obligations and Payday Super deadlines only**.

| Option | |
|---|---|
| **A. Email + Telegram only (unchanged)** | Consistent with your existing preference |
| **B. Add SMS for the two deadline signals** | A missed Payday Super deadline costs real money — the super guarantee charge includes unpaid super, notional earnings, an administrative uplift and possibly choice loading ([compliance §4.2](./australian-compliance.md#42-super-guarantee-and-payday-super--this-changed-on-1-july-2026)) |

**Recommendation: B.** This is the one place where the bookkeeping domain justifies diverging from the engineering factory's notification preference. A missed PR review costs a day; a missed super deadline costs the client money and is not forgivable by apologising. Two signals only — keep the channel rare enough that it still means something.

---

## Q15 — Should the factory draft client communications?

| Option | |
|---|---|
| **A. No — flag the need, the human writes it** | Safest; slowest |
| **B. Draft, human approves every send** | What [`design.md`](./design.md) §4.2 specifies |
| **C. Draft, auto-send from human-approved templates for routine requests only** | Fastest; a template is approved once and each send is logged |

**Recommendation: C for missing-receipt requests and AR reminders only; B for everything else.** A missing-receipt chase is formulaic and the volume is high enough that per-message approval is pure friction. Anything touching an amount, a tax position, or a deadline goes to **B** — those are statements, and TASA s 15 attaches to statements ([compliance §1.3](./australian-compliance.md#13-the-code-of-professional-conduct-and-the-2024-determination)).

---

## Q16 — Build sequencing against the Engineering Factory

[`design.md`](./design.md) §17 recommends one platform, two packs, shared source, separate deployments.

| Option | |
|---|---|
| **A. Finish the Engineering Factory Phase 1 first, then start this** | Clean focus; the core emerges from one real use before being generalised |
| **B. Build the shared core now, both packs after** | Risks abstracting a domain you have only designed, not built |
| **C. Engineering Phase 1 first, but write the core domain-agnostic as you go** | Costs a little upfront; saves a lot later |

**Recommendation: C.** Concretely: put the gateway, orchestrator, router, config registry, audit and notifications in `internal/core/...` with engineering specifics in `internal/packs/engineering/...` from the first commit. The cost is a package boundary and some interface discipline. The saving is not having to untangle a year of engineering-specific assumptions out of the orchestrator when the bookkeeping pack arrives. Then build the bookkeeping pack against that core and fix core gaps as they surface — the `item` layer, residency routing, consent enforcement and the 7-year retention policy are the four already known.

---

## Q17 — Does this run at work, or independently?

The brief notes you may use it at work.

| Option | Consequence |
|---|---|
| **A. Personal project only** | Full freedom; your own clients or your own books |
| **B. At your employer's practice** | Their TPB registration, their quality management system (s 40), their client consents, their professional indemnity insurance, their data. They must approve it before it touches a client file. Likely also their IT security review. |
| **C. Both, separate instances** | What [`design.md`](./design.md) §17.3 recommends architecturally anyway |

**Recommendation: C, but get the conversation at work started early if B is in play.** A practice's quality management system has to account for a tool that prepares BAS work product, and the registered agents there will want to understand §4 before, not after. That review is also free design feedback from people who do this work daily — more valuable than anything else on this list.

---

## Summary of recommendations

| # | Question | Recommendation |
|---|---|---|
| **R1–R8** | The Facebook reel | **Answer these eight so the scope can be sanity-checked** |
| **Q1** | Practice or own books? | **C** — build single-tenant, keep the multi-tenant schema |
| **Q2** | Who is the registered agent? | **B** now, **A** if it becomes the business; get their sign-off on §4 before building |
| **Q3** | Product or tool? | **C** — private app now, certification later; request narrow scopes from day one |
| **Q4** | Confirm the irreversible-action lock | **Lock all eleven** |
| **Q5** | Which ledger first? | **A — Xero**, with Phase 1 scoped to suit it |
| **Q6** | Bank coding route | **C — generate bank rules**, then evaluate CDR. *Needs your answer on what clients actually use.* |
| **Q7** | Cloud or self-hosted inference | **C — hybrid**; local `explainer` + AU cloud; buy the GPU for payroll |
| **Q8** | Document capture | **D** for the pilot, **A** for Phase 1 |
| **Q9** | Confidence threshold | **B** now, **C** later; keep the new-client lockdown |
| **Q10** | Sampling rate | **B — risk-weighted**, 10% for new clients |
| **Q11** | Cross-client learning | **C, leaning B** — per-client only for now |
| **Q12** | Who operates it? | **Build for B** — the review queue is the whole economic case |
| **Q13** | APP 1.7 disclosure | **C** — generate from configuration, before the first real client |
| **Q14** | SMS notifications | **B** — two signals only |
| **Q15** | Client communications | **C** for routine chases, **B** for everything else |
| **Q16** | Build sequencing | **C** — domain-agnostic core from the first commit |
| **Q17** | Work or independent? | **C** — and start the conversation at work early |
