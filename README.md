# Bookkeeping Factory

Self-hosted control plane for Australian bookkeeping automation: extract AP invoices, run deterministic GST/invoice checks, stage **draft** Xero bills after human review. **Never lodge, pay, or finalise.**

Phase 0 spike + Phase 1 skeleton (Xero-first `ap_extraction` / `gst_review` / `bas_prep`), multi-client from day one.

## Hard rules

- No lodge / pay / finalise code paths or OAuth scopes (CI conformance fails the build if they appear)
- TFNs are tokenised at ingest; the LLM gateway **fails** any call containing a TFN
- Arithmetic is done by the Checks Engine, never by a model. Australian GST is 10% of the ex-GST amount (1/11 of the GST-inclusive total). GST-free (`FRE`) and BAS Excluded lines must have zero GST, and ex-GST + GST must equal the total.
- Fraud checks (`CHK-FRAUD-*`) are deterministic too. A model never decides them. Supplier bank details are compared as vault tokens; raw BSB and account numbers are not stored and are not sent to a model.
- Failures on arithmetic / ABN / duplicate checks **block** (no “ask a bigger model”). Blocking fraud flags block as well. A warn is shown and does not block.
- No secrets in git — use `.env` from `.env.example`

## Stack

| Layer | Choice |
|---|---|
| Core / Checks / connectors | Go |
| Operator Console | TypeScript (Next.js) |
| DB / evidence | Postgres (append-only provenance) |
| Orchestration | Interface only in this PR (Temporal next) |
| Inference | Mock extractor by default; env-pluggable LLM (small local, heavy AU cloud) |

## Quick start (synthetic demo)

No Docker and no credentials. The API keeps the queue in memory.

```bash
cp .env.example .env
make deps
make demo          # terminal 1 — sample firm on :8080
make run-console   # terminal 2 — review console on :3000
```

Open http://localhost:3000. The sample is three Australian clients (a Sydney consultancy, a Melbourne cafe group, a Brisbane law firm) and 26 supplier bills: clean tax invoices, a GST-free food bill, a BAS-excluded stamp duty bill, one example of each Phase 0 check failure, and six fraud cases (a changed-BSB letter, a lookalike supplier, an ABN name that does not match ABN Lookup, a cancelled ABN charging GST, a near-duplicate, and a split just under the approval threshold).

`make up` and `make migrate` need a local Docker engine and are not used by this demo. `make test`, `make scorecard`, and `make lint` do not need Docker.

`make scorecard` measures the corpus in its own process. It does not fill a running API. Use `make demo`, or `go run ./cmd/factory load -dir fixtures/invoices` against an API that is already up. `factory load` reads `.txt` and `.pdf` only and takes each invoice's `client_id` from `ground-truth.json`.

Restarting `make demo` reloads the sample invoices and drops decisions made in the console. The scorecard's median review time is a simulated baseline, not the console stopwatch.

## Where Chris puts real data later

| What | Where |
|---|---|
| Real / redacted invoice PDFs | `data/real-invoices/` (gitignored) |
| Drop-folder for intake | `data/inbox/` |
| Credentials & keys | `.env` (never commit) — see `.env.example` |
| ABN Lookup GUID | `ABN_LOOKUP_GUID` in `.env` |
| Xero private app | `XERO_CLIENT_ID` / `XERO_CLIENT_SECRET` / `XERO_TENANT_ID` |
| Local + AU cloud model keys | `LOCAL_LLM_*` / `AU_CLOUD_LLM_*` |
| Design & compliance | `docs/bookkeeping-factory/` |

Until credentials are set, fake Xero, the ABN mirror, the mock extractor, and a disabled OCR path run end-to-end on fixtures. The API keeps using the in-memory store unless `FACTORY_STORE=postgres`. Set `FACTORY_API_TOKEN` (and the same value as `NEXT_PUBLIC_FACTORY_API_TOKEN` for the console) to require a bearer token; while it is empty, local review stays open. `POST /api/ingest` only reads files inside `FACTORY_INBOX_DIR`.

`factory disclose` writes [`docs/app-1.7-disclosure.md`](docs/app-1.7-disclosure.md) from the case types the program actually runs. No decision is made solely by the program. The named registered agent is reported as not yet appointed until `REGISTERED_AGENT_NAME` is set.

## Layout

```
apps/console/          Operator review console (keyboard-first)
cmd/                   CLI entrypoints (factory API, scorecard, generate-fixtures)
internal/              Go packages (checks, tfn, gateway, extract, connectors, store…)
migrations/            Postgres schema (client_id + consent from day one)
fixtures/              Golden/broken checks, synthetic invoices, ABN mirror, TFN red-team
docs/                  Copied design + build plan
```

## Fraud checks

The Checks Engine compares each bill with that client's supplier master and payment history. Nothing is decided by a model.

| Check | Severity | What it catches |
|---|---|---|
| `CHK-FRAUD-BANK` | block | BSB or account token differs from the supplier master or an earlier bill |
| `CHK-FRAUD-REMIT` | block | Payment-instruction text ("new bank details", "urgent payment") |
| `CHK-FRAUD-LOOKALIKE` | block | Name or ABN close to a different supplier on this client's master |
| `CHK-FRAUD-ABNNAME` | block | Invoice name does not match the ABN Lookup entity name |
| `CHK-FRAUD-ABNSTATUS` | block | ABN cancelled, or GST charged by a supplier who is not GST-registered |
| `CHK-FRAUD-NEARDUP` | block | Same supplier and amount with a different invoice number, or the same invoice number on another supplier |
| `CHK-FRAUD-SPLIT` | block | Bills just under `FRAUD_APPROVAL_THRESHOLD` (default $1,000) from the same supplier within 14 days |
| `CHK-FRAUD-NEW` | warn | First bill from a supplier who is not on this client's master |
| `CHK-FRAUD-AMOUNT` | warn | Total is at least 3× or at most a quarter of the supplier's usual amount |
| `CHK-FRAUD-ROUND` | warn | Total is an exact hundred dollars and at least $1,000 |
| `CHK-FRAUD-DATE` | block if the date is in the future; otherwise warn | Future date, or a weekend or national public holiday when the supplier's history is weekdays |

Blocking fraud flags cannot be batch-approved. Override and approve asks for a reason and an attestation, writes both to the audit trail, and stages a draft. It does not pay.

Supplier master and payment history live in the in-memory store and in `migrations/003_supplier_master.sql`. Every row is keyed by `client_id`. Bank columns are vault tokens.

## Scorecard

`make scorecard` reports:

1. Field-level extraction accuracy vs hand labels  
2. Seeded GST / ABN / duplicate / fraud error catch rate  
3. Median review seconds per item (simulated + recorded from console)  
4. TFN-leak store scan (must be zero outside the vault)

## Docs

- [`docs/build-plan.md`](docs/build-plan.md)
- [`docs/bookkeeping-factory/design.md`](docs/bookkeeping-factory/design.md)
- [`docs/bookkeeping-factory/australian-compliance.md`](docs/bookkeeping-factory/australian-compliance.md)
- [`docs/bookkeeping-factory/open-questions.md`](docs/bookkeeping-factory/open-questions.md)
- [`docs/app-1.7-disclosure.md`](docs/app-1.7-disclosure.md)
