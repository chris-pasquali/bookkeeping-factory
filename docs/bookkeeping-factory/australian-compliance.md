# Australian compliance constraints — Bookkeeping Factory

Status: v0.1 · Owner: Chris · Date: 2026-11-22
Companion to: [`design.md`](./design.md) · Questions: [`open-questions.md`](./open-questions.md)

> **This is a design document, not legal or tax advice.** It records the regulatory constraints that shape the Bookkeeping Factory's architecture, with sources. Every rate, threshold and date was checked against the primary regulator on 22 November 2026 and carries its source URL; anything that could not be verified is marked **[UNVERIFIED]**. Law and ATO practice change. **A registered tax or BAS agent, and ideally a privacy lawyer, must review this document and the system built from it before the factory touches real client data.**

> **How to read this.** Each section ends with **→ Architecture** — the specific thing the factory must do. Those lines are the normative output; the rest is the evidence.

---

## 1. Tax Agent Services Act 2009 and the TPB regime

### 1.1 You cannot do this work for a fee unless a registered human is behind it

A **BAS service** is defined in s 90-10 TASA as a tax agent service that relates to ascertaining, or advising a client about, liabilities/obligations/entitlements under a *BAS provision*, or representing a client in dealings with the Commissioner about one, **where the client can reasonably be expected to rely on it** to satisfy obligations or claim entitlements ([s 90-10, AustLII](https://www5.austlii.edu.au/au/legis/cth/consol_act/tasa2009197/s90.10.html); [TPB(GS) 43/2023](https://www.tpb.gov.au/tpb-gs-43-2023-what-is-bas-service)).

Subsections (1AA)/(1AB) extend it to ABN applications, TFN declarations, superannuation guarantee charge, Part 3B SIS, Part 5-30 TAA (STP), and the SGAA **to the extent it relates to a payroll function or payments to contractors** ([TPB(GS) 43/2023](https://www.tpb.gov.au/tpb-gs-43-2023-what-is-bas-service)). Payroll is squarely in scope.

Anyone providing BAS services **for a fee or other reward** must be registered with the TPB. TPB guidance states civil penalties of up to **$82,500 for individuals and $412,500 for a body corporate** for providing or advertising BAS services while unregistered ([TPB(GS) 43/2023 ¶4](https://www.tpb.gov.au/tpb-gs-43-2023-what-is-bas-service)). **[UNVERIFIED]** — those dollar figures derive from penalty units, which are indexed; confirm the current penalty unit value before relying on the exact amount.

**The "reasonable reliance" element is the lever.** Pure data processing that the client cannot reasonably rely on to satisfy a BAS obligation is arguably not a BAS service. The moment the factory's output is what a client or practice relies on to prepare a BAS, it is. **Do not design around this distinction.** Assume everything the factory produces is BAS-service work product and put a registered agent behind it.

### 1.2 Supervision: the registered agent owns the work product

A company or partnership agent must have a **sufficient number** of registered individuals (minimum one) to provide services competently *and* to carry out supervisory arrangements. Supervision means you "direct, oversee and check the services provided on your behalf" — and there need not be an employment relationship with whoever performs the work ([TPB — Supervision, competency and quality management](https://www.tpb.gov.au/supervision-competency-and-quality-management)).

The TPB explicitly lists, among the factors it weighs: *"Do you have sufficient technology support, including network security protocols and digital monitoring and review processes?"* and *"What supervisory arrangements do you have in place, including quality assurance and control practices and escalation procedures?"* (same page). An AI performing the work does not change the analysis: a registered individual must direct, oversee and check it.

**→ Architecture.** Every case type binds to a named registered supervisor. The approval record names the registered individual, their TPB registration number, and what they were shown. "Direct, oversee and check" maps to: configuration is authored by a human (direct), the Operator Console shows evidence and confidence (oversee), and sampling of auto-accepted items is mandatory, not optional (check). See [`design.md`](./design.md) §10.3.

### 1.3 The Code of Professional Conduct and the 2024 Determination

The *Tax Agent Services (Code of Professional Conduct) Determination 2024* adds **8 obligations** on top of the existing Code: upholding and promoting ethical standards; addressing false or misleading statements; managing conflicts of interest in government work; maintaining confidentiality in dealings with government; keeping proper client records; ensuring tax agent services provided on your behalf are provided competently; **quality management systems**; and **keeping clients informed** ([TPB — Code Determination background](https://www.tpb.gov.au/code-determination-background-and-context)).

**Commencement (verified):** 1 January 2025 for practitioners with more than 100 employees; **1 July 2025 for those with 100 or fewer employees as at 31 July 2024** ([TPB](https://www.tpb.gov.au/code-determination-background-and-context) ¶12). Both dates have passed — these obligations are live now.

| Determination obligation | What it means for the factory |
|---|---|
| **s 15 — False or misleading statements** | You must not make, prepare, or permit/direct another to make or prepare, a statement to the TPB, Commissioner or other government agency that you know or **ought reasonably to know** is false or misleading in a material particular, or omits something that makes it misleading. The test extends to falsity arising from **failure to take reasonable care, recklessness, or intentional disregard** — by you *or your client*. Where you later have reasonable grounds to believe a statement was materially false, you must act ([TPB(GS) 50/2024](https://www.tpb.gov.au/tpb-gs-50-2024-false-or-misleading-statements) ¶10–11). |
| **s 40 — Quality management systems** | Documented policies and procedures for governance and leadership, performance monitoring, Code adherence, client engagement, proper record keeping, confidentiality, conflicts, and staff recruitment/training/management. Scaled to practice size, but **a sole practitioner without staff is still required to document, maintain and enforce internal control processes**. No independent audit is expressly required ([TPB — Code Determination FAQs](https://www.tpb.gov.au/faqs-code-determination)). |
| **s 45 — Keeping clients informed** | Current *and prospective* clients must be told, in writing, prominently and unambiguously: the TPB register and how to search it; how to complain; general information about the practitioner's and the client's rights and obligations; any prescribed events in the last 5 years; any conditions on registration ([TPB FAQs](https://www.tpb.gov.au/faqs-code-determination)). |

**s 15 is the one that should change how you build this.** "Ought reasonably to know" plus "failure to take reasonable care" means an agent who signs off on an AI-prepared BAS without a meaningful review is exposed. The factory's job is to make the review *meaningful and evidenced*, not to make it unnecessary.

**→ Architecture.** (a) The factory is a **quality management system artefact** — its configuration, check definitions, approval records and audit log are evidence for s 40, so they must be exportable as a QMS pack. (b) Every approval captures what the reviewer saw (payload hash), so "reasonable care" is demonstrable after the fact. (c) A **restatement workflow** exists: when a later correction shows a lodged figure was materially wrong, the system raises a `s15_review` task rather than silently amending. (d) The engagement-letter template that the factory's onboarding case type produces must carry the s 45 disclosures.

### 1.4 Confidentiality (Code item 6): an AI model is a third party

This is the single most directly applicable piece of guidance for this project.

Code item 6: a practitioner must not disclose any information relating to a client's affairs to a third party unless they have the client's permission or a legal duty. TPB(GS) 31/2018 lists examples of third parties, and the list expressly includes:

> *"**artificial intelligence (AI) models and tools used in the provision of tax agent services**"*
> — [TPB(GS) 31/2018 ¶17](https://www.tpb.gov.au/tpb-gs-31-2018-outsourcing-and-offshoring-tax-services-code-professional-conduct-considerations)

Permission must be obtained **from each client before** disclosure, must be relevant to the engagement, and should state what will be disclosed, to whom, and **where** ([¶19–20](https://www.tpb.gov.au/tpb-gs-31-2018-outsourcing-and-offshoring-tax-services-code-professional-conduct-considerations)). A general consent can be acceptable, but there should be a **positive opt-in step** (¶21). The TPB suggests practitioners "do not imply or state that all their work is completed in Australia, if that is not the case" (¶22). Suggested controls include confidentiality agreements, encrypted traffic, access controls, audit trails, segregation of duties, and approval/review of data changes (¶23).

The older cloud practice note (now marked ARCHIVED) draws a useful distinction: between *data storage that a third party cannot effectively access, for instance through the use of encryption*, and *disclosure to a third party* ([TPB(PN) 1/2017, ¶10](https://www.tpb.gov.au/sites/default/files/2026-04/TPB%28PN%29%201_2017%20Cloud%20computing%20and%20the%20Code%20of%20Professional%20Conduct.pdf)). That distinction does **not** rescue an LLM call: the model provider processes the plaintext.

**→ Architecture — this is the hard one.** Three consequences:

1. **Every model provider the factory can route to must be enumerable, per client, in a consent artefact.** The provider registry carries a `disclosure_name` and `jurisdiction` and the engagement-letter generator reads from it. Adding a provider is a change that invalidates consent coverage until re-papered.
2. **A client who has not consented to a given provider cannot be routed to it** — the router enforces consent before cost, in the same slot where the engineering factory enforces repo classification.
3. **Self-hosted models are the only route that avoids a third-party disclosure entirely**, because the model runs inside the practitioner's own legal entity and infrastructure. That is a strong architectural argument for self-hosting beyond mere preference.

### 1.5 The client remains responsible

Nothing in TASA shifts the taxpayer's liability for their own lodgements to the agent, and nothing shifts the agent's professional responsibility to a vendor. The agent is responsible for the work product; the client is responsible for the lodgement. The factory's purpose is to make the human's review meaningful — not to replace it, and not to create a plausible-deniability layer between a bad number and the person who signed it.

---

## 2. ATO record keeping

### 2.1 The five rules

The ATO publishes five record-keeping rules ([ATO — Overview of record keeping rules for business](https://www.ato.gov.au/businesses-and-organisations/preparing-lodging-and-paying/record-keeping-for-business/overview-of-record-keeping-rules-for-business)):

1. Keep all records relating to starting, running, changing, selling or closing the business that are relevant to tax and super affairs.
2. **The relevant information in your records must not be changed**, and must be stored so the information is protected from change and the record from damage. You must be able to **reconstruct original data** if the record-keeping system changes. The ATO names electronic sales suppression tools here.
3. Keep most records for **5 years**, generally from when you prepared/obtained the record or completed the transaction, whichever is later. Variants: FBT records run 5 years from lodging the FBT return; **employee super contribution records run 5 years from the date of the contribution**. Some records must be kept longer to cover the period of review.
4. Be able to produce records to the ATO, including supplying encryption keys/passwords and exporting to a readable format.
5. **Records must be in English or able to be easily converted to English.**

Companies have a separate 7-year ASIC obligation ([ATO/Small business](https://smallbusiness.taxsuperandyou.gov.au/goods-and-services-tax/how-long-do-i-need-to-keep-gst-records)).

### 2.2 Electronic records and digital copies

TR 2018/2 is the binding view: electronic records are documents; records must not be altered or manipulated; original data must be reconstructable if the system changes; retain 5 years; keep them retrievable and readable; and keep the system documentation ([TR 2018/2](https://www.ato.gov.au/law/view/document?docid=TXR%2FTR20182%2FNAT%2FATO)).

Digital copies are acceptable: the ATO accepts *"images of business paper records saved on a digital storage medium, provided the digital copies are true and clear reproductions"*, and paper originals need not be kept unless another law requires it. **But if you key data into accounting software you must still keep a copy of the actual record** ([ATO — Digital record keeping](https://www.ato.gov.au/businesses-and-organisations/preparing-lodging-and-paying/record-keeping-for-business/setting-up-and-managing-records/business-record-keeping-systems/digital-record-keeping)).

### 2.3 Electronic sales suppression tools

Since **3 October 2018** it has been illegal to produce, supply, possess or use an ESST, or help others do so. An ESST deletes, re-sequences or alters sales records *"without leaving a trace"*. Legitimate voids and error corrections are **not** ESSTs **provided a record of the change is kept in the system's history log** ([ATO — ESST ban](https://www.ato.gov.au/other-languages/information-in-other-languages/business/ban-on-electronic-sales-suppression-tools)).

### 2.4 Valid tax invoices

([ATO — Tax invoices](https://www.ato.gov.au/businesses-and-organisations/gst-excise-and-indirect-taxes/gst/tax-invoices/), last updated 18 September 2026; detail in GSTR 2013/1)

| Threshold | Rule |
|---|---|
| **$82.50 incl. GST or less** | You need not provide a tax invoice even if the customer asks. (As a buyer, you still need *some* evidence to claim a credit.) |
| **Customer request** | Must provide within **28 days**, unless the sale is $82.50 incl. GST or less. |
| **Sales under $1,000** | Must contain enough information to clearly determine 7 things: that it is intended to be a tax invoice; seller's identity; seller's **ABN**; date issued; brief description including quantity (if applicable) and price; GST amount payable (separately, or as "Total price includes GST" where GST is exactly 1/11th); and the extent to which each sale is taxable. |
| **Sales of $1,000 or more** | All of the above **plus the buyer's identity or ABN**. |
| **Mixed taxable/non-taxable** | Must clearly show which items are taxable, the GST payable, and the total. |
| **Format** | Digital is fine (PDF, email) provided all required information is present. |

**→ Architecture.** These seven fields become a **deterministic validator**, not an LLM judgement. `CHK-INV-*` checks in the Checks Engine assert field presence, ABN format and validity, GST arithmetic (is the stated GST exactly 1/11th of the taxable portion?), and the $1,000 buyer-identity rule. An extraction that cannot populate a required field fails the check and routes to a human or to a client query — it never gets "reasoned around". Immutability (rule 2 above, plus the ESST ban) means the factory's own evidence store is **append-only and hash-chained**, with every correction recorded as a new entry carrying a reason, never an in-place edit. Retention default is **7 years**, not the 5-year minimum, to cover ASIC company records and the extended period of review.

---

## 3. GST

### 3.1 Registration

([ATO — Registering for GST](https://www.ato.gov.au/businesses-and-organisations/gst-excise-and-indirect-taxes/gst/registering-for-gst/), last updated 14 September 2026)

| Trigger | Threshold |
|---|---|
| General business | GST turnover **$75,000** or more |
| Not-for-profit | GST turnover **$150,000** or more ([ATO NFP](https://www.ato.gov.au/businesses-and-organisations/not-for-profit-organisations/your-organisation/gst-for-not-for-profits/gst-registration-for-not-for-profits)) |
| Taxi, limousine or ride-sourcing | **No threshold** — must register before the first trip ([ATO — Ride-sourcing registrations](https://www.ato.gov.au/businesses-and-organisations/income-deductions-and-concessions/sharing-economy-and-tax/ride-sourcing/registrations)) |
| Wanting fuel tax credits | Any turnover |

Turnover is tested two ways: **current** (this month + previous 11) and **projected** (this month + next 11). You must register **within 21 days** of exceeding the threshold.

**→ Architecture.** A rolling 12-month turnover monitor per client is a cheap, high-value deterministic check (`CHK-GST-THRESHOLD`) that fires a `NeedsHuman` well before the 21-day clock. This is a classic thing small businesses miss and a good early demonstration of value.

### 3.2 BAS/IAS cycles and the registered agent concession

([ATO — BAS agent lodgment program 2026–27](https://www.ato.gov.au/tax-and-super-professionals/for-tax-professionals/prepare-and-lodge/bas-agent-lodgment-program-2026-27), last updated 1 July 2026)

| Obligation | Original due date | BAS agent electronic concession |
|---|---|---|
| Quarter 1, 2026–27 | 28 October 2026 | **25 November 2026** |
| Quarter 2, 2026–27 | 28 February 2027 | **No concession** |
| Quarter 3, 2026–27 | 28 April 2027 | **26 May 2027** |
| Quarter 4, 2026–27 | 28 July 2027 | **25 August 2027** (to be confirmed in the 2027–28 program) |
| Monthly activity statement | 21st of the following month | **Not applicable** |
| December monthly BAS | 21 January | **21 February** — business clients up to $10m turnover reporting GST monthly, lodging electronically via a registered agent |

The concession is conditional and easy to lose. It applies only to eligible statements that **generate after the client's previous statement was lodged electronically**; a first statement, or one previously lodged on paper, may be due earlier. Quarterly statements are **not** eligible if they include a monthly PAYG instalment obligation, are a consolidated head-entity statement, the entity has a monthly GST cycle (except the December concession), or they are a Form R/S/T instalment notice. Authority to act must be notified to the ATO — **31 October 2026 for income tax**, 21 May 2027 for FBT ([ATO — Ensure clients are covered](https://www.ato.gov.au/tax-and-super-professionals/for-tax-professionals/prepare-and-lodge/managing-your-lodgment-program/ensure-clients-are-covered-by-your-lodgment-program)). Only **one agent can hold the activity statement role** for a client, which matters when a client has both a tax agent and a BAS agent.

**→ Architecture.** Due dates are **not a static table**. The Obligation Calendar ([`design.md`](./design.md) §6.4) must model eligibility per client per period — previous lodgement channel, reporting cycle, instalment obligations, agent linkage — and must degrade to the original due date whenever eligibility is uncertain. Never assume the concession.

### 3.3 The distinctions agents routinely get wrong

The three-way split — **taxable** (10% GST, credits claimable) / **GST-free** (0%, credits claimable) / **input-taxed** (0%, **credits not claimable**) — is where most coding errors live, because the GST *amount* is the same (nil) for the latter two but the credit entitlement is opposite.

High-frequency error patterns the Checks Engine should target. These are classic coding traps rather than individually cited rules; each should be confirmed against the current ATO guidance or GSTR for the specific client before being enabled as a rule:

| Trap | Why it bites |
|---|---|
| Bank fees and merchant fees | Financial supplies are **input-taxed**; merchant fees are commonly taxable. Coding both the same way is wrong either way. |
| Residential rent received vs commercial rent | Residential is input-taxed; commercial is taxable. Mixed property portfolios are a routine error source. |
| Basic food vs prepared food | GST-free vs taxable, down to packaging and preparation. Supermarket dockets contain both. |
| Health, medical, childcare and education | Largely GST-free, but adjacent supplies (e.g. cosmetic procedures, uniforms) are not. |
| Government charges, rates, land tax, ASIC fees, stamp duty | Generally not subject to GST; coding them at 1/11th creates an over-claim. |
| Insurance premiums | Stamp duty component is not subject to GST; the whole premium is not 1/11th. |
| Imported goods and services | GST on imports is paid at the border, not 1/11th of the supplier invoice; reverse charge rules may apply. |
| Wages, super, drawings, loan repayments, ATO payments | Not supplies at all — a surprisingly common misclassification in bank-feed coding. |
| Supplier not registered for GST | A supplier with an ABN but **no GST registration** cannot charge GST; claiming a credit is an over-claim. |
| No valid tax invoice for ≥ $82.50 | No credit entitlement regardless of the coding. |

**→ Architecture.** Two deterministic checks carry most of this load. `CHK-GST-ABN` validates the supplier ABN against ABN Lookup and **compares the invoice date against the supplier's GST registration `effectiveFrom`/`effectiveTo` dates** — those fields are available in the ABN Lookup data dictionary ([ABR data dictionary](https://abr.business.gov.au/Documentation/DataDictionary)), which makes "claimed a credit from a non-registered supplier" a computation rather than a judgement. `CHK-GST-ARITH` recomputes the GST on every line and asserts it is exactly 1/11th of the taxable portion, flagging rounding and mixed-supply cases. The remaining traps are per-client coding rules with an LLM fallback at T2 — never T0.

---

## 4. STP Phase 2, payroll and superannuation

### 4.1 Single Touch Payroll Phase 2

STP Phase 2 was mandatory from **1 January 2022**; the ATO's position is that all employers should now be reporting under Phase 2 unless covered by a deferral or exemption, with failure-to-lodge penalties otherwise ([ATO — What is STP](https://www.ato.gov.au/businesses-and-organisations/hiring-and-paying-your-workers/single-touch-payroll/what-is-stp)).

**Disaggregation of gross** is the defining Phase 2 requirement: gross, paid leave (types O/P/W/A/C/U), allowances, overtime, bonuses and commissions, directors' fees, lump sum W, and salary sacrifice must each be reported separately, with pre-sacrifice OTE amounts ([ATO — Disaggregation of gross](https://www.ato.gov.au/businesses-and-organisations/hiring-and-paying-your-workers/single-touch-payroll/in-detail/single-touch-payroll-phase-2-employer-reporting-guidelines/reporting-the-amounts-you-have-paid/disaggregation-of-gross)).

**Who may lodge.** The employer through STP-enabled software, or a third party who **must be a registered tax or BAS agent** (or registered payroll service provider), linked to the client in ATO systems, authorised for each pay event, with their software ID notified in Access Manager ([ATO — Registered agents providing a payroll service](https://www.ato.gov.au/tax-and-super-professionals/for-tax-professionals/your-practice/registered-agents-providing-a-payroll-service)). A non-DSP third party cannot initiate an STP lodgement.

### 4.2 Super guarantee and Payday Super — this changed on 1 July 2026

**Payday Super is live.** Anything in older material about quarterly super due dates (28 Oct / 28 Jan / 28 Apr / 28 Jul) is **stale for paydays from 1 July 2026** and still correct for earnings paid up to 30 June 2026.

| Item | Current position | Source |
|---|---|---|
| SG rate 2026–27 | **12.00%** (Norfolk Island transitional **11%**, rising to 12% from 1 July 2027) | [ATO — Super guarantee rates](https://www.ato.gov.au/tax-rates-and-codes/key-superannuation-rates-and-thresholds/super-guarantee/) |
| Earnings base | **Qualifying earnings (QE)**, replacing OTE as the SG base from 1 July 2026. QE = OTE **+ all commissions + salary-sacrificed amounts that would have been QE** + specified payments for the extended-employee definitions | [ATO — Explaining qualifying earnings](https://www.ato.gov.au/businesses-and-organisations/super-for-employers/payday-super-resources/explaining-qualifying-earnings) |
| Payment deadline | Contribution must be **received by the fund, with enough information to allocate it, within 7 business days after the QE day** (payday) | [ATO — Payment deadlines for Payday Super](https://www.ato.gov.au/businesses-and-organisations/super-for-employers/paying-super-on-payday/payment-deadlines-for-payday-super) |
| "Business day" | Excludes weekends and any day that is a public holiday **for the whole of any** Australian state or territory — a state-wide holiday anywhere removes that day nationally. Part-of-state holidays (e.g. Royal Hobart Show Day) still count as business days | same |
| First contribution concession | **20 business days** for the first contribution for a new employee, or to a new fund for an existing employee | same |
| Out-of-cycle payments | Due within 7 business days after the **next regular** QE payment | same |
| Who is covered | All SG-entitled workers, including independent contractors paid mainly for their labour, sportspeople/performers, and company directors/executives | same |
| SGC | ATO **calculates and assesses** the charge per QE day; **employers no longer lodge an SG statement** for paydays from 1 July 2026. Components: final shortfalls, notional earnings, an administrative uplift, and choice loading | [ATO — What happens if you don't pay super correctly](https://www.ato.gov.au/businesses-and-organisations/super-for-employers/missed-or-late-payday-super-payments/what-happens-if-you-dont-pay-super-correctly) |

**→ Architecture.** Payday Super converts superannuation from a quarterly batch task into a **per-payday, 7-business-day clock**. That has three consequences: (a) the Obligation Calendar needs a **national public-holiday calendar** with the "whole of any state or territory" rule encoded, because getting that wrong by one day creates an SGC liability; (b) clearing-house lead time must be modelled, since the deadline is *receipt by the fund*, not payment by the employer; (c) the super preparation case type runs weekly or fortnightly, not quarterly, which changes its volume and its cost profile entirely.

### 4.3 Award interpretation: why the factory must never do it

From **1 January 2025**, intentional underpayment of wages or entitlements is a **criminal offence** under s 327A of the Fair Work Act. It covers amounts payable under the FW Act or a fair work instrument — a modern award or enterprise agreement — including wages, penalty rates, overtime, allowances and, in most cases, **superannuation** ([FWO — Criminal prosecution](https://www.fairwork.gov.au/about-us/compliance-and-enforcement/criminal-prosecution); [DEWR announcement](https://www.dewr.gov.au/closing-loopholes/announcements/new-wage-theft-criminal-offence-will-commence-1-january-2025)).

Honest mistakes are not caught. The Explanatory Memorandum confirms that underpayments that are "accidental, inadvertent or based on genuine mistake" are excluded, and gives a genuine misclassification of an employee under a modern award as an example of conduct outside the offence ([Hardy, *Criminalisation of Wage Theft under the Fair Work Act*](https://minerva-access.unimelb.edu.au/server/api/core/bitstreams/b886b932-b4e2-4ecd-b9a4-e0071ec1e62c/content)). Prosecution requires intent. A small business employer who complies with the Voluntary Small Business Wage Compliance Code cannot be referred for prosecution by the FWO ([FWO](https://www.fairwork.gov.au/about-us/workplace-laws/legislation-changes/closing-loopholes/criminalising-wage-underpayments-and-other-issues)).

So the criminal risk is low for a good-faith error. The **civil** risk is not: serious contraventions of the NES, a modern award or an enterprise agreement attract higher penalties, and back-pay liability is uncapped.

The real argument against automating award interpretation is capability, not just liability. There are 100+ modern awards; classification turns on duties actually performed, qualifications, and age; and penalty, overtime, allowance, loading and span-of-hours rules interact in ways that are genuinely ambiguous and frequently litigated. An LLM will produce a fluent, confident, wrong answer, and the fluency is the danger — it will survive a human's review precisely because it reads well.

**→ Architecture. Award interpretation is a Tier A fully blocked action.** The factory may: read the award classification already recorded against an employee; recompute pay **against the rates and rules a human has configured**; detect that a computed rate falls below a configured minimum; detect anomalies (hours, rate changes, new allowances); and flag that an award or classification *may* need review. It may **never** determine a classification, select an award, derive a penalty or allowance entitlement, or change a pay rate. See [`design.md`](./design.md) §4.

---

## 5. Privacy Act 1988, the APPs, TFNs and cross-border disclosure

### 5.1 Does the Privacy Act even apply? (Usually yes, and the exceptions matter)

A business with annual turnover of **$3 million or less** is generally a small business operator outside the APPs (s 6D Privacy Act, [AustLII](https://www5.austlii.edu.au/au/legis/cth/consol_act/pa1988108/s6d.html)). But the OAIC lists exceptions that apply **regardless of turnover**, and two of them are live for this project ([OAIC — Small business](https://www.oaic.gov.au/privacy/privacy-guidance-for-organisations-and-government-agencies/organisations/small-business)):

- a business that is **a reporting entity under the AML/CTF Act 2006**, and
- a business **accredited under the Consumer Data Right**.

So: take on a Tranche 2 designated service (§7), or become CDR-accredited (§6), and the full APPs apply to you irrespective of turnover. Also on the list: trading in personal information, Commonwealth contractors, health service providers, related entities, and opting in under s 6EA.

**→ Architecture.** Do not design to the small business exemption. Build to full APP compliance; it is one AML trigger or one CDR accreditation away in any case, and the TFN Rule (§5.2) applies regardless.

### 5.2 TFNs: the hardest constraint in this document

The **Privacy (Tax File Number) Rule 2015**, made under s 17 of the Privacy Act and enforced through s 18, binds a **"file number recipient"** — under s 11, any entity in possession or control (lawfully or unlawfully) of a record containing TFN information. A TFN recipient **must not record, collect, use or disclose TFN information unless permitted under taxation, personal assistance or superannuation law** ([OAIC — TFN Rule guidance](https://www.oaic.gov.au/privacy/privacy-guidance-for-organisations-and-government-agencies/handling-personal-information/the-privacy-tax-file-number-rule-2015-and-the-protection-of-tax-file-number-information)).

Four things make this bite harder than ordinary privacy obligations:

1. **There is no small-business exemption and no turnover threshold.** The OAIC lists the TFN Rule as a Privacy Act obligation that applies to small businesses separately from the APPs ([OAIC — Small business](https://www.oaic.gov.au/privacy/privacy-guidance-for-organisations-and-government-agencies/organisations/small-business)). Tax agents and accountants are expressly named as approved recipients ([OAIC TFN guidance §1](https://www.oaic.gov.au/privacy/privacy-guidance-for-organisations-and-government-agencies/handling-personal-information/the-privacy-tax-file-number-rule-2015-and-the-protection-of-tax-file-number-information)).
2. **It applies to individuals only** — not to corporations, partnerships, super funds or trusts (same source). An entity's TFN is protected by the TAA but not the TFN Rule.
3. **Breach is an interference with privacy**, complainable to the Information Commissioner.
4. **Criminal exposure sits underneath it.** TAA ss 8WA and 8WB create offences for unauthorised requirement/request that a TFN be quoted, and for unauthorised recording, maintaining a record of, use, or disclosure of an individual's TFN. The OAIC notes penalties can include imprisonment and fines ([OAIC](https://www.oaic.gov.au/privacy/privacy-guidance-for-organisations-and-government-agencies/handling-personal-information/the-privacy-tax-file-number-rule-2015-and-the-protection-of-tax-file-number-information); [TFN Rule, ATO copy](https://www.ato.gov.au/law/view/pdf/ldt/tfn2015-001.pdf) ¶5(3)).

**Status note:** the TFN Rule is due to **sunset on 1 April 2027**. The OAIC opened consultation on 4 November 2026 and proposes remaking it on substantially the same terms ([OAIC consultation](https://www.oaic.gov.au/engage-with-us/consultations/consultation-on-remaking-the-privacy-tax-file-number-rule-2015)). Treat the obligation as continuing.

**→ Architecture — the TFN lock.** The design decision here is stronger than "route TFNs to a self-hosted model":

> **No tax file number ever reaches any language model, cloud or self-hosted.**

The justification is that **no bookkeeping reasoning task requires one**. A TFN is an identifier to be carried, validated and transmitted — never reasoned about. So the correct handling is tokenisation at the boundary, not careful routing:

1. **Detect and tokenise at ingest.** Any 8–9 digit candidate passing the ATO TFN checksum algorithm, in any ingested document, ledger field, payroll export or email, is replaced with an opaque token (`tfn:01HQ…`) before it enters the factory's working store. Detection is deterministic and runs *before* classification, not after.
2. **Vault the value.** Plaintext TFNs live only in a dedicated encrypted store with its own key, its own access path, and per-access audit logging. Nothing in the orchestrator, the object store, the trace store, the usage ledger or the dashboard holds one.
3. **Redact at the gateway as a second line.** The LLM gateway runs the same detector on every outbound prompt and **fails the call** rather than redacting silently, so a leak is a loud error, not a quiet near-miss.
4. **Never render by default.** The Operator Console shows `•••••123` unless a user with the right explicitly reveals it, and the reveal is audit-logged.
5. **Three controls, not one.** Tokeniser, gateway detector, and a periodic scanner over the stores. Each assumes the others may fail.

The same treatment extends to **bank account numbers + BSB** (fraud risk and the lever for the single worst failure mode in this domain — see §8), **myID / machine credential material**, and **superannuation member numbers**.

### 5.3 APP 8: cross-border disclosure, and why you end up in Australia

Before disclosing personal information to an overseas recipient, an APP entity must take **such steps as are reasonable in the circumstances** to ensure the recipient does not breach the APPs (APP 8.1). And under **s 16C**, where APP 8.1 applies and the APPs do not otherwise apply to the recipient, **an act by the overseas recipient that would breach the APPs is taken to have been done by you, and to be a breach by you** ([OAIC — APP 8 guidelines](https://www.oaic.gov.au/privacy/australian-privacy-principles/australian-privacy-principles-guidelines/chapter-8-app-8-cross-border-disclosure-of-personal-information); [s 16C, AustLII](https://www8.austlii.edu.au/cgi-bin/viewdoc/au/legis/cth/consol_act/pa1988108/s16c.html)).

An "overseas recipient" is someone not in Australia, not the disclosing entity itself, and not the individual. **Sending information to your own overseas office is not a disclosure under APP 8** (OAIC guidelines ¶8.5–8.6) — relevant if the factory's self-hosted inference ever runs on the practitioner's own infrastructure abroad, though that is not recommended.

There are exceptions in APP 8.2, including informed consent, so cross-border disclosure is not absolutely prohibited. But the combination that matters here is:

- **APP 8 + s 16C** — you wear the overseas model provider's breaches as your own; and
- **TASA Code item 6** (§1.4) — you need each client's positive, informed, documented consent naming where their data goes; and
- **TPB's suggestion not to imply work is done in Australia if it is not** (§1.4).

**→ Architecture.** The practical effect is that **Australian data residency or self-hosted inference is the default path for anything carrying personal information**, with cross-border routing available only where (a) the client has given recorded, provider-specific consent, (b) the provider is on an approved list with contractual APP-equivalent commitments, zero retention and no training, and (c) the payload carries no TFN or bank credential (which the tokeniser guarantees anyway). This is a **routing constraint evaluated before cost**, exactly where the engineering factory evaluates repo classification. It is also the main reason the model routing table in [`design.md`](./design.md) §8.3 has a "never cloud" column.

### 5.4 Notifiable Data Breaches

([OAIC — Part 4: NDB scheme](https://www.oaic.gov.au/privacy/notifiable-data-breaches/preventing-preparing-for-and-responding-to-data-breaches/data-breach-preparation-and-response/part-4-notifiable-data-breach-ndb-scheme); [OAIC quick reference](https://www.oaic.gov.au/privacy/notifiable-data-breaches/quick-reference-guide-for-responding-to-data-breaches))

An **eligible data breach** needs three things: unauthorised access to, unauthorised disclosure of, or loss of personal information the entity holds; **likely to result in serious harm** to one or more individuals; and the entity has not prevented that likely risk through remedial action.

- On **reasonable grounds to believe** an eligible breach occurred: **promptly notify** affected individuals and the Commissioner.
- On **suspicion**: take all reasonable steps to complete an assessment **within 30 calendar days** of becoming aware of the grounds for suspicion.
- Entities with Privacy Act obligations limited to particular information types — such as a small business required to secure TFN information — need not notify about breaches of information outside that scope.

**→ Architecture.** A bookkeeping factory holds exactly the data set that makes "serious harm" easy to establish: names, addresses, dates of birth, bank details, and TFNs. The 30-day assessment clock means the audit log must be able to answer *"whose personal information was in that run's prompt?"* retrospectively. That is a design requirement on the trace store: record **which client, which entity, which individuals' records** were in scope for every run, even though the payload itself is redacted or expired. Without it, a breach assessment becomes "we must assume everyone".

### 5.5 Automated decision-making transparency — commences 10 December 2026

The *Privacy and Other Legislation Amendment Act 2024* inserts **APP 1.7–1.9**, commencing **10 December 2026** (24 months after Royal Assent on 10 December 2024) ([Act, commencement table item 7 and the APP 1.7 text](https://www.legislation.gov.au/C2024A00128/asmade/2024-12-10/text/original/epub/OEBPS/document_1/document_1.html)).

Where an APP entity has arranged for a computer program to make — or **do a thing substantially and directly related to making** — a decision that could reasonably be expected to **significantly affect the rights or interests of an individual**, and personal information is used in the program's operation, the privacy policy must disclose: the kinds of personal information used; the kinds of decisions made **solely** by the program; and the kinds of decisions the program **substantially and directly supports**. A "decision" includes refusing or failing to decide, and may affect rights beneficially or adversely.

This is **18 days away** as at the date of this document.

**→ Architecture.** Two things. (a) The factory must be able to **generate the APP 1.7 disclosure from its own configuration** — the list of case types, what personal information each uses, and whether each is fully automated or human-approved. Hand-maintaining that text will drift from what the system actually does. (b) The design's "nothing lands without a human" rule puts most of the factory in the *"substantially and directly supports"* bucket rather than the *"made solely by"* bucket, which is a materially better place to be — but it still must be disclosed. Payroll decisions are the ones most likely to "significantly affect the rights or interests of an individual", which is another reason payroll stays human-decided.

### 5.6 Statutory tort

A statutory tort for serious invasions of privacy — intrusion upon seclusion, or misuse of information — commenced **10 June 2025**. It requires a reasonable expectation of privacy, intentional or reckless conduct, seriousness, and that the privacy interest outweighs countervailing public interest. It extends beyond APP entities ([OAIC — Statutory tort](https://www.oaic.gov.au/privacy/your-privacy-rights/more-privacy-rights/statutory-tort-for-serious-invasions-of-privacy)). The small-business exemption does not shield you from it.

---

## 6. Consumer Data Right / Open Banking

Relevant only if bank feed data is sourced through CDR rather than from the ledger or a screen-scraping aggregator.

**Accreditation.** The CDR Rules set two accreditation levels — **unrestricted** and **sponsored** (rule 5.1A); a sponsored person may only request data through a registered sponsor and must not have a CDR representative (rule 5.1B). A **CDR representative** is an *unaccredited* person contracting with an unrestricted principal, where the principal collects the data and discloses it to the representative (rule 1.10AA) ([CDR Rules](https://www.legislation.gov.au/F2020L00094/2024-11-12/2024-11-12/text/original/epub/OEBPS/document_1/document_1.html)). Accreditation is ACCC-assessed on fit-and-proper, information security, dispute resolution and insurance grounds ([cdr.gov.au](https://www.cdr.gov.au/for-providers/become-accredited-data-recipient)).

**Trusted advisers.** Rule 1.10C(2) classes include qualified accountants and **registered tax agents, BAS agents and tax (financial) advisers within the meaning of the TASA**. But trusted advisers "are not CDR participants and are therefore not subject to the privacy safeguards" — CDR protections stop at the point of disclosure, and the discloser must take reasonable steps to verify class membership, e.g. against the TPB register ([OAIC — Trusted advisers](https://www.oaic.gov.au/consumer-data-right/consumer-data-right-guidance-for-business/privacy-obligations/trusted-advisers-in-the-consumer-data-right-system)). **A bookkeeping software vendor is not a trusted adviser class.** The *human agent* can receive CDR data as a trusted adviser; the *software* cannot, on that basis alone.

**Outsourced service providers.** An accredited person may engage an OSP under a written arrangement meeting rule 1.10(3): the OSP must comply with Privacy Safeguards 4 and 6–9 and the principal's deletion policy as if it were the principal, implement Schedule 2 security controls, not disclose outside the chain, and delete or return records on direction. The principal is liable for its direct and indirect OSPs ([OAIC — CDR outsourcing arrangements](https://www.oaic.gov.au/consumer-data-right/consumer-data-right-guidance-for-business/privacy-obligations/cdr-outsourcing-arrangement-privacy-obligations-for-a-principal-of-an-outsourced-service-provider)).

**Use limits.** Rule 1.8 data minimisation: do not collect more data, or over a longer period, than reasonably needed; do not use or disclose beyond what is reasonably needed for the consented purpose. Privacy Safeguard 6 permits use or disclosure only under a **current** consent. **Privacy Safeguard 12** requires redundant CDR data to be deleted or de-identified, and a consumer's deletion election **extends to derived data** ([OAIC PS12](https://www.oaic.gov.au/__data/assets/pdf_file/0016/8323/chapter-12-privacy-safeguard-12-final.pdf)).

**→ Architecture.** Three consequences. (a) CDR accreditation brings the full APPs regardless of turnover (§5.1) — accreditation is not free. (b) **PS12's extension to derived data is an architectural requirement, not a policy**: if a coding rule or an exemplar is derived from CDR transaction data and the consumer elects deletion, that derived artefact must be deletable. This directly constrains the learning loop ([`design.md`](./design.md) §11) — derived rules must carry lineage back to their source consents. (c) The realistic access path for a small builder is **CDR representative of, or OSP to, an existing unrestricted ADR** (a CDR-as-a-service intermediary), not direct accreditation.

**Context.** A screen-scraping ban was flagged by Treasury in March 2025 but **has no commencement date** ([Treasury consultation](https://treasury.gov.au/consultation/c2023-436961)). Aggregator feeds that rely on credential sharing remain lawful but are on notice — do not build a long-term dependency on them.

---

## 7. AML/CTF Tranche 2

The new AML/CTF laws **commenced 1 July 2026**. Newly regulated businesses had to enrol with AUSTRAC by **29 July 2026**, or within **28 days** of first providing a designated service ([AUSTRAC — Enrol now](https://www.austrac.gov.au/news-and-media/article/enrol-now-and-meet-your-obligations); [Tranche 2 factsheet](https://www.austrac.gov.au/sites/default/files/2025-07/AMLCTF_obligations_factsheet_for_tranche_2_REs.pdf)).

**But the trigger is the designated service, not the profession.** Obligations attach only if you provide a designated service with a geographical link to Australia ([AUSTRAC — Professional designated services](https://www.austrac.gov.au/new-austrac/designated-services-newly-regulated-entities/professional-designated-services)). For an accountant or bookkeeper, the most relevant is **Table 6 item 3**: receiving, holding and controlling (including disbursing) or managing a person's money or other property, **as part of assisting them to plan or execute a transaction**, where your actions **directly advance** the transaction. Assistance that merely *influences* a transaction does not qualify. AUSTRAC's worked example: an accounting practice that receives client funds into its own bank account and pays the client's lease and school fees from them **is likely** providing an item 3 designated service.

Routine bookkeeping work — coding in Xero or MYOB, reconciling, preparing and lodging BAS, running payroll from the client's own bank account, advising on GST — does not on its own trigger enrolment.

**Obligations if triggered:** enrol within 28 days and keep details current within 14 days of change; an AML/CTF program approved by senior management and overseen by the governing body; an appointed AML/CTF compliance officer (who may be the same person as the senior manager and the governing body in a small practice); staff training; initial customer due diligence **before** providing the service, ongoing CDD, and enhanced CDD for high risk; suspicious matter reporting; internal reviews and an independent evaluation **at least every three years** ([factsheet](https://www.austrac.gov.au/sites/default/files/2025-07/AMLCTF_obligations_factsheet_for_tranche_2_REs.pdf)).

**→ Architecture — this reinforces the payment lock.** The cleanest way for the factory to stay clear of item 3 is for it to **never receive, hold, control, disburse or manage client money**. That is already a Tier A blocked action ([`design.md`](./design.md) §4) for fraud reasons; Tranche 2 gives it a second, independent justification. If the practice using the factory *does* take on a designated service for other reasons, note the knock-on from §5.1: becoming a reporting entity brings the full APPs regardless of turnover, and the factory's client onboarding case type should then capture CDD evidence as a first-class artefact.

---

## 8. Lodgement and access channels: what is machine-reachable

This section is the practical boundary of automation. It is evidence for the Tier A/B/C split in [`design.md`](./design.md) §4.

### 8.1 SBR2 / PLS — accredited DSPs only

SBR2 is the ATO's ebMS3/AS4 messaging channel; PLS is the ATO's main electronic lodgement channel for tax and BAS agents ([ATO — PLS](https://www.ato.gov.au/tax-and-super-professionals/digital-services/practitioner-lodgment-service); [ATO — ebMS3 client](https://softwaredevelopers.ato.gov.au/ebms3client)). Activity statements are explicitly *"only available via the SBR ebMS3 (SBR2) platform"* ([SBR — Activity statements](https://www.sbr.gov.au/digital-service-providers/developer-tools/australian-taxation-office-ato/activity-statements)).

Access requires registering as a **Digital Service Provider**, building and testing in EVTE, passing the **Operational Security Framework** questionnaire, passing production verification testing, and being **whitelisted** ([ATO — Getting started](https://softwaredevelopers.ato.gov.au/getting_started)). OSF requirements are risk-scaled across categories A–E by hosting model, client record volume and API risk rating ([ATO — Meeting requirements](https://softwaredevelopers.ato.gov.au/operational_framework/meeting-requirements)).

| Control | Category A (cloud/SaaS, >10k records or SSP) | Lower categories |
|---|---|---|
| Certification | Independent **IRAP (ISM) or ISO/IEC 27001** | Independent cert *or* self-assessment (ISM, 27001/2/17, SOC 2, OWASP ASVS, NIST CSF) |
| MFA | Mandatory for all staff and end users; shared logins blocked | Recommended (Cat E: unique logins mandatory) |
| Data hosting | Onshore by default; offshore by exception | Same where data is hosted |
| Audit logging | Mandatory, 12-month retention | Optional at Cat E |
| TLS | **1.3 minimum from 31 January 2026** | Same |

Source: [ATO — Requirements for DSPs](https://softwaredevelopers.ato.gov.au/RequirementsforDSPs); [ATO digital wholesale services](https://www.ato.gov.au/online-services/ato-digital-wholesale-services). Ongoing: annual review or assurance, notification of environment changes, immediate breach reporting; failure means restricted access or **de-whitelisting** ([ATO — Maintaining compliance](https://softwaredevelopers.ato.gov.au/operational_framework/maintaining-compliance)). **[UNVERIFIED]** — penetration testing and the ASD Essential Eight are not confirmed as named standalone OSF controls; the ATO cites ACSC hardening and cryptography guidelines.

There is a narrower **in-house developer** path for software managing an organisation's *own* affairs, not distributed outside it and not for commercial gain; it still registers but faces lighter Category D/E requirements, and for STP-only own-use software the OSF does not apply at all ([ATO — OSF scope](https://softwaredevelopers.ato.gov.au/operational_framework/scope-dsp-operational-security-framework); [ATO — STP product registration](https://softwaredevelopers.ato.gov.au/STP_ProductRegistration)). **This does not extend to lodging for clients.**

**Verdict: a solo-built commercial product will not realistically obtain SBR2 production access.** The factory prepares; a whitelisted DSP product, driven by the human agent, lodges.

### 8.2 Online Services for Agents — human only, scraping expressly banned

There is no API. Machine credentials *"cannot be used for any ATO online services such as Online services for agents and Access Manager"*, and myID cannot be used for SBR services — the channels are deliberately separate ([ATO — Using Digital ID, RAM and machine credentials](https://softwaredevelopers.ato.gov.au/usingdigitalidramandmachinecredentials)).

The OSfA terms and conditions, clause 6, state that the services are *"designed and intended for human interaction only"* and prohibit *"any form of automated or systematic extraction device, program, algorithm or methodology… 'screen-scrapers', 'bots' or 'spiders'"*. Credential sharing is banned under clause 1. Breach can mean suspension or termination ([ATO — OSfA terms and conditions](https://www.ato.gov.au/tax-and-super-professionals/digital-services/online-services-for-agents/ato-online-services-for-agents-terms-and-conditions)). The DSP-facing reasonable use policy repeats the prohibition ([ATO PDF](https://softwaredevelopers.ato.gov.au/sites/default/files/2025-02/Reasonable_use_of_ATO_digital_wholesale_services.pdf)).

**myGovID was renamed myID on 13 November 2024**; credentials, identity strength and RAM authorisations carried over ([myID](https://www.myid.gov.au/news/mygovid-has-changed-its-name-to-myid)). Each staff member needs their own myID on their own device; sharing is prohibited ([ATO](https://www.ato.gov.au/online-services/tax-agents/digital-id-and-ram-for-tax-professionals)).

**→ Architecture. No browser automation against any ATO portal, ever, under any circumstances.** No agent credentials in the factory. This is a Tier A block with a bright line and a named prohibition behind it. It is also a tempting shortcut that would, if taken, risk the practice's agent access — the thing the whole business depends on.

### 8.3 ABN Lookup — free and genuinely useful

Registration is free; accept the Web Services Agreement and the ABR issues an authentication **GUID** required on every call ([ABR — Web service registration](https://abr.business.gov.au/Documentation/WebServiceRegistration)). The data dictionary confirms the response carries `goodsAndServicesTax` with `effectiveFrom`/`effectiveTo`, `entityStatus` with effective dates, `entityType`, `mainName`/`organisationName`, `legalName` and ACN ([ABR — Data dictionary](https://abr.business.gov.au/Documentation/DataDictionary)). A weekly bulk XML extract is published under CC-BY 3.0 AU and includes GST status and registration date ([ABR — Bulk extract](https://abr.business.gov.au/Tools/BulkExtract); [data.gov.au](https://data.gov.au/data/dataset/abn-bulk-extract)).

**[UNVERIFIED]** — no numeric rate limit is published. The agreement permits the ABR to suspend access to protect its interests; service is "as is, as available"; you must not imply Commonwealth endorsement and must delete withdrawn records on notice ([ABR — Web Services Agreement](https://abr.business.gov.au/Tools/WebServicesAgreement/reading)). Avoid trading names: not updated since 2012.

**→ Architecture.** Mirror the bulk extract locally and refresh weekly; use the live API only for misses and for date-sensitive GST registration checks. This keeps `CHK-GST-ABN` fast, free, offline-capable, and inside the practice's own infrastructure.

### 8.4 Summary — the automation boundary

| Reachable by the factory, no accreditation | Accredited parties only | Human in a portal only |
|---|---|---|
| Ledger read/write within the OAuth scopes granted (Xero, MYOB, QBO) | SBR2/PLS lodgement of activity statements, tax returns, TPAR, TFND | Online Services for Agents, Access Manager, Online services for business |
| ABN Lookup API and bulk extract | STP pay event submission | myID authentication, RAM linking, machine credential creation |
| OCR, extraction, coding, reconciliation logic, BAS worksheet computation, variance and anomaly analysis, working papers | CDR banking data (unrestricted/sponsored ADR, or representative/OSP of one) | Establishing any bank feed, in all three ledgers |
| Bank data via an aggregator or an accredited CDR intermediary | | Xero bank reconciliation; QBO "For Review" categorisation |
| Document storage, evidence packs, client queries | | The final review-and-submit act, under the agent's own credential |

---

## 9. Obligations register — what the factory must track per client

A consolidated view for the Obligation Calendar ([`design.md`](./design.md) §6.4). Verify each against the client's actual ATO-recorded cycle; do not infer.

| Obligation | Frequency | Due | Lead time the factory should enforce |
|---|---|---|---|
| Quarterly BAS (agent, electronic, eligible) | Quarterly | See §3.2 table | 10 business days before, work complete; 3 before, pack ready |
| Monthly BAS | Monthly | 21st of following month (no agent concession) | 5 business days |
| December monthly BAS (≤$10m, electronic, agent) | Annual | 21 February | 5 business days |
| IAS (PAYGW/PAYGI) | Monthly or quarterly | Per cycle | 5 business days |
| **Super guarantee (Payday Super)** | **Every payday** | **Fund must receive within 7 business days of the QE day** | **2 business days, plus clearing-house lead time** |
| STP pay event | Every pay run | On or before payday | Same day |
| GST registration threshold | Continuous | Register within 21 days of exceeding | Alert at 85% of threshold on a rolling 12-month basis |
| TPAR | Annual | 28 August | 10 business days |
| Taxable payments / PAYGW annual report | Annual | Per ATO program | 10 business days |
| Record retention | Continuous | 5 years (7 recommended) | Retention policy enforced by the store |

---

## 10. Sources

Primary regulators, all checked 22 November 2026:

- **ATO** — [ato.gov.au](https://www.ato.gov.au), [softwaredevelopers.ato.gov.au](https://softwaredevelopers.ato.gov.au), [sbr.gov.au](https://www.sbr.gov.au)
- **Tax Practitioners Board** — [tpb.gov.au](https://www.tpb.gov.au)
- **OAIC** — [oaic.gov.au](https://www.oaic.gov.au)
- **Fair Work Ombudsman** — [fairwork.gov.au](https://www.fairwork.gov.au)
- **AUSTRAC** — [austrac.gov.au](https://www.austrac.gov.au)
- **Australian Business Register** — [abr.business.gov.au](https://abr.business.gov.au)
- **CDR** — [cdr.gov.au](https://www.cdr.gov.au), [legislation.gov.au](https://www.legislation.gov.au)

### Items marked unverified in this document

1. The $82,500 / $412,500 unregistered-BAS-service penalty figures (§1.1) — penalty units are indexed; confirm the current value.
2. Penetration testing and ASD Essential Eight as named standalone OSF controls (§8.1).
3. ABN Lookup numeric rate limits (§8.3) — none published.
4. The GST coding traps in §3.3 are drawn from common practice experience rather than individually cited rulings; confirm each against current ATO guidance or the relevant GSTR before enabling it as a rule.
5. Commencement of any screen-scraping ban for bank data (§6) — flagged by Treasury, no date.

### Review before go-live

Before the factory touches real client data, have a registered BAS or tax agent confirm: the Tier A/B/C action split in [`design.md`](./design.md) §4; the engagement-letter and consent wording generated for Code item 6 and APP 8; the supervision model in §1.2; and the APP 1.7 automated-decision disclosure required from 10 December 2026. Have a privacy practitioner confirm the TFN handling in §5.2 and the breach-assessment capability in §5.4.
