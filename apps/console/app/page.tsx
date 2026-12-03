"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";

type CheckResult = {
  check_id: string;
  verdict: string;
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

type Client = { id: string; name: string };
type Account = { code: string; name: string; allowed_tax_codes?: string[] };
type Provenance = {
  record?: Record<string, unknown>;
  hash?: string;
  prev_hash?: string;
  created_at?: string;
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

function failedChecks(item: Item): CheckResult[] {
  return (item.check_results ?? []).filter((c) => c.verdict === "FAIL");
}

function isClean(item: Item): boolean {
  return item.status === "pending_review" && failedChecks(item).length === 0;
}

function aud(raw: unknown): string {
  if (raw == null || raw === "") return "—";
  const n = Number(raw);
  if (!Number.isFinite(n)) return String(raw);
  return new Intl.NumberFormat("en-AU", { style: "currency", currency: "AUD" }).format(n);
}

function facts(record: Record<string, unknown> | undefined): string {
  if (!record) return "";
  return Object.entries(record)
    .map(([key, value]) => `${key}: ${typeof value === "string" ? value : JSON.stringify(value)}`)
    .join(" · ");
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

export default function ReviewPage() {
  const [items, setItems] = useState<Item[]>([]);
  const [clients, setClients] = useState<Client[]>([]);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [provenance, setProvenance] = useState<Provenance[]>([]);
  const [clientFilter, setClientFilter] = useState("all");
  const [statusFilter, setStatusFilter] = useState("all");
  const [selected, setSelected] = useState(0);
  const [checked, setChecked] = useState<Record<string, boolean>>({});
  const [attest, setAttest] = useState(false);
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState<Draft>(draftFrom({}));
  const [reason, setReason] = useState("other");
  const [note, setNote] = useState("");
  const [reviewer, setReviewer] = useState("operator");
  const [error, setError] = useState<string | null>(null);
  const [status, setStatus] = useState("");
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
        return a.id.localeCompare(b.id);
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

  const clientName = useCallback(
    (id: string) => clients.find((c) => c.id === id)?.name || "Unknown client",
    [clients],
  );

  const visible = useMemo(
    () =>
      items.filter((it) => {
        if (clientFilter !== "all" && it.client_id !== clientFilter) return false;
        if (statusFilter !== "all" && it.status !== statusFilter) return false;
        return true;
      }),
    [items, clientFilter, statusFilter],
  );

  useEffect(() => {
    setSelected((s) => Math.min(s, Math.max(visible.length - 1, 0)));
  }, [visible.length]);

  const current = visible[selected];

  useEffect(() => {
    openedAt.current = Date.now();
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
  }, [current?.id, current?.client_id]);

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
      body: JSON.stringify({ seconds, reviewer_id: reviewer }),
    });
  }, [reviewer]);

  const approve = useCallback(async () => {
    if (!attest || selectedIds.length === 0 || !selectedClient) return;
    if (current) await recordTiming(current);
    const res = await fetch(`${API}/api/approve`, {
      method: "POST",
      headers: apiHeaders(true),
      body: JSON.stringify({
        client_id: selectedClient,
        item_ids: selectedIds,
        approver_id: reviewer || "operator",
        note: note || "batch approve from console",
        attest: true,
      }),
    });
    if (!res.ok) {
      setError((await res.text()).trim());
      return;
    }
    setStatus(`Approved ${selectedIds.length} item(s)`);
    setChecked({});
    setAttest(false);
    setError(null);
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
        setError("Select items for one client at a time");
        return prev;
      }
      setError(null);
      return { ...prev, [item.id]: true };
    });
  }, [items]);

  const selectAllClean = useCallback(() => {
    const clean = visible.filter(isClean);
    if (clean.length === 0) {
      setError("No clean items in this view");
      return;
    }
    const clientID = clean[0].client_id;
    if (clean.some((it) => it.client_id !== clientID)) {
      setError("Choose one client before selecting all clean items");
      return;
    }
    const next: Record<string, boolean> = {};
    for (const it of clean) next[it.id] = true;
    setChecked(next);
    setError(null);
    setStatus(`Selected ${clean.length} clean item(s) for ${clientName(clientID)}`);
  }, [visible, clientName]);

  const saveRecode = useCallback(async () => {
    if (!current) return;
    const res = await fetch(`${API}/api/items/${current.id}`, {
      method: "PATCH",
      headers: apiHeaders(true),
      body: JSON.stringify({ ...draft, reason, reviewer_id: reviewer }),
    });
    if (!res.ok) {
      setError((await res.text()).trim());
      return;
    }
    setStatus("Saved and re-checked");
    setEditing(false);
    setError(null);
    await load();
  }, [current, draft, reason, reviewer, load]);

  const decide = useCallback(async (kind: "reject" | "defer" | "query") => {
    if (!current) return;
    if (current) await recordTiming(current);
    const res = await fetch(`${API}/api/items/${current.id}/decision`, {
      method: "POST",
      headers: apiHeaders(true),
      body: JSON.stringify({
        decision: kind,
        reason,
        note,
        reviewer_id: reviewer,
      }),
    });
    if (!res.ok) {
      setError((await res.text()).trim());
      return;
    }
    const label = kind === "reject" ? "Rejected" : kind === "defer" ? "Deferred" : "Flagged for client";
    setStatus(label);
    setError(null);
    await load();
  }, [current, reason, note, reviewer, recordTiming, load]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (typingTarget(e.target)) return;
      if (e.key === "j") {
        setSelected((s) => Math.min(s + 1, Math.max(visible.length - 1, 0)));
      } else if (e.key === "k") {
        setSelected((s) => Math.max(s - 1, 0));
      } else if ((e.key === "x" || e.key === " ") && current) {
        e.preventDefault();
        toggleChecked(current, !checked[current.id]);
      } else if (e.key === "e" && current) {
        setEditing(true);
      } else if (e.key === "r" && current) {
        void decide("reject");
      } else if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
        void approve();
      } else if (e.key === "Escape") {
        setChecked({});
        setAttest(false);
        setEditing(false);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [visible.length, current, checked, toggleChecked, decide, approve]);

  const accountName =
    accounts.find((a) => a.code === current?.extraction.account_code)?.name ?? "";
  const taxOptions = ["GST", "FRE", "BAS Excluded"];
  if (draft.tax_code && !taxOptions.includes(draft.tax_code)) taxOptions.push(draft.tax_code);

  return (
    <div className="layout">
      <section className="panel">
        <h2>Review queue ({visible.length})</h2>
        <div className="filters">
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
                  {s === "all" ? "All statuses" : s.replaceAll("_", " ")}
                </option>
              ))}
            </select>
          </label>
          <button type="button" data-testid="select-all-clean" onClick={selectAllClean}>
            Select all clean
          </button>
        </div>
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
          <div className="empty">No items match this client and status.</div>
        )}
        <ul className="list" role="listbox" aria-label="Review items">
          {visible.map((it, idx) => {
            const failed = failedChecks(it);
            const selectable = it.status === "pending_review";
            return (
              <li
                key={it.id}
                role="option"
                aria-selected={idx === selected}
                onClick={() => setSelected(idx)}
              >
                <div>
                  <input
                    type="checkbox"
                    checked={!!checked[it.id]}
                    disabled={!selectable}
                    onChange={(e) => toggleChecked(it, e.target.checked)}
                    onClick={(e) => e.stopPropagation()}
                    aria-label={`Select ${it.extraction.supplier_name || it.id}`}
                  />{" "}
                  {it.extraction.supplier_name || it.id}
                </div>
                <div className="meta">
                  <span className={`badge ${failed.length ? "fail" : "pass"}`}>
                    {failed.length ? `${failed.length} fail` : "pass"}
                  </span>
                  <span className="badge">{it.status.replaceAll("_", " ")}</span>
                  <span>{clientName(it.client_id)}</span>
                  {" · "}
                  {aud(it.extraction.total_inc_gst)}
                  {" · conf "}
                  {(it.confidence || 0).toFixed(2)}
                </div>
              </li>
            );
          })}
        </ul>
      </section>

      <section className="panel">
        <h2>Item detail</h2>
        {!current ? (
          <div className="empty">Select an item</div>
        ) : (
          <div className="detail">
            <div className="actions">
              <label className="attest">
                <input
                  type="checkbox"
                  checked={attest}
                  onChange={(e) => setAttest(e.target.checked)}
                />
                I attest I reviewed the rendered payload
              </label>
              <label>
                Reviewer
                <input
                  data-testid="reviewer"
                  value={reviewer}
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
              <span className="timing">
                {current.review_seconds
                  ? `last review ${current.review_seconds.toFixed(1)}s`
                  : "timing from open→approve"}
              </span>
              {status && <span className="timing">{status}</span>}
            </div>

            <div className="actions">
              <label>
                Reason
                <select value={reason} onChange={(e) => setReason(e.target.value)}>
                  {REASONS.map((r) => (
                    <option key={r} value={r}>
                      {r}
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
              <button type="button" data-testid="reject" onClick={() => void decide("reject")}>
                Reject
              </button>
              <button type="button" data-testid="defer" onClick={() => void decide("defer")}>
                Defer
              </button>
              <button type="button" data-testid="query" onClick={() => void decide("query")}>
                Query client
              </button>
            </div>

            <div>
              <strong>
                {clientName(current.client_id)} · {current.status.replaceAll("_", " ")}
              </strong>
              <div style={{ marginTop: "0.6rem" }}>
                {(current.check_results ?? []).map((c) => (
                  <div key={c.check_id} style={{ marginBottom: "0.45rem" }}>
                    <span className={`badge ${c.verdict === "FAIL" ? "fail" : "pass"}`}>
                      {c.check_id} {c.verdict}
                    </span>
                    {c.detail && <span className="meta"> {c.detail}</span>}
                    {c.computed && <div className="meta">computed {facts(c.computed)}</div>}
                    {c.expected && <div className="meta">expected {facts(c.expected)}</div>}
                  </div>
                ))}
              </div>
            </div>

            <div data-testid="extraction-panel">
              <div className="actions">
                <strong>Invoice</strong>
                {!editing && (
                  <button type="button" data-testid="edit" onClick={() => setEditing(true)}>
                    Edit / recode
                  </button>
                )}
              </div>
              {!editing ? (
                <dl className="facts">
                  <dt>Supplier</dt>
                  <dd>{current.extraction.supplier_name || "—"}</dd>
                  <dt>ABN</dt>
                  <dd>{current.extraction.supplier_abn || "—"}</dd>
                  <dt>Invoice</dt>
                  <dd>{current.extraction.invoice_number || "—"}</dd>
                  <dt>Date</dt>
                  <dd>{current.extraction.issue_date || "—"}</dd>
                  <dt>Description</dt>
                  <dd>{current.extraction.description || "—"}</dd>
                  <dt>Ex-GST</dt>
                  <dd>{aud(current.extraction.line_amount_ex_gst)}</dd>
                  <dt>GST</dt>
                  <dd>{aud(current.extraction.gst_amount)}</dd>
                  <dt>Total</dt>
                  <dd>{aud(current.extraction.total_inc_gst)} AUD</dd>
                  <dt>Account</dt>
                  <dd>
                    {current.extraction.account_code || "—"}
                    {accountName ? ` ${accountName}` : ""}
                  </dd>
                  <dt>Tax code</dt>
                  <dd>{current.extraction.tax_code || "—"}</dd>
                  <dt>Buyer</dt>
                  <dd>
                    {current.extraction.buyer_name || "—"}
                    {current.extraction.buyer_abn ? ` · ${current.extraction.buyer_abn}` : ""}
                  </dd>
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
                      {draft.account_code &&
                        !accounts.some((a) => a.code === draft.account_code) && (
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

            <div data-testid="staged-bill">
              <strong>Staged bill</strong>
              {current.staged_bill ? (
                <dl className="facts">
                  <dt>Status</dt>
                  <dd>{current.staged_bill.status || "DRAFT"}</dd>
                  <dt>Ledger id</dt>
                  <dd>{current.staged_ledger_id}</dd>
                  <dt>Contact</dt>
                  <dd>{current.staged_bill.contact_name}</dd>
                  <dt>Invoice</dt>
                  <dd>{current.staged_bill.invoice_number}</dd>
                  <dt>Date</dt>
                  <dd>{current.staged_bill.date}</dd>
                  <dt>Ex-GST</dt>
                  <dd>{aud(current.staged_bill.line_amount)}</dd>
                  <dt>GST</dt>
                  <dd>{aud(current.staged_bill.gst_amount)}</dd>
                  <dt>Total</dt>
                  <dd>{aud(current.staged_bill.total)}</dd>
                  <dt>Account</dt>
                  <dd>
                    {current.staged_bill.account_code} · {current.staged_bill.tax_type}
                  </dd>
                </dl>
              ) : (
                <div className="meta">Not staged. Approval creates a DRAFT bill only.</div>
              )}
            </div>

            <div data-testid="audit-trail">
              <strong>Audit trail</strong>
              {provenance.length === 0 ? (
                <div className="meta">No provenance recorded for this item.</div>
              ) : (
                <ol className="trail">
                  {provenance.map((row, idx) => (
                    <li key={`${row.hash ?? idx}`}>
                      <div>{String(row.record?.event ?? "event")}</div>
                      <div className="meta">
                        {row.created_at ? new Date(row.created_at).toLocaleString("en-AU") : ""}
                        {row.hash ? ` · ${row.hash.slice(0, 12)}` : ""}
                      </div>
                    </li>
                  ))}
                </ol>
              )}
            </div>

            <div>
              <strong>Source</strong>
              <div className="meta">{current.source_ref}</div>
              <pre>{current.source_text || "(no text)"}</pre>
            </div>
          </div>
        )}
      </section>
    </div>
  );
}
