"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";

type CheckResult = {
  check_id: string;
  verdict: string;
  severity?: string;
  detail?: string;
  computed?: Record<string, unknown>;
  expected?: Record<string, unknown>;
};

type Extraction = {
  supplier_name?: string;
  supplier_abn?: string;
  invoice_number?: string;
  issue_date?: string;
  description?: string;
  line_amount_ex_gst?: string;
  gst_amount?: string;
  total_inc_gst?: string;
  buyer_name?: string;
  buyer_abn?: string;
  account_code?: string;
  tax_code?: string;
  currency?: string;
};

type StagedBill = {
  contact_name?: string;
  invoice_number?: string;
  date?: string;
  line_amount?: string;
  gst_amount?: string;
  total?: string;
  account_code?: string;
  tax_type?: string;
  description?: string;
  status?: string;
};

type Item = {
  id: string;
  case_id: string;
  client_id: string;
  source_ref?: string;
  source_text?: string;
  extraction: Extraction;
  check_results?: CheckResult[];
  status: string;
  confidence: number;
  review_seconds?: number;
  staged_ledger_id?: string;
  staged_bill?: StagedBill;
  decision_reason?: string;
  decision_note?: string;
};

type Client = { id: string; name: string; abn?: string };
type Account = { code: string; name: string; allowed_tax_codes?: string[] };
type Provenance = {
  record?: Record<string, unknown>;
  hash?: string;
  prev_hash?: string;
  created_at?: string;
};

type DerivationInput = { name: string; value: string };
type DerivationUnit = "money" | "ratio";
type DerivationLine = {
  id: string;
  label: string;
  check_id: string;
  formula: string;
  inputs: DerivationInput[];
  stated: string;
  computed: string;
  difference: string;
  match: boolean;
  unit: DerivationUnit;
};
type DerivationView = {
  item_id: string;
  lines: DerivationLine[];
  rendered: string;
  sha256: string;
};

type Draft = {
  supplier_name: string;
  supplier_abn: string;
  invoice_number: string;
  issue_date: string;
  description: string;
  line_amount_ex_gst: string;
  gst_amount: string;
  total_inc_gst: string;
  buyer_name: string;
  buyer_abn: string;
  account_code: string;
  tax_code: string;
};

type DecisionKind = "reject" | "defer" | "query";

const API = process.env.NEXT_PUBLIC_FACTORY_API_URL || "http://127.0.0.1:8080";
const API_TOKEN = process.env.NEXT_PUBLIC_FACTORY_API_TOKEN || "";

function apiHeaders(jsonBody: boolean): HeadersInit {
  const headers: Record<string, string> = {};
  if (jsonBody) headers["Content-Type"] = "application/json";
  if (API_TOKEN) headers.Authorization = `Bearer ${API_TOKEN}`;
  return headers;
}

const REASONS = [
  "wrong-account",
  "gst-treatment",
  "wrong-supplier",
  "duplicate",
  "extraction-error",
  "needs-client-info",
  "supplier-confirmed",
  "not-fraud",
  "other",
];

const STATUSES = [
  "all",
  "pending_review",
  "blocked",
  "staged",
  "rejected",
  "deferred",
  "awaiting_client",
];

const STATUS_LABEL: Record<string, string> = {
  all: "All statuses",
  pending_review: "Needs review",
  blocked: "Blocked",
  staged: "Staged drafts",
  rejected: "Rejected",
  deferred: "Deferred",
  awaiting_client: "Awaiting client",
};

const CHECK_LABEL: Record<string, string> = {
  "CHK-INV-FIELDS": "Missing tax invoice fields",
  "CHK-INV-1000": "Buyer identity missing ($1,000+)",
  "CHK-GST-ARITH": "GST mismatch",
  "CHK-GST-ABN": "Supplier GST registration",
  "CHK-DUP-PAYMENT": "Possible duplicate payment",
  "CHK-ACCT-VALID": "Account or tax code issue",
  "CHK-FRAUD-BANK": "Bank details changed",
  "CHK-FRAUD-NEW": "New supplier",
  "CHK-FRAUD-LOOKALIKE": "Lookalike supplier",
  "CHK-FRAUD-ABNNAME": "ABN name mismatch",
  "CHK-FRAUD-ABNSTATUS": "ABN cancelled or not GST-registered",
  "CHK-FRAUD-NEARDUP": "Near-duplicate invoice",
  "CHK-FRAUD-SPLIT": "Split under approval threshold",
  "CHK-FRAUD-AMOUNT": "Unusual amount",
  "CHK-FRAUD-ROUND": "Round amount",
  "CHK-FRAUD-DATE": "Weekend, holiday, or future date",
  "CHK-FRAUD-REMIT": "Payment instruction",
};

const REASON_LABEL: Record<string, string> = {
  "wrong-account": "Wrong account",
  "gst-treatment": "GST treatment",
  "wrong-supplier": "Wrong supplier",
  duplicate: "Duplicate",
  "extraction-error": "Extraction error",
  "needs-client-info": "Needs client information",
  "supplier-confirmed": "Supplier confirmed",
  "not-fraud": "Not fraud",
  other: "Other",
};

type WorkbenchTab = "review" | "source" | "fraud" | "audit";

const FACT_LABEL: Record<string, string> = {
  stated_gst: "Stated GST",
  computed_gst: "Computed GST",
  ex_gst: "Ex-GST",
  total: "Total",
  amount: "Amount",
  diff: "GST difference",
  sum_diff: "Ex-GST + GST vs total",
  gst: "GST",
  prior_number: "Earlier invoice",
  prior_date: "Earlier date",
  supplier_abn: "Supplier ABN",
  abn: "ABN",
  missing: "Missing",
  allowed_tax_codes: "Allowed tax codes",
  code: "Account",
  gated: "Gated",
  active: "ABN active",
  gst_registered: "GST registered",
  as_at: "As at",
  basis: "Basis",
  tax_code: "Tax code",
  gst_effective_to: "GST registration ended",
  buyer_name_or_abn: "Buyer",
  threshold_applies: "Threshold applies",
  phrase: "Phrase on the invoice",
  invoice_bsb_token: "BSB token on this bill",
  master_bsb_token: "BSB token on the supplier master",
  history_bsb_token: "BSB token on an earlier bill",
  invoice_account_token: "Account token on this bill",
  master_account_token: "Account token on the supplier master",
  history_account_token: "Account token on an earlier bill",
  compared: "Compared as",
  earlier_invoice: "Earlier invoice",
  matched_supplier: "Similar supplier",
  matched_abn: "Their ABN",
  invoice_name: "Name on the invoice",
  lookup_name: "ABN Lookup name",
  reason: "Why",
  this_invoice: "This invoice",
  other_supplier: "Other supplier",
  other_abn: "Other ABN",
  earlier_date: "Earlier date",
  threshold: "Approval threshold",
  this_amount: "This total",
  other_invoices: "Other invoices",
  other_amounts: "Other totals",
  combined_amount: "Combined total",
  typical_amount: "Usual total",
  ratio: "Times the usual amount",
  issue_date: "Invoice date",
  as_of: "Checked as at",
  weekday_history: "Weekday bills on file",
};

const EVENT_LABEL: Record<string, string> = {
  ingest_extract_checks: "Ingested, extracted, and checked",
  recode: "Recoded and re-checked",
  review_decision: "Review decision recorded",
  stage_draft_bill: "Draft bill staged",
  approve_rejected: "Approval refused",
  fraud_override: "Fraud override recorded",
  derivation_attested: "Checked derivations recorded",
  playbook_step: "Playbook step recorded",
  playbook_complete: "Playbook working paper complete",
};

const MONTHS = [
  "january",
  "february",
  "march",
  "april",
  "may",
  "june",
  "july",
  "august",
  "september",
  "october",
  "november",
  "december",
];

const MONEY_KEYS = new Set([
  "stated_gst",
  "computed_gst",
  "ex_gst",
  "total",
  "amount",
  "diff",
  "sum_diff",
  "gst",
]);

function failedChecks(item: Item): CheckResult[] {
  return (item.check_results ?? []).filter((c) => c.verdict === "FAIL");
}

function fraudChecks(item: Item): CheckResult[] {
  return (item.check_results ?? []).filter(
    (c) => c.check_id.startsWith("CHK-FRAUD-") && (c.verdict === "FAIL" || c.verdict === "WARN"),
  );
}

function fraudBlocks(item: Item): boolean {
  return fraudChecks(item).some((c) => c.verdict === "FAIL");
}

function canOverrideFraud(item: Item): boolean {
  const blocking = failedChecks(item);
  return item.status === "blocked" && blocking.length > 0 && blocking.every((c) => c.check_id.startsWith("CHK-FRAUD-"));
}

function isClean(item: Item): boolean {
  return item.status === "pending_review" && failedChecks(item).length === 0;
}

function isStaged(status: string): boolean {
  return status === "staged" || status === "approved";
}

function checkLabel(id: string): string {
  return CHECK_LABEL[id] ?? id;
}

function aud(raw: unknown): string {
  if (raw == null || raw === "") return "—";
  const n = Number(String(raw).replace(/[^0-9.-]/g, ""));
  if (!Number.isFinite(n)) return String(raw);
  return new Intl.NumberFormat("en-AU", { style: "currency", currency: "AUD" }).format(n);
}

function digits(raw: string | undefined): string {
  return (raw ?? "").replace(/\D/g, "");
}

function formatABN(raw: string | undefined): string {
  const d = digits(raw);
  if (d.length !== 11) return raw?.trim() || "—";
  return `${d.slice(0, 2)} ${d.slice(2, 5)} ${d.slice(5, 8)} ${d.slice(8)}`;
}

function auDate(iso: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(iso.trim());
  if (!m) return iso;
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])));
  return new Intl.DateTimeFormat("en-AU", {
    day: "numeric",
    month: "short",
    year: "numeric",
    timeZone: "UTC",
  }).format(d);
}

function auDateTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return new Intl.DateTimeFormat("en-AU", {
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "numeric",
    minute: "2-digit",
    timeZone: "Australia/Sydney",
    timeZoneName: "short",
  }).format(d);
}

function toISO(value: string): string {
  const iso = /^(\d{4})-(\d{2})-(\d{2})/.exec(value.trim());
  if (iso) return `${iso[1]}-${iso[2]}-${iso[3]}`;
  const long = /^(\d{1,2}) ([A-Za-z]+) (\d{4})$/.exec(value.trim());
  if (!long) return value.trim();
  const month = MONTHS.indexOf(long[2].toLowerCase());
  if (month < 0) return value.trim();
  return `${long[3]}-${String(month + 1).padStart(2, "0")}-${String(Number(long[1])).padStart(2, "0")}`;
}

function sourceFacts(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const cut = line.indexOf(":");
    if (cut < 0) continue;
    const key = line.slice(0, cut).trim().toLowerCase();
    const value = line.slice(cut + 1).trim();
    if (key) out[key] = value;
  }
  return out;
}

function pick(facts: Record<string, string>, keys: string[]): string | undefined {
  for (const key of keys) {
    const value = facts[key];
    if (value != null && value !== "") return value;
  }
  return undefined;
}

function sameText(value: string, doc: string): boolean {
  return value.trim().toLowerCase() === doc.trim().toLowerCase();
}

function sameABN(value: string, doc: string): boolean {
  return digits(value) === digits(doc);
}

function sameDate(value: string, doc: string): boolean {
  return toISO(value) === toISO(doc);
}

function sameMoney(value: string, doc: string): boolean {
  const a = Number(value.replace(/[^0-9.-]/g, ""));
  const b = Number(doc.replace(/[^0-9.-]/g, ""));
  if (!Number.isFinite(a) || !Number.isFinite(b)) return value.trim() === doc.trim();
  return Math.abs(a - b) < 0.001;
}

const MONEY_INPUTS = new Set([
  "ex_gst",
  "total",
  "computed_gst",
  "amount",
  "typical_amount",
  "threshold",
  "band_low",
  "combined_amount",
  "floor",
  "step",
  "remainder",
]);

const INPUT_LABEL: Record<string, string> = {
  ex_gst: "Ex-GST",
  total: "Total",
  tax_code: "Tax code",
  computed_gst: "Computed GST",
  amount: "Amount",
  typical_amount: "Usual amount",
  high: "High",
  low: "Low",
  threshold: "Threshold",
  band_low: "Band from",
  combined_amount: "Combined",
  other_invoices: "Other invoices",
  floor: "Floor",
  step: "Step",
  remainder: "Remainder",
  buyer_identity: "Buyer",
};

function formatDerivation(value: string, unit: DerivationUnit): string {
  if (value === "") return "—";
  switch (unit) {
    case "money":
      return aud(value);
    case "ratio":
      return `${value}×`;
    default: {
      const neverUnit: never = unit;
      return neverUnit;
    }
  }
}

function formatInput(input: DerivationInput): string {
  if (input.value === "unavailable" || input.value === "present" || input.value === "missing") {
    return input.value;
  }
  if (MONEY_INPUTS.has(input.name)) return aud(input.value);
  return input.value;
}

function formatFact(key: string, value: unknown): string {
  if (Array.isArray(value)) return value.map((part) => String(part)).join(", ");
  if (typeof value === "boolean") return value ? "yes" : "no";
  const text = value == null ? "" : String(value);
  if (MONEY_KEYS.has(key)) return aud(text);
  if (/^\d{4}-\d{2}-\d{2}/.test(text)) return auDate(text);
  if (key.includes("abn") && digits(text).length === 11) return formatABN(text);
  return text;
}

function baseName(ref: string | undefined): string {
  if (!ref) return "";
  const parts = ref.split(/[/\\]/);
  return parts[parts.length - 1] ?? ref;
}

function decisionLabel(kind: DecisionKind): string {
  switch (kind) {
    case "reject":
      return "Rejected";
    case "defer":
      return "Deferred";
    case "query":
      return "Flagged for client";
    default: {
      const neverKind: never = kind;
      return neverKind;
    }
  }
}

function statusFor(kind: DecisionKind): string {
  switch (kind) {
    case "reject":
      return "rejected";
    case "defer":
      return "deferred";
    case "query":
      return "awaiting_client";
    default: {
      const neverKind: never = kind;
      return neverKind;
    }
  }
}

function statusTone(status: string): string {
  switch (status) {
    case "pending_review":
      return "attention";
    case "blocked":
      return "blocked";
    case "staged":
    case "approved":
      return "staged";
    case "rejected":
      return "blocked";
    case "deferred":
    case "awaiting_client":
      return "info";
    default:
      return "draft";
  }
}

function matchesSearch(item: Item, query: string, clientName: string): boolean {
  if (!query) return true;
  const hay = [
    item.extraction.supplier_name,
    item.extraction.invoice_number,
    item.extraction.supplier_abn,
    item.extraction.description,
    clientName,
    item.id,
  ]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
  return hay.includes(query);
}

function draftFrom(extraction: Extraction): Draft {
  return {
    supplier_name: extraction.supplier_name ?? "",
    supplier_abn: extraction.supplier_abn ?? "",
    invoice_number: extraction.invoice_number ?? "",
    issue_date: extraction.issue_date ?? "",
    description: extraction.description ?? "",
    line_amount_ex_gst: extraction.line_amount_ex_gst ?? "",
    gst_amount: extraction.gst_amount ?? "",
    total_inc_gst: extraction.total_inc_gst ?? "",
    buyer_name: extraction.buyer_name ?? "",
    buyer_abn: extraction.buyer_abn ?? "",
    account_code: extraction.account_code ?? "",
    tax_code: extraction.tax_code ?? "GST",
  };
}

function typingTarget(target: EventTarget | null): boolean {
  return (
    target instanceof HTMLInputElement ||
    target instanceof HTMLTextAreaElement ||
    target instanceof HTMLSelectElement ||
    (target instanceof HTMLElement && target.isContentEditable)
  );
}

function Fact(props: {
  label: string;
  display: string;
  raw: string;
  doc?: string;
  same: (value: string, doc: string) => boolean;
}) {
  const mismatch = props.doc != null && props.doc !== "" && !props.same(props.raw, props.doc);
  return (
    <>
      <dt>{props.label}</dt>
      <dd className={mismatch ? "mismatch" : undefined}>
        {props.display || "—"}
        {mismatch ? <div className="doc">Document says {props.doc}</div> : null}
      </dd>
    </>
  );
}

export default function ReviewPage() {
  const [items, setItems] = useState<Item[]>([]);
  const [clients, setClients] = useState<Client[]>([]);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [provenance, setProvenance] = useState<Provenance[]>([]);
  const [derivations, setDerivations] = useState<DerivationView | null>(null);
  const [preview, setPreview] = useState<DerivationView | null>(null);
  const [clientFilter, setClientFilter] = useState("all");
  const [statusFilter, setStatusFilter] = useState("all");
  const [search, setSearch] = useState("");
  const [tab, setTab] = useState<WorkbenchTab>("review");
  const [selectedID, setSelectedID] = useState<string | null>(null);
  const [checked, setChecked] = useState<Record<string, boolean>>({});
  const [attest, setAttest] = useState(false);
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState<Draft>(draftFrom({}));
  const [reason, setReason] = useState("other");
  const [note, setNote] = useState("");
  const [reviewer, setReviewer] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [status, setStatus] = useState("");
  const [now, setNow] = useState(() => Date.now());
  const openedAt = useRef<number>(Date.now());
  const accountRef = useRef<HTMLSelectElement>(null);

  const load = useCallback(async () => {
    try {
      const [itemRes, clientRes] = await Promise.all([
        fetch(`${API}/api/items`, { headers: apiHeaders(false) }),
        fetch(`${API}/api/clients`, { headers: apiHeaders(false) }),
      ]);
      if (!itemRes.ok) throw new Error(`API ${itemRes.status}`);
      const data = (await itemRes.json()) as Item[];
      data.sort((a, b) => {
        const af = failedChecks(a).length ? 0 : 1;
        const bf = failedChecks(b).length ? 0 : 1;
        if (af !== bf) return af - bf;
        return (a.extraction.issue_date ?? "").localeCompare(b.extraction.issue_date ?? "");
      });
      setItems(data);
      if (clientRes.ok) {
        setClients((await clientRes.json()) as Client[]);
      }
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, []);

  const clientName = useCallback(
    (id: string) => clients.find((c) => c.id === id)?.name || "Unknown client",
    [clients],
  );

  const scoped = useMemo(() => {
    const query = search.trim().toLowerCase();
    return items.filter((it) => {
      if (clientFilter !== "all" && it.client_id !== clientFilter) return false;
      return matchesSearch(it, query, clientName(it.client_id));
    });
  }, [items, clientFilter, search, clientName]);

  const visible = useMemo(
    () =>
      scoped.filter((it) => {
        if (statusFilter !== "all" && it.status !== statusFilter) return false;
        return true;
      }),
    [scoped, statusFilter],
  );

  const kpi = useMemo(
    () => ({
      needs: scoped.filter((it) => it.status === "pending_review").length,
      blocked: scoped.filter((it) => it.status === "blocked").length,
      staged: scoped.filter((it) => isStaged(it.status)).length,
      total: scoped.length,
    }),
    [scoped],
  );

  const current = visible.find((it) => it.id === selectedID) ?? visible[0];
  const cleanInView = visible.filter(isClean);

  useEffect(() => {
    openedAt.current = Date.now();
    setTab(current && fraudChecks(current).length > 0 ? "fraud" : "review");
  }, [current?.id]);

  useEffect(() => {
    const row = document.querySelector('.list li[aria-selected="true"]');
    row?.scrollIntoView({ block: "nearest" });
  }, [current?.id]);

  useEffect(() => {
    if (!current) return;
    setDraft(draftFrom(current.extraction));
    setEditing(false);
    const itemID = current.id;
    const clientID = current.client_id;
    void fetch(`${API}/api/provenance?item_id=${encodeURIComponent(itemID)}`, { headers: apiHeaders(false) })
      .then((res) => (res.ok ? res.json() : []))
      .then((rows: Provenance[]) => setProvenance(rows))
      .catch(() => setProvenance([]));
    void fetch(`${API}/api/accounts?client_id=${encodeURIComponent(clientID)}`, { headers: apiHeaders(false) })
      .then((res) => (res.ok ? res.json() : []))
      .then((rows: Account[]) => setAccounts(rows))
      .catch(() => setAccounts([]));
    let cancelled = false;
    void fetch(`${API}/api/items/${encodeURIComponent(itemID)}/derivations`, { headers: apiHeaders(false) })
      .then((res) => (res.ok ? res.json() : null))
      .then((view: DerivationView | null) => {
        if (!cancelled) setDerivations(view);
      })
      .catch(() => {
        if (!cancelled) setDerivations(null);
      });
    return () => {
      cancelled = true;
    };
  }, [current?.id, current?.client_id, current?.status, current?.extraction.gst_amount, current?.extraction.total_inc_gst, current?.extraction.line_amount_ex_gst, current?.extraction.tax_code]);

  useEffect(() => {
    if (!editing || !current) {
      setPreview(null);
      return;
    }
    const itemID = current.id;
    let cancelled = false;
    const handle = window.setTimeout(() => {
      void fetch(`${API}/api/items/${encodeURIComponent(itemID)}/derivations`, {
        method: "POST",
        headers: apiHeaders(true),
        body: JSON.stringify({
          line_amount_ex_gst: draft.line_amount_ex_gst,
          gst_amount: draft.gst_amount,
          total_inc_gst: draft.total_inc_gst,
          tax_code: draft.tax_code,
        }),
      })
        .then((res) => (res.ok ? res.json() : null))
        .then((view: DerivationView | null) => {
          if (!cancelled && view) setPreview(view);
        })
        .catch(() => undefined);
    }, 200);
    return () => {
      cancelled = true;
      window.clearTimeout(handle);
    };
  }, [editing, current, draft.line_amount_ex_gst, draft.gst_amount, draft.total_inc_gst, draft.tax_code]);

  useEffect(() => {
    if (editing) accountRef.current?.focus();
  }, [editing]);

  const selectedIds = useMemo(
    () => Object.entries(checked).filter(([, on]) => on).map(([id]) => id),
    [checked],
  );

  const selectedClient = useMemo(() => {
    const id = selectedIds[0];
    return items.find((it) => it.id === id)?.client_id;
  }, [selectedIds, items]);

  const recordTiming = useCallback(async (item: Item) => {
    const seconds = (Date.now() - openedAt.current) / 1000;
    await fetch(`${API}/api/items/${item.id}/timing`, {
      method: "POST",
      headers: apiHeaders(true),
      body: JSON.stringify({ seconds, reviewer_id: reviewer || "operator" }),
    });
  }, [reviewer]);

  const approve = useCallback(async () => {
    if (!attest) {
      setError("Tick the attestation before approving. You are confirming you reviewed the invoice on screen.");
      return;
    }
    if (selectedIds.length === 0 || !selectedClient) {
      setError("Select at least one pending invoice for a single client.");
      return;
    }
    if (current) await recordTiming(current);
    const ids = selectedIds.slice();
    const res = await fetch(`${API}/api/approve`, {
      method: "POST",
      headers: apiHeaders(true),
      body: JSON.stringify({
        client_id: selectedClient,
        item_ids: ids,
        approver_id: reviewer || "operator",
        note: note || "batch approve from console",
        attest: true,
      }),
    });
    if (!res.ok) {
      setError((await res.text()).trim());
      return;
    }
    setStatus(`Staged ${ids.length} draft bill${ids.length === 1 ? "" : "s"}. Nothing was paid.`);
    setChecked({});
    setAttest(false);
    setError(null);
    setStatusFilter("staged");
    setSelectedID(ids[0] ?? null);
    await load();
  }, [attest, selectedIds, selectedClient, current, recordTiming, reviewer, note, load]);

  const toggleChecked = useCallback((item: Item, on: boolean) => {
    if (item.status !== "pending_review") return;
    if (!on) {
      setChecked((prev) => ({ ...prev, [item.id]: false }));
      return;
    }
    setChecked((prev) => {
      const active = Object.entries(prev).filter(([, v]) => v).map(([id]) => id);
      const other = items.find((it) => active.includes(it.id) && it.client_id !== item.client_id);
      if (other) {
        setError("Select items for one client at a time.");
        return prev;
      }
      setError(null);
      return { ...prev, [item.id]: true };
    });
  }, [items]);

  const selectAllClean = useCallback(() => {
    if (cleanInView.length === 0) {
      setError("No clean items in this view.");
      return;
    }
    const clientID = cleanInView[0].client_id;
    if (cleanInView.some((it) => it.client_id !== clientID)) {
      setError("Choose one client before selecting all clean items.");
      return;
    }
    const next: Record<string, boolean> = {};
    for (const it of cleanInView) next[it.id] = true;
    setChecked(next);
    setError(null);
    setStatus(`Selected ${cleanInView.length} clean item${cleanInView.length === 1 ? "" : "s"} for ${clientName(clientID)}.`);
  }, [cleanInView, clientName]);

  const applyPatch = useCallback(async (body: Draft & { reason: string; reviewer_id: string }, okMessage: string) => {
    if (!current) return;
    const res = await fetch(`${API}/api/items/${current.id}`, {
      method: "PATCH",
      headers: apiHeaders(true),
      body: JSON.stringify(body),
    });
    if (!res.ok) {
      setError((await res.text()).trim());
      return;
    }
    const saved = (await res.json()) as Item;
    setStatus(saved.status === "pending_review" ? okMessage : "Re-checked. Still blocked — read the failed check.");
    setEditing(false);
    setError(null);
    setSelectedID(saved.id);
    setStatusFilter(saved.status);
    await load();
  }, [current, load]);

  const saveRecode = useCallback(async () => {
    await applyPatch(
      { ...draft, reason, reviewer_id: reviewer || "operator" },
      "Saved. Re-check passed and the bill is ready to approve.",
    );
  }, [applyPatch, draft, reason, reviewer]);

  const recheck = useCallback(async () => {
    if (!current) return;
    await applyPatch(
      { ...draftFrom(current.extraction), reason: reason || "other", reviewer_id: reviewer || "operator" },
      "Re-check passed. Ready to approve.",
    );
  }, [applyPatch, current, reason, reviewer]);

  const overrideFraud = useCallback(async () => {
    if (!current) return;
    if (!attest) {
      setError("Tick the attestation before overriding a fraud flag.");
      return;
    }
    if (!reason.trim()) {
      setError("A reason is required to override a fraud flag.");
      return;
    }
    await recordTiming(current);
    const res = await fetch(`${API}/api/items/${current.id}/fraud-override`, {
      method: "POST",
      headers: apiHeaders(true),
      body: JSON.stringify({
        reason,
        note,
        attest: true,
        reviewer_id: reviewer || "operator",
      }),
    });
    if (!res.ok) {
      setError((await res.text()).trim());
      return;
    }
    setStatus("Override recorded. A draft bill was staged. Nothing was paid.");
    setAttest(false);
    setError(null);
    setStatusFilter("staged");
    await load();
  }, [current, attest, reason, note, reviewer, recordTiming, load]);

  const decide = useCallback(async (kind: DecisionKind) => {
    if (!current) return;
    if (isStaged(current.status)) {
      setError("A staged draft stays a draft. This demo cannot pay or finalise it.");
      return;
    }
    await recordTiming(current);
    const res = await fetch(`${API}/api/items/${current.id}/decision`, {
      method: "POST",
      headers: apiHeaders(true),
      body: JSON.stringify({
        decision: kind,
        reason,
        note,
        reviewer_id: reviewer || "operator",
      }),
    });
    if (!res.ok) {
      setError((await res.text()).trim());
      return;
    }
    const saved = (await res.json()) as Item;
    setStatus(`${decisionLabel(kind)} ${saved.extraction.invoice_number || saved.extraction.supplier_name || ""}`.trim());
    setError(null);
    setSelectedID(saved.id);
    setStatusFilter(statusFor(kind));
    await load();
  }, [current, reason, note, reviewer, recordTiming, load]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (typingTarget(e.target)) return;
      const index = current ? visible.findIndex((it) => it.id === current.id) : 0;
      if (e.key === "j") {
        const next = visible[Math.min(index + 1, Math.max(visible.length - 1, 0))];
        if (next) setSelectedID(next.id);
      } else if (e.key === "k") {
        const next = visible[Math.max(index - 1, 0)];
        if (next) setSelectedID(next.id);
      } else if ((e.key === "x" || e.key === " ") && current) {
        e.preventDefault();
        toggleChecked(current, !checked[current.id]);
      } else if (e.key === "e" && current && !isStaged(current.status)) {
        setEditing(true);
        setTab("source");
      } else if (e.key === "r" && current) {
        void decide("reject");
      } else if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        void approve();
      } else if (e.key === "Escape") {
        setChecked({});
        setAttest(false);
        setEditing(false);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [visible, current, checked, toggleChecked, decide, approve]);

  const doc = sourceFacts(current?.source_text ?? "");
  const accountName =
    accounts.find((a) => a.code === current?.extraction.account_code)?.name ?? "";
  const taxOptions = ["GST", "FRE", "BAS Excluded"];
  if (draft.tax_code && !taxOptions.includes(draft.tax_code)) taxOptions.push(draft.tax_code);
  const shown = editing && preview ? preview : derivations;
  const gstLine = shown?.lines.find((line) => line.id === "gst");
  const buyerLine = shown?.lines.find((line) => line.id === "buyer_threshold");
  const openSeconds = current ? Math.max(0, (now - openedAt.current) / 1000) : 0;
  const clientRecord = clients.find((c) => c.id === current?.client_id);
  const buyerOffClient = Boolean(
    current &&
      clientRecord?.abn &&
      digits(current.extraction.buyer_abn).length === 11 &&
      digits(current.extraction.buyer_abn) !== digits(clientRecord.abn),
  );
  const approveBlockedReason = !attest
    ? "Tick the attestation before approving. You are confirming you reviewed the invoice on screen."
    : selectedIds.length === 0
      ? "Select at least one pending invoice for a single client."
      : current && fraudBlocks(current) && selectedIds.includes(current.id)
        ? "A blocking fraud flag cannot be batch-approved. Use Fraud & Risk to record an override."
        : "";

  return (
    <div>
      <div className="page-head">
        <div>
          <h1>Invoice Queue & Review Workbench</h1>
          <p>Work one client at a time. Approval stages a Xero draft bill. Nothing is paid or lodged.</p>
        </div>
      </div>
      <div className="kpi-bar" data-testid="kpi-bar">
        <button type="button" className="kpi needs" aria-pressed={statusFilter === "pending_review"} onClick={() => setStatusFilter("pending_review")}>
          <span className="kpi-label">Needs Review</span>
          <span className="kpi-value">{kpi.needs}</span>
        </button>
        <button type="button" className="kpi blocked" aria-pressed={statusFilter === "blocked"} onClick={() => setStatusFilter("blocked")}>
          <span className="kpi-label">Blocked / Fraud</span>
          <span className="kpi-value">{kpi.blocked}</span>
        </button>
        <button type="button" className="kpi staged" aria-pressed={statusFilter === "staged"} onClick={() => setStatusFilter("staged")}>
          <span className="kpi-label">Staged Drafts</span>
          <span className="kpi-value">{kpi.staged}</span>
        </button>
        <button type="button" className="kpi" aria-pressed={statusFilter === "all"} onClick={() => setStatusFilter("all")}>
          <span className="kpi-label">Total Queue</span>
          <span className="kpi-value">{kpi.total}</span>
        </button>
      </div>
      <div className="toolbar">
        <label>
          Client
          <select
            data-testid="client-filter"
            value={clientFilter}
            onChange={(e) => {
              setClientFilter(e.target.value);
              setChecked({});
            }}
          >
            <option value="all">All clients</option>
            {clients.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          Status
          <select
            data-testid="status-filter"
            value={statusFilter}
            onChange={(e) => setStatusFilter(e.target.value)}
          >
            {STATUSES.map((s) => (
              <option key={s} value={s}>
                {STATUS_LABEL[s] ?? s}
              </option>
            ))}
          </select>
        </label>
        <label className="grow">
          Search
          <input
            data-testid="queue-search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Supplier, invoice number, or ABN"
          />
        </label>
        <button type="button" data-testid="select-all-clean" onClick={selectAllClean}>
          Select all clean ({cleanInView.length})
        </button>
      </div>
    <div className="layout">
      <section className="panel">
        <h2>Review queue ({visible.length})</h2>
        {error && items.length > 0 && (
          <div className="banner" role="alert" data-testid="action-error">
            {error}
          </div>
        )}
        {items.length === 0 && (
          <div className="empty" data-testid="empty-hint">
            {error ? (
              <>
                Cannot reach the API ({error}). Start it with <code>make demo</code>, then the
                console on port 3000.
              </>
            ) : (
              <>
                No items in this API yet. Start it with <code>make demo</code> so the synthetic
                invoices load into the queue. If the API is already running, load them with{" "}
                <code>go run ./cmd/factory load -dir fixtures/invoices</code>.
              </>
            )}
          </div>
        )}
        {!error && items.length > 0 && visible.length === 0 && (
          <div className="empty">No items match this client, status, and search.</div>
        )}
        <ul className="list" role="listbox" aria-label="Review items">
          {visible.map((it) => {
            const failed = failedChecks(it);
            const selectable = it.status === "pending_review";
            return (
              <li
                key={it.id}
                role="option"
                aria-selected={it.id === current?.id}
                onClick={() => setSelectedID(it.id)}
              >
                <div className="row-title">
                  <input
                    type="checkbox"
                    checked={!!checked[it.id]}
                    disabled={!selectable}
                    onChange={(e) => toggleChecked(it, e.target.checked)}
                    onClick={(e) => e.stopPropagation()}
                    aria-label={`Select ${it.extraction.supplier_name || it.id}`}
                  />
                  <strong>{it.extraction.supplier_name || it.id}</strong>
                </div>
                <div className="meta">
                  <span className="client-chip">{clientName(it.client_id)}</span>
                  {" · "}
                  <span className="invoice-no">{it.extraction.invoice_number || "—"}</span>
                  {" · "}
                  <span className="date">{it.extraction.issue_date ? auDate(it.extraction.issue_date) : "—"}</span>
                </div>
                <div className="queue-amounts">
                  <span className="money">{aud(it.extraction.total_inc_gst)}</span>
                  <span className="money">GST {aud(it.extraction.gst_amount)}</span>
                </div>
                <div className="meta">
                  <span className={`badge ${failed.length ? "fail" : "pass"}`}>
                    {failed.length ? failed.map((c) => checkLabel(c.check_id)).join(", ") : "Ready"}
                  </span>
                  {fraudBlocks(it) && (
                    <span className="badge fraud" data-testid="fraud-badge">
                      Fraud
                    </span>
                  )}
                  {!fraudBlocks(it) && fraudChecks(it).length > 0 && (
                    <span className="badge warn" data-testid="fraud-badge">
                      Fraud warning
                    </span>
                  )}
                  <span className={`badge ${statusTone(it.status)}`}>{STATUS_LABEL[it.status] ?? it.status}</span>
                </div>
              </li>
            );
          })}
        </ul>
      </section>

      <section className="panel detail-panel">
        <h2>Review workbench</h2>
        {!current ? (
          <div className="empty">{visible.length === 0 ? "Nothing in this view." : "Select an item"}</div>
        ) : (
          <div className="detail">
            <div className="workbench-head">
              <div className="workbench-title">
                <div>
                  <h2>{current.extraction.supplier_name || current.id}</h2>
                  <div className="meta">
                    <span className="client-chip">{clientName(current.client_id)}</span>
                    {clientRecord?.abn ? (
                      <>
                        {" · "}
                        <span className="abn">ABN {formatABN(clientRecord.abn)}</span>
                      </>
                    ) : null}
                    {" · "}
                    <span className="invoice-no">{current.extraction.invoice_number || "—"}</span>
                    {" · "}
                    <span className={`badge ${statusTone(current.status)}`}>{STATUS_LABEL[current.status] ?? current.status}</span>
                  </div>
                </div>
                <span className="timing">
                  open {openSeconds.toFixed(0)}s
                  {current.review_seconds ? ` · last review ${current.review_seconds.toFixed(1)}s` : ""}
                </span>
              </div>
              <div className="actions">
                <label className="attest">
                  <input
                    type="checkbox"
                    checked={attest}
                    onChange={(e) => setAttest(e.target.checked)}
                  />
                  I attest I reviewed the invoice on screen
                </label>
                <label>
                  Reviewer
                  <input
                    data-testid="reviewer"
                    value={reviewer}
                    placeholder="Your name"
                    onChange={(e) => setReviewer(e.target.value)}
                  />
                </label>
                <button
                  className="primary"
                  data-testid="batch-approve"
                  disabled={!attest || selectedIds.length === 0}
                  onClick={() => void approve()}
                >
                  Batch approve ({selectedIds.length})
                </button>
                <button type="button" onClick={() => void load()}>
                  Refresh
                </button>
                {status && <span className="timing">{status}</span>}
              </div>
              {approveBlockedReason && (
                <div className="disabled-reason">{approveBlockedReason}</div>
              )}
              <div className="actions">
                <label>
                  Reason
                  <select value={reason} onChange={(e) => setReason(e.target.value)}>
                    {REASONS.map((r) => (
                      <option key={r} value={r}>
                        {REASON_LABEL[r] ?? r}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="grow">
                  Note
                  <input
                    data-testid="review-note"
                    value={note}
                    onChange={(e) => setNote(e.target.value)}
                    placeholder="Why this decision"
                  />
                </label>
                <button type="button" className="danger" data-testid="reject" disabled={isStaged(current.status)} onClick={() => void decide("reject")}>
                  Reject
                </button>
                <button type="button" data-testid="defer" disabled={isStaged(current.status)} onClick={() => void decide("defer")}>
                  Defer
                </button>
                <button type="button" data-testid="query" disabled={isStaged(current.status)} onClick={() => void decide("query")}>
                  Query client
                </button>
              </div>
            </div>

            <div className="tabs" role="tablist" aria-label="Review sections">
              {(
                [
                  ["review", "Review & GST"],
                  ["source", "Source Invoice"],
                  ["fraud", "Fraud & Risk"],
                  ["audit", "Audit Trail"],
                ] as const
              ).map(([id, label]) => (
                <button
                  key={id}
                  type="button"
                  role="tab"
                  data-testid={`tab-${id}`}
                  aria-selected={tab === id}
                  onClick={() => setTab(id)}
                >
                  {label}
                </button>
              ))}
            </div>

            {(current.decision_reason || current.decision_note) && (
              <div className="meta">
                {current.decision_reason}
                {current.decision_note ? ` · ${current.decision_note}` : ""}
              </div>
            )}
            {buyerLine && !buyerLine.match && (
              <div className="warn" data-testid="buyer-warning">
                Total is {formatDerivation(buyerLine.stated, "money")} against the{" "}
                {formatDerivation(buyerLine.computed, "money")} buyer threshold, and the buyer name or ABN is missing.
              </div>
            )}
            {buyerOffClient && (
              <div className="warn" data-testid="buyer-warning">
                Buyer ABN does not match {clientName(current.client_id)}.
              </div>
            )}

            {tab === "review" && (
              <>
                <div data-testid="check-fail">
                  {failedChecks(current).filter((c) => !c.check_id.startsWith("CHK-FRAUD-")).length === 0 ? (
                    <div className="meta">
                      {fraudBlocks(current) ? "Other checks did not block." : "No blocking checks."}
                    </div>
                  ) : (
                    failedChecks(current)
                      .filter((c) => !c.check_id.startsWith("CHK-FRAUD-"))
                      .map((c) => (
                      <div key={c.check_id} className="check bad">
                        <div className="title">{checkLabel(c.check_id)}</div>
                        <div className="rule-id">{c.check_id}</div>
                        {c.detail && <div>{c.detail}</div>}
                        <dl className="facts">
                          {Object.entries(c.computed ?? {}).map(([key, value]) => (
                            <FragmentRow key={`c-${key}`} k={key} value={value} />
                          ))}
                          {Object.entries(c.expected ?? {}).map(([key, value]) => (
                            <FragmentRow key={`e-${key}`} k={key} value={value} expected />
                          ))}
                        </dl>
                      </div>
                    ))
                  )}
                  <details className="passes">
                    <summary>
                      {(current.check_results ?? []).filter((c) => c.verdict === "pass").length} checks passed
                    </summary>
                    <ul>
                      {(current.check_results ?? [])
                        .filter((c) => c.verdict === "pass")
                        .map((c) => (
                          <li key={c.check_id}>
                            {checkLabel(c.check_id)} <span className="rule-id">{c.check_id}</span>
                          </li>
                        ))}
                    </ul>
                  </details>
                </div>

                <DerivationPanel
                  view={shown}
                  invoice={current.extraction.invoice_number || ""}
                  supplier={current.extraction.supplier_name || ""}
                />

                <div data-testid="staged-bill">
                  <strong>Staged bill</strong>
                  {current.staged_bill ? (
                    <div className="draft-note">
                      <div>Draft only. This demo cannot lodge, pay, or finalise a bill.</div>
                      <dl className="facts">
                        <dt>Status</dt>
                        <dd>{current.staged_bill.status || "DRAFT"}</dd>
                        <dt>Ledger id</dt>
                        <dd className="hash">{current.staged_ledger_id}</dd>
                        <dt>Contact</dt>
                        <dd>{current.staged_bill.contact_name}</dd>
                        <dt>Invoice</dt>
                        <dd className="invoice-no">{current.staged_bill.invoice_number}</dd>
                        <dt>Date</dt>
                        <dd className="date">{current.staged_bill.date ? auDate(current.staged_bill.date) : "—"}</dd>
                        <dt>Ex-GST</dt>
                        <dd className="money">{aud(current.staged_bill.line_amount)}</dd>
                        <dt>GST</dt>
                        <dd className="money">{aud(current.staged_bill.gst_amount)}</dd>
                        <dt>Total</dt>
                        <dd className="money">{aud(current.staged_bill.total)}</dd>
                        <dt>Account</dt>
                        <dd>
                          {current.staged_bill.account_code} · {current.staged_bill.tax_type}
                        </dd>
                      </dl>
                    </div>
                  ) : (
                    <div className="meta">Not staged. Approval creates a draft bill only.</div>
                  )}
                </div>
              </>
            )}

            {tab === "source" && (
              <div className="compare" data-testid="extraction-panel">
                <div>
                  <div className="actions">
                    <strong>Extracted fields</strong>
                    {!editing && !isStaged(current.status) && (
                      <button type="button" data-testid="edit" onClick={() => setEditing(true)}>
                        Edit / recode
                      </button>
                    )}
                    {!editing && !isStaged(current.status) && current.status !== "pending_review" && (
                      <button type="button" data-testid="recheck" onClick={() => void recheck()}>
                        Re-check
                      </button>
                    )}
                  </div>
                  {!editing ? (
                    <dl className="facts">
                      <Fact label="Supplier" display={current.extraction.supplier_name || "—"} raw={current.extraction.supplier_name || ""} doc={pick(doc, ["supplier", "supplier_name"])} same={sameText} />
                      <Fact label="ABN" display={formatABN(current.extraction.supplier_abn)} raw={current.extraction.supplier_abn || ""} doc={pick(doc, ["abn", "supplier_abn"])} same={sameABN} />
                      <Fact label="Invoice" display={current.extraction.invoice_number || "—"} raw={current.extraction.invoice_number || ""} doc={pick(doc, ["invoice", "invoice_number"])} same={sameText} />
                      <Fact label="Date" display={current.extraction.issue_date ? auDate(current.extraction.issue_date) : "—"} raw={current.extraction.issue_date || ""} doc={pick(doc, ["date", "issue_date"])} same={sameDate} />
                      <Fact label="Description" display={current.extraction.description || "—"} raw={current.extraction.description || ""} doc={pick(doc, ["description"])} same={sameText} />
                      <Fact label="Ex-GST" display={aud(current.extraction.line_amount_ex_gst)} raw={current.extraction.line_amount_ex_gst || ""} doc={pick(doc, ["ex-gst", "ex_gst", "ex gst"])} same={sameMoney} />
                      <Fact label="GST" display={aud(current.extraction.gst_amount)} raw={current.extraction.gst_amount || ""} doc={pick(doc, ["gst", "gst_amount"])} same={sameMoney} />
                      <Fact label="Total" display={aud(current.extraction.total_inc_gst)} raw={current.extraction.total_inc_gst || ""} doc={pick(doc, ["total", "total_inc_gst"])} same={sameMoney} />
                      <Fact label="Account" display={`${current.extraction.account_code || "—"}${accountName ? ` ${accountName}` : ""}`} raw={current.extraction.account_code || ""} doc={pick(doc, ["account", "account_code"])} same={sameText} />
                      <Fact label="Tax code" display={current.extraction.tax_code || "—"} raw={current.extraction.tax_code || ""} doc={pick(doc, ["tax code", "tax_code"])} same={sameText} />
                      <Fact label="Buyer" display={current.extraction.buyer_name || "—"} raw={current.extraction.buyer_name || ""} doc={pick(doc, ["buyer", "buyer_name"])} same={sameText} />
                      <Fact label="Buyer ABN" display={formatABN(current.extraction.buyer_abn)} raw={current.extraction.buyer_abn || ""} doc={pick(doc, ["buyer abn", "buyer_abn"])} same={sameABN} />
                    </dl>
                  ) : (
                    <div className="edit-grid">
                      {(
                        [
                          ["supplier_name", "Supplier"],
                          ["supplier_abn", "ABN"],
                          ["invoice_number", "Invoice"],
                          ["issue_date", "Date"],
                          ["description", "Description"],
                          ["line_amount_ex_gst", "Ex-GST"],
                          ["gst_amount", "GST"],
                          ["total_inc_gst", "Total"],
                          ["buyer_name", "Buyer"],
                          ["buyer_abn", "Buyer ABN"],
                        ] as const
                      ).map(([key, label]) => (
                        <label key={key}>
                          {label}
                          <input
                            value={draft[key]}
                            onChange={(e) => setDraft((d) => ({ ...d, [key]: e.target.value }))}
                          />
                        </label>
                      ))}
                      <label>
                        Account
                        <select
                          ref={accountRef}
                          data-testid="account-code"
                          value={draft.account_code}
                          onChange={(e) => setDraft((d) => ({ ...d, account_code: e.target.value }))}
                        >
                          {draft.account_code && !accounts.some((a) => a.code === draft.account_code) && (
                            <option value={draft.account_code}>{draft.account_code}</option>
                          )}
                          {accounts.map((a) => (
                            <option key={a.code} value={a.code}>
                              {a.code} {a.name}
                            </option>
                          ))}
                        </select>
                      </label>
                      <label>
                        Tax code
                        <select
                          data-testid="tax-code"
                          value={draft.tax_code}
                          onChange={(e) => setDraft((d) => ({ ...d, tax_code: e.target.value }))}
                        >
                          {taxOptions.map((code) => (
                            <option key={code} value={code}>
                              {code}
                            </option>
                          ))}
                        </select>
                      </label>
                      {gstLine?.computed && (
                        <div className="meta" data-testid="gst-hint">
                          Checks Engine expects GST {formatDerivation(gstLine.computed, "money")}
                          {gstLine.formula === "round(ex_gst / 10, 2)"
                            ? " (10% of ex-GST)"
                            : ` (${gstLine.formula})`}
                          .
                        </div>
                      )}
                      <div className="actions">
                        <button type="button" className="primary" data-testid="save-recheck" onClick={() => void saveRecode()}>
                          Save & re-check
                        </button>
                        <button type="button" onClick={() => setEditing(false)}>
                          Cancel
                        </button>
                      </div>
                    </div>
                  )}
                </div>
                <div>
                  <strong>Source document</strong>
                  <div className="meta">{baseName(current.source_ref)}</div>
                  <pre className="paper" data-testid="source-doc">{current.source_text || "(no text)"}</pre>
                </div>
              </div>
            )}

            {tab === "fraud" && (
              fraudChecks(current).length > 0 ? (
                <div data-testid="fraud-panel">
                  <div className={`callout ${fraudBlocks(current) ? "block" : "warn"}`}>
                    <span className={`badge ${fraudBlocks(current) ? "fraud" : "warn"}`}>
                      {fraudBlocks(current) ? "Fraud" : "Fraud warning"}
                    </span>
                    <p>
                      {fraudBlocks(current)
                        ? "A blocking fraud flag cannot be batch-approved. An override needs a reason and the attestation, and it is written to the audit trail. Overriding stages a draft. It does not pay the supplier."
                        : "These fraud warnings do not block approval. Read the evidence before you include the bill in a batch."}
                    </p>
                  </div>
                  {fraudChecks(current).map((c) => (
                    <div key={c.check_id} className={c.verdict === "FAIL" ? "check bad" : "check warn"}>
                      <div className="title">
                        {checkLabel(c.check_id)}{" "}
                        <span className="meta">{c.severity === "warn" ? "Needs attention" : "Blocks approval"}</span>
                      </div>
                      <div className="rule-id">{c.check_id}</div>
                      {c.detail && <div>{c.detail}</div>}
                      <dl className="facts">
                        {Object.entries(c.computed ?? {}).map(([key, value]) => (
                          <FragmentRow key={`f-${key}`} k={key} value={value} />
                        ))}
                      </dl>
                    </div>
                  ))}
                  {canOverrideFraud(current) && (
                    <div className="actions">
                      <button
                        type="button"
                        className="primary"
                        data-testid="fraud-override"
                        disabled={!attest || !reason.trim()}
                        onClick={() => void overrideFraud()}
                      >
                        Override and approve
                      </button>
                    </div>
                  )}
                </div>
              ) : (
                <div className="empty" data-testid="fraud-panel">No fraud flags on this invoice.</div>
              )
            )}

            {tab === "audit" && (
              <div data-testid="audit-trail">
                <strong>Audit trail</strong>
                {provenance.length === 0 ? (
                  <div className="meta">No provenance recorded for this item.</div>
                ) : (
                  <ol className="trail">
                    {provenance.map((row, idx) => {
                      const event = String(row.record?.event ?? "event");
                      const extra = [
                        row.record?.playbook_version ? `playbook ${row.record.playbook_version}` : "",
                        row.record?.step_id,
                        row.record?.outcome,
                        row.record?.decision,
                        row.record?.reason,
                        row.record?.note,
                        row.record?.status,
                      ]
                        .filter((part) => typeof part === "string" && part !== "")
                        .join(" · ");
                      const derivationHash =
                        typeof row.record?.derivation_sha256 === "string" ? row.record.derivation_sha256 : "";
                      return (
                        <li key={`${row.hash ?? idx}`}>
                          <div>{EVENT_LABEL[event] ?? event}</div>
                          {extra && <div className="meta">{extra}</div>}
                          {derivationHash && (
                            <div className="meta hash" data-testid="derivation-hash">
                              Derivation {derivationHash.slice(0, 12)}
                            </div>
                          )}
                          <div className="meta">
                            <span className="date">{row.created_at ? auDateTime(row.created_at) : ""}</span>
                            {row.hash ? (
                              <>
                                {" · "}
                                <span className="hash">{row.hash.slice(0, 12)}</span>
                              </>
                            ) : null}
                          </div>
                        </li>
                      );
                    })}
                  </ol>
                )}
              </div>
            )}

            <p className="footer-note">
              The queue lives in memory on this API. Restarting <code>make demo</code> reloads the
              sample and drops these decisions. Draft bills are not sent to Xero.
            </p>
          </div>
        )}
      </section>
    </div>
    </div>
  );
}

function DerivationPanel(props: { view: DerivationView | null; invoice: string; supplier: string }) {
  const view = props.view;
  return (
    <div data-testid="derivations">
      <strong>Checked derivations</strong>
      <div className="meta">
        {props.supplier || "Invoice"}
        {props.invoice ? (
          <>
            {" · "}
            <span className="invoice-no">{props.invoice}</span>
          </>
        ) : null}
        {" · "}
        Computed by the API. Approval stores the hash of this table.
      </div>
      {!view ? (
        <div className="meta">Loading the checked figures.</div>
      ) : (
        <>
          <div className="derivations">
            <table>
              <thead>
                <tr>
                  <th>Figure</th>
                  <th>Stated</th>
                  <th>Computed</th>
                  <th>Difference</th>
                  <th>Formula</th>
                  <th>Result</th>
                </tr>
              </thead>
              <tbody>
                {view.lines.map((line) => (
                  <tr
                    key={line.id}
                    className={line.match ? undefined : "mismatch"}
                    data-testid={`derivation-${line.id}`}
                  >
                    <td>{line.label}</td>
                    <td>{formatDerivation(line.stated, line.unit)}</td>
                    <td>{formatDerivation(line.computed, line.unit)}</td>
                    <td>{line.difference === "" ? "—" : formatDerivation(line.difference, line.unit)}</td>
                    <td>
                      <div>{line.formula}</div>
                      <div className="formula">
                        {line.inputs
                          .map((input) => `${INPUT_LABEL[input.name] ?? input.name} ${formatInput(input)}`)
                          .join(" · ")}
                      </div>
                    </td>
                    <td>{line.match ? "Pass" : "Check"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="meta">
            Highlighted rows are the ones to check. On a threshold row, difference is the gap to the threshold.
            {view.sha256 ? (
              <>
                {" "}
                View <span className="hash">{view.sha256.slice(0, 12)}</span>.
              </>
            ) : null}
          </div>
        </>
      )}
    </div>
  );
}

function FragmentRow({ k, value, expected }: { k: string; value: unknown; expected?: boolean }) {
  return (
    <>
      <dt>{expected ? `Expected ${FACT_LABEL[k] ?? k}` : FACT_LABEL[k] ?? k}</dt>
      <dd>{formatFact(k, value)}</dd>
    </>
  );
}
